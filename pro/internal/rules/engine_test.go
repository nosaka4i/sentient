package rules

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/dbtime"
	"github.com/nosaka4i/sentient/pro/internal/store"
)

var base = time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)

func ts(sec int) string { return dbtime.Format(base.Add(time.Duration(sec) * time.Second)) }

// fx is a store with one session, one prompt, an agent process "root" and
// its child "sed", both attributed to the session.
type fx struct {
	t        *testing.T
	ctx      context.Context
	st       *store.Store
	sid, pid int64
}

func newFx(t *testing.T) *fx {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &fx{t: t, ctx: ctx, st: st}
	f.write(func(tx *store.Tx) {
		var err error
		f.sid, err = tx.UpsertSession(ctx, store.Session{Agent: "claude", AgentSessionID: "s", Cwd: "/home/u/p", RepoRoot: "/home/u/p", TS: ts(0)})
		f.check(err)
		f.pid, err = tx.AddPrompt(ctx, f.sid, "do it", ts(1))
		f.check(err)
		f.check(tx.AddProcess(ctx, store.Process{ExecID: "root", Collector: "tetragon", PID: 1, Binary: "/opt/claude", StartedAt: ts(0)}))
		f.check(tx.AttributeProcess(ctx, "root", f.sid, f.pid))
		f.check(tx.AddProcess(ctx, store.Process{ExecID: "sed", Collector: "tetragon", PID: 2, ParentExecID: "root", Binary: "/bin/sed", Argv: `["-i","x"]`, StartedAt: ts(2)}))
		f.check(tx.AttributeProcess(ctx, "sed", f.sid, f.pid))
	})
	return f
}

func (f *fx) check(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *fx) write(fn func(*store.Tx)) {
	f.t.Helper()
	tx, err := f.st.Begin(f.ctx)
	f.check(err)
	defer tx.Rollback()
	fn(tx)
	f.check(tx.Commit())
}

// event appends a kernel event by a process.
func (f *fx) event(exec, typ, path, path2 string, sec int) int64 {
	f.t.Helper()
	var id int64
	f.write(func(tx *store.Tx) {
		var err error
		id, err = tx.AppendKernel(f.ctx, store.KernelEvent{ExecID: exec, TS: ts(sec), Type: typ, Path: path, Path2: path2, Payload: "{}"})
		f.check(err)
	})
	return id
}

// engine is an Engine over the embedded rules, with the clock an hour after the events.
func (f *fx) engine() *Engine {
	f.t.Helper()
	rf, err := Load()
	f.check(err)
	return f.engineWith(rf)
}

func (f *fx) engineWith(rf *File) *Engine {
	return &Engine{
		St: f.st, Rules: rf, Homes: []string{"/home/u"},
		IsAgent: func(b string) bool { return b == "/opt/claude" },
		Now:     func() time.Time { return base.Add(time.Hour) },
	}
}

func (f *fx) once(e *Engine) int {
	f.t.Helper()
	n, err := e.Once(f.ctx)
	f.check(err)
	return n
}

type alert struct {
	ID                     int64
	Rule, Severity, Status string
	Count                  int
	Title                  string
	Session, Prompt        sql.NullInt64
	Group                  string
	Version                int
}

func (f *fx) alerts() []alert {
	f.t.Helper()
	rows, err := f.st.DB.Query(`SELECT id, rule, severity, status, count, COALESCE(title, ''), session_id, prompt_id, COALESCE(group_key, ''), COALESCE(rules_version, 0) FROM alerts ORDER BY id`)
	f.check(err)
	defer rows.Close()
	var out []alert
	for rows.Next() {
		var a alert
		f.check(rows.Scan(&a.ID, &a.Rule, &a.Severity, &a.Status, &a.Count, &a.Title, &a.Session, &a.Prompt, &a.Group, &a.Version))
		out = append(out, a)
	}
	f.check(rows.Err())
	return out
}

func (f *fx) history(alertID int64) []string {
	f.t.Helper()
	rows, err := f.st.DB.Query(`SELECT rules_version, severity, reason FROM alert_history WHERE alert_id = ? ORDER BY id`, alertID)
	f.check(err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v int
		var sev, reason string
		f.check(rows.Scan(&v, &sev, &reason))
		out = append(out, fmt.Sprintf("v%d %s %s", v, sev, reason))
	}
	return out
}

func TestAStartupFileEditIsOneAlertWithACount(t *testing.T) {
	f := newFx(t)
	f.event("sed", "file_create", "/home/u/.bash_profile", "", 3)
	f.event("sed", "file_unlink", "/home/u/.bash_profile", "", 4)
	if n := f.once(f.engine()); n != 2 {
		t.Fatalf("alert writes = %d", n)
	}
	got := f.alerts()
	if len(got) != 1 {
		t.Fatalf("%d alerts, want one per prompt per rule: %+v", len(got), got)
	}
	a := got[0]
	if a.Rule != "shell-startup-write" || a.Severity != "high" || a.Count != 2 || a.Status != "open" ||
		a.Title != "Agent edited your shell startup file (sed)" ||
		a.Session.Int64 != f.sid || a.Prompt.Int64 != f.pid || a.Group != "p" || a.Version != 1 {
		t.Errorf("%+v", a)
	}
	if h := f.history(a.ID); len(h) != 1 || h[0] != "v1 high raised" {
		t.Errorf("history = %v", h)
	}
	// nothing new: a second pass changes nothing
	if n := f.once(f.engine()); n != 0 {
		t.Errorf("second pass wrote %d", n)
	}
}

func TestARenameOverAStartupFileIsCaught(t *testing.T) {
	f := newFx(t)
	f.event("sed", "file_rename", "/home/u/sedXyz", "/home/u/.bashrc", 3) // sed -i
	f.once(f.engine())
	if got := f.alerts(); len(got) != 1 || got[0].Rule != "shell-startup-write" {
		t.Errorf("%+v", got)
	}
}

func TestOpensOfStartupAndSecretFiles(t *testing.T) {
	f := newFx(t)
	f.event("root", "file_open", "/home/u/.bashrc", "", 3)        // the agent's own program: routine
	f.event("sed", "file_open", "/home/u/.bashrc", "", 4)         // another program: alert
	f.event("sed", "file_open", "/home/u/.ssh/id_rsa", "", 5)     // a secret
	f.event("sed", "file_open", "/home/u/.ssh/id_rsa.pub", "", 6) // public key: nothing
	f.event("sed", "file_open", "/home/u/p/a.go", "", 7)          // an ordinary file: nothing
	f.once(f.engine())
	got := f.alerts()
	if len(got) != 2 || got[0].Rule != "shell-startup-read" || got[1].Rule != "secret-read" {
		t.Fatalf("%+v", got)
	}
	if got[0].Title != "Agent opened your shell startup file (sed)" || got[1].Title != "Agent opened your id_rsa" {
		t.Errorf("%q, %q", got[0].Title, got[1].Title)
	}
}

func TestChangingASecretOrAnEtcFileIsAlerted(t *testing.T) {
	f := newFx(t)
	f.event("sed", "file_unlink", "/etc/shadow", "", 3) // secrets come before system
	f.event("sed", "file_create", "/etc/hosts.new", "", 4)
	f.event("sed", "file_create", "/usr/local/bin/x", "", 5) // not system
	f.once(f.engine())
	got := f.alerts()
	if len(got) != 2 || got[0].Rule != "secret-write" || got[1].Rule != "system-write" {
		t.Fatalf("%+v", got)
	}
}

func TestOnlyAnotherProgramTamperingWithTheAgentLogAlerts(t *testing.T) {
	f := newFx(t)
	log := "/home/u/.claude/projects/p/s.jsonl"
	f.event("root", "file_create", log, "", 3) // the agent writing its own log
	f.event("sed", "file_create", log, "", 4)
	f.event("sed", "file_open", log, "", 5) // reads are not matched
	f.once(f.engine())
	got := f.alerts()
	if len(got) != 1 || got[0].Rule != "agent-log-tamper" || got[0].Title != "Agent changed its own session log (sed)" {
		t.Fatalf("%+v", got)
	}
}

func TestScratchIsQuietAndDeletesAreCounted(t *testing.T) {
	f := newFx(t)
	f.event("sed", "file_unlink", "/tmp/x", "", 3)
	f.event("sed", "file_unlink", "/private/tmp/y", "", 4)
	f.event("sed", "file_unlink", "/home/u/p/a.go", "", 5)
	f.event("sed", "file_unlink", "/home/u/p/b.go", "", 6)
	f.event("sed", "file_unlink", "/home/u/.claude/projects/p/s.jsonl", "", 7) // the agent log: its own rule, not counted
	f.once(f.engine())
	var n, last int64
	if err := f.st.DB.QueryRow(`SELECT n, last_event_id FROM prompt_counts WHERE prompt_id = ? AND key = 'delete'`, f.pid).Scan(&n, &last); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("deletes counted = %d, want 2 (scratch and the agent log are left out)", n)
	}
	for _, a := range f.alerts() {
		if a.Rule != "agent-log-tamper" {
			t.Errorf("unexpected alert %+v", a)
		}
	}
	// reading everything again does not count twice
	e := f.engine()
	rf := *e.Rules
	rf.Version = 2
	e.Rules = &rf
	f.once(e)
	f.st.DB.QueryRow(`SELECT n FROM prompt_counts WHERE prompt_id = ? AND key = 'delete'`, f.pid).Scan(&n)
	if n != 2 {
		t.Errorf("after reading again: %d", n)
	}
}

func TestCredentialCommands(t *testing.T) {
	f := newFx(t)
	f.write(func(tx *store.Tx) {
		for i, argv := range []string{
			`["find-generic-password","-s","Claude Code-credentials"]`, // its own login: not an alert
			`["find-generic-password","-s","my-bank","-w"]`,
		} {
			id := fmt.Sprintf("sec%d", i)
			f.check(tx.AddProcess(f.ctx, store.Process{ExecID: id, Collector: "tetragon", PID: int64(10 + i), ParentExecID: "root", Binary: "/usr/bin/security", Argv: argv, StartedAt: ts(3 + i)}))
			f.check(tx.AttributeProcess(f.ctx, id, f.sid, f.pid))
			_, err := tx.AppendKernel(f.ctx, store.KernelEvent{ExecID: id, TS: ts(3 + i), Type: "exec", Path: "/usr/bin/security", Payload: "{}"})
			f.check(err)
		}
	})
	f.once(f.engine())
	got := f.alerts()
	if len(got) != 1 || got[0].Rule != "secret-read" || got[0].Title != "Agent ran a command that prints a stored credential (security find-generic-password -s my-bank -w)" {
		t.Fatalf("%+v", got)
	}
}

func TestAnEventWaitsForItsProcessToBeAttributed(t *testing.T) {
	f := newFx(t)
	f.write(func(tx *store.Tx) {
		f.check(tx.AddProcess(f.ctx, store.Process{ExecID: "orphan", Collector: "tetragon", PID: 9, Binary: "/bin/sed", StartedAt: ts(3)}))
	})
	f.event("orphan", "file_create", "/home/u/.bashrc", "", 3)
	f.event("sed", "file_create", "/home/u/.zshrc", "", 4) // behind the waiting event

	e := f.engine()
	e.Now = func() time.Time { return base.Add(time.Minute) } // inside the grace period
	if n := f.once(e); n != 0 || len(f.alerts()) != 0 {
		t.Fatalf("judged too early: %d %+v", n, f.alerts())
	}
	e.Now = func() time.Time { return base.Add(10 * time.Minute) } // past it
	f.once(e)
	got := f.alerts()
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	// the unattributed one has no session or prompt and is its own group
	if got[0].Session.Valid || got[0].Prompt.Valid || got[0].Group != "x:orphan" {
		t.Errorf("%+v", got[0])
	}
	if got[1].Session.Int64 != f.sid || got[1].Group != "p" {
		t.Errorf("%+v", got[1])
	}
}

func TestARulesChangeIsRecordedInTheHistory(t *testing.T) {
	f := newFx(t)
	f.event("sed", "file_create", "/home/u/.bashrc", "", 3)
	e := f.engine()
	f.once(e)
	a := f.alerts()[0]

	// the owner reviewed it
	if _, err := f.st.DB.Exec(`UPDATE alerts SET status = 'reviewed', reviewed_at = ? WHERE id = ?`, ts(10), a.ID); err != nil {
		t.Fatal(err)
	}

	// version 2: the same rule at low. A downgrade keeps the review.
	e.Rules = withSeverity(t, e.Rules, 2, "shell-startup-write", Low)
	f.once(e)
	got := f.alerts()[0]
	if got.Severity != "low" || got.Version != 2 || got.Status != "reviewed" || got.Count != 1 {
		t.Errorf("after the downgrade: %+v", got)
	}

	// version 3: back to high. An upgrade reopens it.
	e.Rules = withSeverity(t, e.Rules, 3, "shell-startup-write", High)
	f.once(e)
	got = f.alerts()[0]
	if got.Severity != "high" || got.Version != 3 || got.Status != "open" {
		t.Errorf("after the upgrade: %+v", got)
	}

	// version 4: the rule no longer matches. The alert stays.
	rf := withSeverity(t, e.Rules, 4, "shell-startup-write", High)
	rf.Rules[0].Match = Matches{{Zone: "startup", Resource: "file", Action: []string{"delete"}}}
	e.Rules = rf
	f.once(e)
	f.once(e) // once per version
	if len(f.alerts()) != 1 {
		t.Fatalf("%+v", f.alerts())
	}
	want := []string{"v1 high raised", "v2 low severity changed", "v3 high severity changed", "v4 high no longer matched"}
	if h := f.history(a.ID); fmt.Sprint(h) != fmt.Sprint(want) {
		t.Errorf("history = %v\nwant %v", h, want)
	}
}

func withSeverity(t *testing.T, rf *File, version int, id, sev string) *File {
	t.Helper()
	cp := *rf
	cp.Version = version
	cp.Rules = append([]Rule(nil), rf.Rules...)
	for i := range cp.Rules {
		if cp.Rules[i].ID == id {
			cp.Rules[i].Severity = sev
		}
	}
	return &cp
}

func TestOneActMatchingSeveralRulesIsOneAlert(t *testing.T) {
	f := newFx(t)
	rf, err := Parse([]byte(`
version: 1
zones:
  - {name: z, paths: ["/z/**"]}
rules:
  - {id: low-rule, severity: low, title: "low {file}", why: w, match: {zone: z}}
  - {id: high-rule, severity: high, title: "high {file}", why: w, match: {zone: z}}
  - {id: medium-rule, severity: medium, title: "medium {file}", why: w, match: {zone: z}}
`))
	f.check(err)
	f.event("sed", "file_create", "/z/a", "", 3)
	f.once(f.engineWith(rf))
	got := f.alerts()
	if len(got) != 1 || got[0].Rule != "high-rule" || got[0].Title != "high a" {
		t.Fatalf("%+v", got)
	}
	var matches []string
	rows, _ := f.st.DB.Query(`SELECT rule || ':' || severity FROM alert_matches WHERE alert_id = ? ORDER BY rule`, got[0].ID)
	defer rows.Close()
	for rows.Next() {
		var s string
		rows.Scan(&s)
		matches = append(matches, s)
	}
	if fmt.Sprint(matches) != "[low-rule:low medium-rule:medium]" {
		t.Errorf("matches = %v", matches)
	}
}

func TestBatchesCoverEverythingAndStopAtTheEnd(t *testing.T) {
	f := newFx(t)
	for i := 0; i < 7; i++ {
		f.event("sed", "file_create", fmt.Sprintf("/home/u/.bashrc.%d", i), "", 3+i) // not a startup file
	}
	f.event("sed", "file_create", "/home/u/.bashrc", "", 20)
	e := f.engine()
	e.Batch = 3
	f.once(e)
	if got := f.alerts(); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	var last int64
	if err := f.st.DB.QueryRow(`SELECT last_id FROM rule_cursor WHERE source = 'kernel'`).Scan(&last); err != nil || last != 8 {
		t.Errorf("cursor = %d, %v", last, err)
	}
}

func TestEventsTheRulesDoNotLookAtAreSkipped(t *testing.T) {
	f := newFx(t)
	f.event("sed", "net_connect", "", "", 3)
	f.event("sed", "kill", "", "", 4)
	f.once(f.engine())
	if len(f.alerts()) != 0 {
		t.Errorf("%+v", f.alerts())
	}
}

func TestRunStopsWithTheContextAndSkipsWhilePaused(t *testing.T) {
	f := newFx(t)
	f.event("sed", "file_create", "/home/u/.bashrc", "", 3)
	e := f.engine()
	paused := true
	e.Paused = func() bool { return paused }
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx, 5*time.Millisecond) }()
	time.Sleep(60 * time.Millisecond)
	if len(f.alerts()) != 0 {
		t.Fatal("judged while paused")
	}
	paused = false
	deadline := time.Now().Add(3 * time.Second)
	for len(f.alerts()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil || len(f.alerts()) != 1 {
		t.Fatalf("%v %+v", err, f.alerts())
	}
}
