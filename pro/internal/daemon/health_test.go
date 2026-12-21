package daemon

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/collector"
	"github.com/nosaka4i/sentient/pro/internal/store"
)

func TestHealthReportCarriesTheCollector(t *testing.T) {
	ctx := context.Background()
	_, st, _, _ := guardAt(t, 80)
	m := newMonitor(st, Config{DataDir: t.TempDir(), DiskHigh: 80, DiskLow: 75}, quiet)

	r, err := m.report(ctx)
	if err != nil || r.Collector.On {
		t.Fatalf("agent logs only: on = %v, err %v", r.Collector.On, err)
	}

	now := time.Now()
	m.status = collector.NewStatus("Tetragon", "eBPF on Linux", "socket", "unix:///t.sock", now)
	m.status.SetState(collector.Connected, now, "")
	m.status.SetVersion("1.7.1")
	m.status.CountEvent(now)
	m.queue = collector.NewBufferedSink(st, "tetragon", 8)
	if r, err = m.report(ctx); err != nil {
		t.Fatal(err)
	}
	c := r.Collector
	if !c.On || c.System != "Tetragon" || c.Platform != "eBPF on Linux" || c.DetailLabel != "socket" || c.Detail != "unix:///t.sock" ||
		c.Version != "1.7.1" || c.State != "connected" || c.PerMinute != 1 || c.LastEvent.IsZero() ||
		c.QueueSize != 8 || c.QueueWaiting != 0 || c.Lost != 0 || c.Stored != 0 || c.Gaps != 0 || c.Latest.Set {
		t.Errorf("collector = %+v", c)
	}

	// a database too busy to answer keeps the live state and leaves out what it holds
	m.dbWait = time.Nanosecond
	if r, err = m.report(ctx); err != nil || !r.CatchingUp {
		t.Fatalf("catching up = %v, err %v", r.CatchingUp, err)
	}
	if c = r.Collector; !c.On || c.State != "connected" || c.Version != "1.7.1" || c.Stored != 0 || c.Latest.Set {
		t.Errorf("while catching up: %+v", c)
	}
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestTheIntegrityCheckCoversTheKernelEventsAndStaysQuietWithoutThem(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rawN := func(n int) {
		tx, _ := st.Begin(ctx)
		for i := 0; i < n; i++ {
			tx.AppendRaw(ctx, store.RawRecord{SourceFile: "f", Type: "user", Record: "{}"})
		}
		tx.Commit()
	}
	kernelN := func(n int) {
		tx, _ := st.Begin(ctx)
		for i := 0; i < n; i++ {
			tx.AppendKernel(ctx, store.KernelEvent{ExecID: "e", TS: "2026-11-09T10:00:00.000000000Z", Type: "exec", Payload: "{}"})
		}
		tx.Commit()
	}
	var buf bytes.Buffer
	clock := time.Unix(1000, 0)
	in := &integrity{st: st, now: func() time.Time { return clock }, interval: time.Hour, log: slog.New(slog.NewTextHandler(&buf, nil)),
		pace: store.VerifyPace{Slice: 2}}

	// agent logs only: no kernel events, so nothing is said about them
	rawN(3)
	in.full(ctx)
	if s := in.state(); !s.OK || s.Records != 3 || s.KernelRecords != 0 {
		t.Fatalf("log only: %+v", s)
	}
	if strings.Contains(buf.String(), "kernel") {
		t.Errorf("the log mentions kernel events with none stored:\n%s", buf.String())
	}

	// with kernel events, both chains are checked and said so
	kernelN(5)
	buf.Reset()
	in.full(ctx)
	if s := in.state(); !s.OK || s.Records != 3 || s.KernelRecords != 5 {
		t.Fatalf("both: %+v", s)
	}
	for _, want := range []string{"checking that the stored kernel events are unchanged (hash chain)", "kernel events verified: none changed or removed", "events=5"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, buf.String())
		}
	}

	// the cheap check on a page load counts what was added to either
	kernelN(2)
	rawN(1)
	clock = clock.Add(time.Minute)
	in.incremental(ctx)
	if s := in.state(); !s.OK || s.Records != 4 || s.KernelRecords != 7 {
		t.Errorf("after the incremental check: %+v", s)
	}

	// a changed kernel event breaks the check, whichever pass finds it
	st.DB.Exec(`DROP TRIGGER kernel_events_no_update`)
	st.DB.Exec(`UPDATE kernel_events SET prev_hash = 'x' WHERE id = 4`)
	buf.Reset()
	in.full(ctx)
	if s := in.state(); s.OK || s.BadKernelEventID != 4 || s.BadRecordID != 0 {
		t.Errorf("tampered kernel event: %+v", s)
	}
	if !strings.Contains(buf.String(), "HASH CHAIN BROKEN: a kernel event was changed or removed") || strings.Contains(buf.String(), "kernel events verified") {
		t.Errorf("log:\n%s", buf.String())
	}
	clock = clock.Add(time.Minute)
	in.incremental(ctx) // a failure stands until the next full check
	if s := in.state(); s.OK {
		t.Errorf("incremental cleared a kernel failure: %+v", s)
	}
}

func TestTheFirstFullCheckWaitsAndStopsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	in := &integrity{st: st, now: time.Now, interval: time.Hour, log: quiet, startDelay: time.Hour}
	done := make(chan struct{})
	go func() { in.loop(ctx); close(done) }()
	time.Sleep(30 * time.Millisecond)
	if s := in.state(); !s.CheckedAt.IsZero() {
		t.Errorf("a full check ran during the start delay: %+v", s)
	}
	cancel() // stopped while waiting: no check at all
	<-done
	if s := in.state(); !s.CheckedAt.IsZero() {
		t.Errorf("a full check ran after the stop: %+v", s)
	}

	// a short delay: the check runs after it
	in2 := &integrity{st: st, now: time.Now, interval: time.Hour, log: quiet, startDelay: 20 * time.Millisecond}
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan struct{})
	go func() { in2.loop(ctx2); close(done2) }()
	deadline := time.Now().Add(5 * time.Second)
	for in2.state().CheckedAt.IsZero() {
		if time.Now().After(deadline) {
			t.Fatal("the first check never ran")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel2()
	<-done2
}

func TestRunRefusesNegativeIntegritySettings(t *testing.T) {
	for _, c := range []Config{{IntegritySlice: -1}, {IntegrityPause: -time.Second}, {IntegrityStartDelay: -time.Second}} {
		c.DataDir, c.Socket, c.Logger = t.TempDir(), filepath.Join(t.TempDir(), "s.sock"), quiet
		if err := Run(context.Background(), c); err == nil || !strings.Contains(err.Error(), "must not be negative") {
			t.Errorf("%+v: err = %v", c, err)
		}
	}
}

func TestTheIntegrityCheckSaysWhatItIsDoing(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tx, _ := st.Begin(ctx)
	for i := 0; i < 4; i++ {
		tx.AppendRaw(ctx, store.RawRecord{SourceFile: "f", Type: "user", Record: "{}"})
	}
	tx.Commit()
	var buf bytes.Buffer
	in := &integrity{st: st, now: time.Now, interval: time.Hour, log: slog.New(slog.NewTextHandler(&buf, nil))}

	in.full(ctx)
	out := buf.String()
	if !strings.Contains(out, "checking that the stored agent log records are unchanged (hash chain)") ||
		!strings.Contains(out, "agent log records verified: none changed or removed") || !strings.Contains(out, "records=4") || !strings.Contains(out, "took=") {
		t.Errorf("log:\n%s", out)
	}

	// a broken chain is reported as an error, not as verified
	buf.Reset()
	st.DB.Exec(`DROP TRIGGER raw_log_records_no_update`)
	st.DB.Exec(`UPDATE raw_log_records SET record = '{"x":1}' WHERE id = 2`)
	in.full(ctx)
	if strings.Contains(buf.String(), "verified") || !strings.Contains(buf.String(), "HASH CHAIN BROKEN") {
		t.Errorf("tampered:\n%s", buf.String())
	}
}

func TestParseVmRSS(t *testing.T) {
	n, ok := parseVmRSS([]byte("Name:\tsentientd\nVmPeak:\t 900 kB\nVmRSS:\t   31000 kB\n"))
	if !ok || n != 31000*1024 {
		t.Errorf("parseVmRSS = %d %v", n, ok)
	}
	if _, ok := parseVmRSS([]byte("Name: x\n")); ok {
		t.Error("no VmRSS line should not parse")
	}
	if rssBytes() <= 0 {
		t.Error("rssBytes should be positive")
	}
}

func TestCPUSampler(t *testing.T) {
	clock := time.Unix(1000, 0)
	cpu := time.Duration(0)
	c := &cpuSampler{now: func() time.Time { return clock }, cpuTime: func() time.Duration { return cpu }}
	c.sample()
	if p, w := c.percent(); p != 0 || w != 0 {
		t.Errorf("no time passed: %v %v", p, w)
	}
	for i := 0; i < 20; i++ {
		clock = clock.Add(30 * time.Second)
		cpu += 300 * time.Millisecond // 1% of a core
		c.sample()
	}
	p, w := c.percent()
	if p < 0.99 || p > 1.01 || w != 5*time.Minute {
		t.Errorf("percent = %v over %v, want 1%% over 5m (window capped)", p, w)
	}
	if processCPUTime() <= 0 {
		t.Error("processCPUTime should be positive")
	}
	if newCPUSampler(time.Now) == nil {
		t.Error("newCPUSampler")
	}
}

func TestIntegrity(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	add := func(n int) {
		tx, _ := st.Begin(ctx)
		for i := 0; i < n; i++ {
			tx.AppendRaw(ctx, store.RawRecord{SourceFile: "f", Type: "user", Record: "{}"})
		}
		tx.Commit()
	}
	add(3)
	clock := time.Unix(1000, 0)
	in := &integrity{st: st, now: func() time.Time { return clock }, interval: time.Hour, log: quiet}

	in.incremental(ctx) // before the first full check: skipped
	if s := in.state(); !s.CheckedAt.IsZero() {
		t.Fatalf("incremental before full ran: %+v", s)
	}
	in.full(ctx)
	if s := in.state(); !s.OK || s.Records != 3 || !s.FullAt.Equal(clock) {
		t.Fatalf("after full: %+v", s)
	}

	add(2)
	in.incremental(ctx) // throttled: too soon
	if s := in.state(); s.Records != 3 {
		t.Errorf("throttled incremental ran: %+v", s)
	}
	clock = clock.Add(time.Minute)
	in.incremental(ctx)
	if s := in.state(); s.Records != 5 || !s.CheckedAt.Equal(clock) || !s.FullAt.Equal(time.Unix(1000, 0)) {
		t.Errorf("after incremental: %+v", s)
	}

	st.DB.Exec(`DROP TRIGGER raw_log_records_no_update`)
	st.DB.Exec(`UPDATE raw_log_records SET record = '{"x":1}' WHERE id = 2`)
	in.full(ctx)
	if s := in.state(); s.OK || s.BadRecordID != 2 {
		t.Errorf("tampered: %+v", s)
	}
	clock = clock.Add(time.Minute)
	in.incremental(ctx) // a failure stands until the next full check
	if s := in.state(); s.OK {
		t.Errorf("incremental cleared a failure: %+v", s)
	}

	// The loop runs a full check and stops with its context.
	lctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { in.loop(lctx); close(done) }()
	cancel()
	<-done

	st.Close()
	in.full(ctx) // errors are logged, state kept
	if s := in.state(); s.BadRecordID != 2 {
		t.Errorf("state after failed run: %+v", s)
	}
}

// A full check is saved, and the next run shows it (as the last run's) until its
// own first full check finishes; a break found by the cheap check is kept too.
// The sizes are not measured per report: the report shows nothing measured until
// a full integrity check has finished and the measure after it has run, then the
// last result from memory.
func TestStorageSizesAreMeasuredAfterTheFullCheck(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, st, _, _ := guardAt(t, 80)
	m := newMonitor(st, Config{DataDir: t.TempDir(), DiskHigh: 80, DiskLow: 75, IntegrityInterval: time.Hour}, quiet)

	r, err := m.report(ctx)
	if err != nil || !r.Storage.BytesAt.IsZero() || r.Storage.KernelEventBytes != 0 {
		t.Fatalf("before the first measure: %+v, %v", r.Storage, err)
	}

	done := make(chan struct{})
	go func() { m.integ.loop(ctx); close(done) }() // no start delay: the full check, then the measure
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, _, at := m.sizes.get(); !at.IsZero() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sizes were not measured after the full check")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	r, err = m.report(context.Background())
	if err != nil || r.Storage.BytesAt.IsZero() || r.Storage.KernelEventBytes == 0 || r.Storage.AgentLogBytes == 0 ||
		r.Storage.KernelEventBytes%4096 != 0 {
		t.Errorf("after: %+v, %v", r.Storage, err)
	}
}

// The last measured sizes are shown after a restart, with their own age, until
// this run's measure replaces them; an unreadable saved value is ignored.
func TestStorageSizesSurviveARestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	first := &sizer{st: st, now: func() time.Time { return clock }, log: quiet}
	first.measure(ctx)
	k, l, at := first.get()
	if at.IsZero() || k == 0 || l == 0 {
		t.Fatalf("measure: %d %d %v", k, l, at)
	}
	st.Close()

	st, err = store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	clock = clock.Add(20 * time.Minute)
	second := &sizer{st: st, now: func() time.Time { return clock }, log: quiet}
	if _, _, at := second.get(); !at.IsZero() {
		t.Fatalf("before restore: %v", at)
	}
	second.restore(ctx)
	if k2, l2, at2 := second.get(); k2 != k || l2 != l || !at2.Equal(at) {
		t.Fatalf("restored %d %d %v, want %d %d %v", k2, l2, at2, k, l, at)
	}

	// an unreadable value is ignored, and a measure of this run wins over a restore
	st.SetMeta(ctx, map[string]string{"storage.agent_log_bytes": "lots"}, clock)
	third := &sizer{st: st, now: func() time.Time { return clock }, log: quiet}
	third.restore(ctx)
	if _, _, at := third.get(); !at.IsZero() {
		t.Errorf("restored an unreadable value: %v", at)
	}
	third.measure(ctx)
	_, _, newer := third.get()
	third.restore(ctx)
	if _, _, at := third.get(); !at.Equal(newer) {
		t.Errorf("restore replaced this run's measure: %v", at)
	}
}

func TestIntegrityResultSurvivesARestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	tx, _ := st.Begin(ctx)
	for i := 0; i < 3; i++ {
		tx.AppendRaw(ctx, store.RawRecord{SourceFile: "f", Type: "user", Record: "{}"})
	}
	tx.Commit()
	clock := time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)
	first := &integrity{st: st, now: func() time.Time { return clock }, interval: time.Hour, log: quiet}
	first.full(ctx)
	st.Close()

	// the next run, a quarter of an hour later: nothing checked yet, the last run's result is shown
	st, err = store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	clock = clock.Add(15 * time.Minute)
	second := &integrity{st: st, now: func() time.Time { return clock }, interval: time.Hour, log: quiet}
	if s := second.state(); !s.CheckedAt.IsZero() {
		t.Fatalf("state before restore: %+v", s)
	}
	second.restore(ctx)
	if s := second.state(); !s.OK || s.Records != 3 || !s.FullAt.Equal(time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)) || s.Interval != time.Hour {
		t.Fatalf("restored: %+v", s)
	}
	second.incremental(ctx) // still skipped: its position in the chain is not trusted across a restart
	if s := second.state(); s.Records != 3 || !s.CheckedAt.Equal(time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)) {
		t.Errorf("incremental ran on restored state: %+v", s)
	}

	// this run's own full check replaces it
	second.full(ctx)
	if s := second.state(); !s.FullAt.Equal(clock) {
		t.Errorf("after the run's own check: %+v", s)
	}

	// a break found by the cheap check is saved at once, and shown after the next restart
	st.DB.Exec(`DROP TRIGGER raw_log_records_no_update`)
	tx, _ = st.Begin(ctx)
	tx.AppendRaw(ctx, store.RawRecord{SourceFile: "f", Type: "user", Record: "{}"})
	tx.Commit()
	st.DB.Exec(`UPDATE raw_log_records SET record = '{"x":1}' WHERE id = 4`)
	clock = clock.Add(time.Minute)
	second.incremental(ctx)
	third := &integrity{st: st, now: func() time.Time { return clock }, interval: time.Hour, log: quiet}
	third.restore(ctx)
	if s := third.state(); s.OK || s.BadRecordID != 4 {
		t.Errorf("a break was forgotten across the restart: %+v", s)
	}

	// an unreadable saved time is ignored, not fatal
	st.DB.Exec(`UPDATE meta SET value = 'garbage' WHERE key = 'integrity.full_at'`)
	fourth := &integrity{st: st, now: time.Now, interval: time.Hour, log: quiet}
	fourth.restore(ctx)
	if s := fourth.state(); !s.CheckedAt.IsZero() {
		t.Errorf("garbage was used: %+v", s)
	}
}

func TestSudoChecker(t *testing.T) {
	clock := time.Unix(1000, 0)
	calls := 0
	outputs := map[string]string{
		"ubuntu": "User ubuntu may run the following commands on box:\n    (ALL : ALL) ALL\n    (ALL) NOPASSWD: ALL\n",
		"dev":    "User dev may run the following commands on box:\n    (ALL : ALL) ALL\n",
	}
	run := func(ctx context.Context, u string) (string, error) {
		calls++
		if out, ok := outputs[u]; ok {
			return out, nil
		}
		return "", errors.New("exit status 1")
	}
	s := &sudoChecker{now: func() time.Time { return clock }, run: run, root: false, users: []string{"ubuntu"}}
	if r := s.check(context.Background()); r.Checked || r.Reason != "unknown (sentientd not running as root)" {
		t.Errorf("unprivileged = %+v", r)
	}

	s.root = true
	s.users = nil
	if r := s.check(context.Background()); r.Checked || r.Reason == "" {
		t.Errorf("no users = %+v", r)
	}

	s.users = []string{"dev", "ubuntu", "ghost"}
	r := s.check(context.Background())
	if !r.Checked || len(r.Passwordless) != 1 || r.Passwordless[0] != "ubuntu" || calls != 3 {
		t.Errorf("check = %+v (calls %d)", r, calls)
	}
	s.check(context.Background()) // cached
	if calls != 3 {
		t.Errorf("cache not used: %d calls", calls)
	}
	clock = clock.Add(sudoCacheFor + time.Second)
	s.users = []string{"ghost"}
	if r := s.check(context.Background()); r.Checked || r.Reason != "unknown (sudo -l failed)" {
		t.Errorf("all failed = %+v", r)
	}
}

func TestAgentAccountsAndStorage(t *testing.T) {
	home := t.TempDir()
	other := t.TempDir() // no ~/.claude/projects: not an agent account
	if err := os.MkdirAll(filepath.Join(home, ".claude", "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	me, _ := user.Current()
	got := agentAccounts([]string{home, other, home})
	if len(got) != 1 || got[0] != me.Username {
		t.Errorf("agentAccounts = %v, want [%s]", got, me.Username)
	}

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, store.DBFileName), make([]byte, 1000), 0o600)
	os.WriteFile(filepath.Join(dir, store.DBFileName+"-wal"), make([]byte, 24), 0o600)
	s := storage(dir)
	if s.DBBytes != 1024 || s.FreeBytes <= 0 || s.SizeBytes < s.FreeBytes || s.DBPath != filepath.Join(dir, "sentient.db") {
		t.Errorf("storage = %+v", s)
	}
}
