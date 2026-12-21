package daemon

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/store"
)

func testLog(t *testing.T) *slog.Logger {
	t.Helper()
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestCloseGoneAgentsEndsOnlyTheOnesNoLongerRunning(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tx, _ := st.Begin(ctx)
	sid, _ := tx.UpsertSession(ctx, store.Session{Agent: "claude", AgentSessionID: "s", TS: "2026-10-17T09:00:00.000000000Z"})
	for _, p := range []store.Process{
		{ExecID: "gone", Collector: "tetragon", PID: 10, Binary: "/opt/claude", StartedAt: "2026-10-17T08:00:00.000000000Z"},
		{ExecID: "gone-sh", Collector: "tetragon", PID: 11, ParentExecID: "gone", Binary: "/bin/bash", StartedAt: "2026-10-17T08:30:00.000000000Z"},
		{ExecID: "live", Collector: "tetragon", PID: 20, Binary: "/opt/claude", StartedAt: "2026-10-17T07:00:00.000000000Z"},
	} {
		if err := tx.AddProcess(ctx, p); err != nil {
			t.Fatal(err)
		}
		if err := tx.AttributeProcess(ctx, p.ExecID, sid, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	alive := func(pid int64, _ time.Time) bool { return pid == 20 }
	n, err := closeGoneAgents(ctx, st, alive, testLog(t))
	if err != nil || n != 1 {
		t.Fatalf("closed %d, %v; want 1", n, err)
	}
	var gone, live *string
	st.DB.QueryRow(`SELECT exited_at FROM processes WHERE exec_id = 'gone'`).Scan(&gone)
	st.DB.QueryRow(`SELECT exited_at FROM processes WHERE exec_id = 'live'`).Scan(&live)
	if gone == nil || *gone != "2026-10-17T08:30:00.000000000Z" { // when its last command started, not now
		t.Errorf("gone ended %v", gone)
	}
	if live != nil {
		t.Errorf("a running agent was ended: %v", *live)
	}
	// nothing left to close the second time
	if n, err := closeGoneAgents(ctx, st, alive, testLog(t)); err != nil || n != 0 {
		t.Errorf("second pass closed %d, %v", n, err)
	}
}

func TestPidAliveSeesThisProcessButNotAnOtherOneWithTheSamePid(t *testing.T) {
	started, ok := linuxStartTime(int64(os.Getpid()))
	if !ok {
		t.Skip("no /proc here")
	}
	if !pidAlive(int64(os.Getpid()), started) {
		t.Error("this process is alive")
	}
	if pidAlive(int64(os.Getpid()), started.Add(-3*time.Hour)) {
		t.Error("a process that started hours before this one's pid was handed out is not it (pid reuse)")
	}
	if pidAlive(0, started) || pidAlive(-1, started) {
		t.Error("no such pid")
	}
	if pidAlive(1<<22+12345, started) {
		t.Error("a pid nobody has")
	}
}

func TestStartFromProc(t *testing.T) {
	// field 2 holds spaces and a parenthesis; start time is field 22
	line := []byte("123 (a (weird) name) S 1 123 123 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 5000 1000 100 18446744073709551615")
	got, ok := startFromProc(line, 1_700_000_000)
	if !ok || !got.Equal(time.Unix(1_700_000_000, 0).Add(50*time.Second)) {
		t.Errorf("start = %v %v, want boot + 50s", got, ok)
	}
	for name, tc := range map[string]struct {
		line []byte
		boot int64
	}{
		"no paren":  {[]byte("123 nothing"), 1},
		"short":     {[]byte("1 (x) S 1 2"), 1},
		"no boot":   {line, 0},
		"not a num": {[]byte("1 (x) S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 abc"), 1},
	} {
		if _, ok := startFromProc(tc.line, tc.boot); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}
