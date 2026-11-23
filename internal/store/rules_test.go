package store

import (
	"context"
	"testing"
)

// alertFixture: a session and prompt, so alerts and counts have something to point at.
func alertFixture(t *testing.T) (*Store, int64, int64) {
	t.Helper()
	st := openTest(t)
	ctx := context.Background()
	tx, _ := st.Begin(ctx)
	sid, err := tx.UpsertSession(ctx, Session{Agent: "claude", AgentSessionID: "s", TS: "2026-11-18T10:00:00.000000000Z"})
	if err != nil {
		t.Fatal(err)
	}
	pid, err := tx.AddPrompt(ctx, sid, "p", "2026-11-18T10:00:01.000000000Z")
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return st, sid, pid
}

// events appends n kernel events (ids 1 to n on a new database), so an alert can refer to one.
func events(t *testing.T, tx *Tx, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := tx.AppendKernel(context.Background(), KernelEvent{TS: "2026-11-18T10:00:05.000000000Z", Type: "file_open", Path: "/x", Payload: "{}"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRuleCursor(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	tx, _ := st.Begin(ctx)
	defer tx.Rollback()
	if _, _, ok, err := tx.RuleCursor(ctx, "kernel"); ok || err != nil {
		t.Fatalf("a new database has no cursor: %v %v", ok, err)
	}
	if err := tx.SetRuleCursor(ctx, "kernel", 40, 2); err != nil {
		t.Fatal(err)
	}
	if err := tx.SetRuleCursor(ctx, "kernel", 55, 3); err != nil {
		t.Fatal(err)
	}
	if last, v, ok, err := tx.RuleCursor(ctx, "kernel"); !ok || err != nil || last != 55 || v != 3 {
		t.Errorf("cursor = %d v%d %v %v", last, v, ok, err)
	}
}

func TestKernelFactsCarryTheirProcessAndAttribution(t *testing.T) {
	st, sid, pid := alertFixture(t)
	ctx := context.Background()
	tx, _ := st.Begin(ctx)
	defer tx.Rollback()
	for _, p := range []Process{
		{ExecID: "root", Collector: "t", PID: 1, Binary: "/opt/claude", StartedAt: "2026-11-18T10:00:00.000000000Z"},
		{ExecID: "sed", Collector: "t", PID: 2, ParentExecID: "root", Binary: "/bin/sed", Argv: `["-i"]`, StartedAt: "2026-11-18T10:00:02.000000000Z"},
		{ExecID: "lone", Collector: "t", PID: 3, Binary: "/bin/cat", StartedAt: "2026-11-18T10:00:02.000000000Z"},
	} {
		if err := tx.AddProcess(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"root", "sed"} {
		if err := tx.AttributeProcess(ctx, id, sid, pid); err != nil {
			t.Fatal(err)
		}
	}
	for i, e := range []KernelEvent{
		{ExecID: "sed", TS: "2026-11-18T10:00:05.000000000Z", Type: "file_create", Path: "/a", Payload: "{}"},
		{ExecID: "lone", TS: "2026-11-18T10:00:06.000000000Z", Type: "file_unlink", Path: "/b", Payload: "{}"},
		{ExecID: "sed", TS: "2026-11-18T09:59:00.000000000Z", Type: "file_open", Path: "/c", Payload: "{}"}, // before the prompt
	} {
		if _, err := tx.AppendKernel(ctx, e); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	facts, err := tx.KernelFacts(ctx, 0, 10)
	if err != nil || len(facts) != 3 {
		t.Fatalf("%v %+v", err, facts)
	}
	a, b, c := facts[0], facts[1], facts[2]
	if a.Binary != "/bin/sed" || a.Argv != `["-i"]` || a.RootBinary != "/opt/claude" || a.SessionID != sid || a.PromptID != pid {
		t.Errorf("attributed: %+v", a)
	}
	if b.SessionID != 0 || b.PromptID != 0 || b.RootBinary != "" || b.Binary != "/bin/cat" {
		t.Errorf("not attributed: %+v", b)
	}
	if c.SessionID != sid || c.PromptID != 0 {
		t.Errorf("an event before the first prompt has no prompt: %+v", c)
	}
	// after the first id, and limited
	if rest, _ := tx.KernelFacts(ctx, a.EventID, 1); len(rest) != 1 || rest[0].EventID != b.EventID {
		t.Errorf("after %d, limit 1: %+v", a.EventID, rest)
	}
}

func TestRaiseAlert(t *testing.T) {
	st, sid, pid := alertFixture(t)
	ctx := context.Background()
	tx, _ := st.Begin(ctx)
	defer tx.Rollback()
	events(t, tx, 9)
	in := AlertIn{TS: "2026-11-18T10:00:05.000000000Z", Severity: "high", Rule: "r", GroupKey: "p", SessionID: sid, PromptID: pid,
		EventID: 5, Fields: `{}`, Title: "t", Why: "w", RulesVersion: 1, Now: "2026-11-18T11:00:00.000000000Z"}

	id, out, err := tx.RaiseAlert(ctx, in)
	if err != nil || out != AlertRaised {
		t.Fatalf("%v %v", out, err)
	}
	// a newer fact of the same prompt, rule and group is counted
	in.EventID = 9
	if id2, out, _ := tx.RaiseAlert(ctx, in); id2 != id || out != AlertCounted {
		t.Errorf("newer fact: %d %s", id2, out)
	}
	// the same fact again (everything read again) is not
	if _, out, _ := tx.RaiseAlert(ctx, in); out != AlertReplayed {
		t.Errorf("replay: %s", out)
	}
	// another group is another alert
	other := in
	other.GroupKey = "x:other"
	if id3, out, _ := tx.RaiseAlert(ctx, other); id3 == id || out != AlertRaised {
		t.Errorf("other group: %d %s", id3, out)
	}
	var count int
	tx.tx.QueryRow(`SELECT count FROM alerts WHERE id = ?`, id).Scan(&count)
	if count != 2 {
		t.Errorf("count = %d", count)
	}

	// a new version with the same severity only updates the version
	in.RulesVersion = 2
	if _, out, _ := tx.RaiseAlert(ctx, in); out != AlertReplayed {
		t.Errorf("same severity, new version: %s", out)
	}
	var ver int
	tx.tx.QueryRow(`SELECT rules_version FROM alerts WHERE id = ?`, id).Scan(&ver)
	if ver != 2 {
		t.Errorf("version = %d", ver)
	}

	// a downgrade keeps a review; an upgrade opens it again
	tx.tx.Exec(`UPDATE alerts SET status = 'reviewed', reviewed_at = 'x' WHERE id = ?`, id)
	in.Severity, in.RulesVersion = "low", 3
	if _, out, _ := tx.RaiseAlert(ctx, in); out != AlertChanged {
		t.Errorf("downgrade: %s", out)
	}
	var status string
	tx.tx.QueryRow(`SELECT status FROM alerts WHERE id = ?`, id).Scan(&status)
	if status != "reviewed" {
		t.Errorf("a downgrade changed the review: %s", status)
	}
	in.Severity, in.RulesVersion = "high", 4
	tx.RaiseAlert(ctx, in)
	tx.tx.QueryRow(`SELECT status FROM alerts WHERE id = ?`, id).Scan(&status)
	if status != "open" {
		t.Errorf("an upgrade left it reviewed: %s", status)
	}

	// the history has one row per change
	var n int
	tx.tx.QueryRow(`SELECT COUNT(*) FROM alert_history WHERE alert_id = ?`, id).Scan(&n)
	if n != 3 { // raised, low, high
		t.Errorf("history rows = %d", n)
	}
	// and it is append-only
	if _, err := tx.tx.Exec(`DELETE FROM alert_history`); err == nil {
		t.Error("alert_history allowed a delete")
	}
	if _, err := tx.tx.Exec(`UPDATE alert_history SET severity = 'low'`); err == nil {
		t.Error("alert_history allowed an update")
	}
}

func TestAlertMatchesAndUnmatched(t *testing.T) {
	st, sid, pid := alertFixture(t)
	ctx := context.Background()
	tx, _ := st.Begin(ctx)
	defer tx.Rollback()
	events(t, tx, 1)
	id, _, err := tx.RaiseAlert(ctx, AlertIn{TS: "t", Severity: "high", Rule: "r", GroupKey: "p", SessionID: sid, PromptID: pid,
		EventID: 1, Fields: `{}`, Title: "t", Why: "w", RulesVersion: 1, Now: "n"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // twice: recording a match again is harmless
		if err := tx.AddAlertMatch(ctx, id, "other", "low"); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	tx.tx.QueryRow(`SELECT COUNT(*) FROM alert_matches`).Scan(&n)
	if n != 1 {
		t.Errorf("matches = %d", n)
	}
	// still under version 1: nothing to mark. Under 2: marked once.
	if got, err := tx.MarkUnmatched(ctx, 1, "n"); err != nil || got != 0 {
		t.Errorf("version 1: %d %v", got, err)
	}
	for i, want := range []int64{1, 0} {
		if got, err := tx.MarkUnmatched(ctx, 2, "n"); err != nil || got != want {
			t.Errorf("version 2, call %d: %d %v", i, got, err)
		}
	}
}

func TestCountPrompt(t *testing.T) {
	st, _, pid := alertFixture(t)
	ctx := context.Background()
	tx, _ := st.Begin(ctx)
	defer tx.Rollback()
	for _, ev := range []int64{3, 5, 5, 4, 8} { // a replayed or older event is not counted
		if err := tx.CountPrompt(ctx, pid, "delete", ev); err != nil {
			t.Fatal(err)
		}
	}
	var n, last int64
	tx.tx.QueryRow(`SELECT n, last_event_id FROM prompt_counts WHERE prompt_id = ? AND key = 'delete'`, pid).Scan(&n, &last)
	if n != 3 || last != 8 {
		t.Errorf("n = %d last = %d, want 3 and 8", n, last)
	}
}
