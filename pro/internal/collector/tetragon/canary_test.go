package tetragon

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"

	"github.com/nosaka4i/sentient/pro/internal/collector"
)

func newCanary(dir string) *Canary {
	return &Canary{Dir: dir, First: time.Millisecond, Every: 20 * time.Millisecond, Wait: 60 * time.Millisecond}
}

// reporter plays Tetragon: while on is set it reports every probe file it finds.
func reporter(ctx context.Context, c *Canary, dir string, on *atomic.Bool) {
	for ctx.Err() == nil {
		if on.Load() {
			m, _ := filepath.Glob(filepath.Join(dir, ".sentient-canary-*"))
			for _, p := range m {
				file := &tetragon.KprobeArgument{Arg: &tetragon.KprobeArgument_FileArg{FileArg: &tetragon.KprobeFile{Path: p}}}
				c.Observe(kprobeEvent(proc("e", "", "/usr/bin/sentientd", ""), "security_file_open", file))
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func (r *recorder) gapCount() (n, closed int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, g := range r.gaps {
		n++
		if g.closedFlag {
			closed++
		}
	}
	return
}

func TestCanaryRecordsAGapWhenNoEventArrivesAndClosesItWhenEventsReturn(t *testing.T) {
	dir := t.TempDir()
	c := newCanary(dir)
	rec := newRecorder()
	st := collector.NewStatus("Tetragon", "eBPF", "socket", "x", time.Now())
	st.SetState(collector.Connected, time.Now(), "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var on atomic.Bool
	go reporter(ctx, c, dir, &on)
	go c.Run(ctx, rec, st)

	// Tetragon silent: a gap opens and the status says why
	waitFor(t, "a gap", func() bool { n, _ := rec.gapCount(); return n == 1 })
	if s := st.Snapshot(time.Now()); s.Silent == "" || s.SilentSince.IsZero() {
		t.Errorf("silent = %q since %v", s.Silent, s.SilentSince)
	}
	time.Sleep(150 * time.Millisecond)
	if n, _ := rec.gapCount(); n != 1 {
		t.Errorf("%d gaps for one outage", n)
	}

	// events return: the gap closes and the warning clears
	on.Store(true)
	waitFor(t, "the gap to close", func() bool { _, closed := rec.gapCount(); return closed == 1 })
	waitFor(t, "the status to clear", func() bool { return st.Snapshot(time.Now()).Silent == "" })
	if n, _ := rec.gapCount(); n != 1 {
		t.Errorf("%d gaps after recovery", n)
	}
}

func TestCanaryIsQuietWhileEventsArrive(t *testing.T) {
	dir := t.TempDir()
	c := newCanary(dir)
	rec := newRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var on atomic.Bool
	on.Store(true)
	go reporter(ctx, c, dir, &on)
	go c.Run(ctx, rec, nil)
	time.Sleep(300 * time.Millisecond)
	if n, _ := rec.gapCount(); n != 0 {
		t.Errorf("%d gaps while events arrive", n)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".sentient-canary-*")); len(m) > 1 {
		t.Errorf("probe files left behind: %v", m)
	}
}

// An outage of the connection has its own gap; the canary adds nothing to it.
func TestCanarySkipsWhileTheCollectorIsNotConnected(t *testing.T) {
	dir := t.TempDir()
	c := newCanary(dir)
	rec := newRecorder()
	st := collector.NewStatus("Tetragon", "eBPF", "socket", "x", time.Now())
	st.SetState(collector.Reconnecting, time.Now(), "down")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx, rec, st)
	time.Sleep(250 * time.Millisecond)
	if n, _ := rec.gapCount(); n != 0 {
		t.Errorf("%d gaps while not connected", n)
	}
}

// A probe that cannot be made says nothing about Tetragon.
func TestCanaryDoesNothingWhenItCannotWriteItsFile(t *testing.T) {
	c := newCanary(filepath.Join(t.TempDir(), "missing"))
	rec := newRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx, rec, nil)
	time.Sleep(250 * time.Millisecond)
	if n, _ := rec.gapCount(); n != 0 {
		t.Errorf("%d gaps without a probe", n)
	}
}

func TestCanaryIgnoresOtherEvents(t *testing.T) {
	c := newCanary(t.TempDir())
	c.Observe(execEvent(proc("e", "", "/bin/x", "")))
	c.Observe(kprobeEvent(proc("e", "", "/bin/x", ""), "tcp_connect"))
	c.Observe(kprobeEvent(proc("e", "", "/bin/x", ""), "security_file_open")) // no path
	c.Observe(kprobeEvent(proc("e", "", "/bin/x", ""), "security_file_open",
		&tetragon.KprobeArgument{Arg: &tetragon.KprobeArgument_FileArg{FileArg: &tetragon.KprobeFile{Path: "/tmp/other"}}}))
}

func TestCanaryDefaults(t *testing.T) {
	var c Canary
	if c.every() != DefaultCanaryEvery || c.wait() != 10*time.Second || c.first() != 5*time.Second || c.dir() == "" || c.now().IsZero() {
		t.Error("defaults wrong")
	}
}
