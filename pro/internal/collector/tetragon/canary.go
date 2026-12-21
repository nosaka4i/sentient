package tetragon

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"

	"github.com/nosaka4i/sentient/pro/internal/collector"
)

// Canary checks that Tetragon is reporting what the policy asks for, end to end.
// Every Every it opens a file of its own under Dir (the policy reports opens
// under /tmp) and waits up to Wait for Tetragon's event for that exact path. If
// it never comes, the kernel capture is not working: Tetragon is stuck, the
// policy is missing or stale, or events are being lost. The time since the last
// good probe is recorded as a gap and the Health page warns (docs/canary.md).
//
// It says capture is alive, not that nothing was lost: a short burst that drops
// a few events while the probe's own event gets through is not seen.
type Canary struct {
	Dir   string        // where the probe files go; os.TempDir() when empty
	Every time.Duration // between probes; DefaultCanaryEvery when zero
	Wait  time.Duration // how long a probe waits for its event; 10s when zero
	First time.Duration // before the first probe; 5s when zero
	Now   func() time.Time

	mu      sync.Mutex
	pending map[string]chan struct{}
	seq     int
}

// DefaultCanaryEvery is how often the probe runs.
const DefaultCanaryEvery = time.Minute

func (c *Canary) every() time.Duration { return orDefault(c.Every, DefaultCanaryEvery) }
func (c *Canary) wait() time.Duration  { return orDefault(c.Wait, 10*time.Second) }
func (c *Canary) first() time.Duration { return orDefault(c.First, 5*time.Second) }

func orDefault(d, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return d
}

func (c *Canary) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Canary) dir() string {
	if c.Dir != "" {
		return c.Dir
	}
	return os.TempDir()
}

// Observe is given every event Tetragon reports, before anything is filtered.
func (c *Canary) Observe(r *tetragon.GetEventsResponse) {
	k := r.GetProcessKprobe()
	if k == nil || k.GetFunctionName() != "security_file_open" {
		return
	}
	f := argPath(k.GetArgs(), 0)
	if f.path == "" {
		return
	}
	c.mu.Lock()
	ch, ok := c.pending[f.path]
	if ok {
		delete(c.pending, f.path)
	}
	c.mu.Unlock()
	if ok {
		close(ch)
	}
}

// probe opens a new file and reports whether Tetragon told us about it in time.
// err is set when the file cannot be made, which says nothing about Tetragon.
func (c *Canary) probe(ctx context.Context) (seen bool, err error) {
	c.mu.Lock()
	c.seq++
	path := filepath.Join(c.dir(), fmt.Sprintf(".sentient-canary-%d-%d", os.Getpid(), c.seq))
	ch := make(chan struct{})
	if c.pending == nil {
		c.pending = map[string]chan struct{}{}
	}
	c.pending[path] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, path)
		c.mu.Unlock()
	}()

	if err := os.WriteFile(path, nil, 0o600); err != nil {
		return false, err
	}
	defer os.Remove(path)

	t := time.NewTimer(c.wait())
	defer t.Stop()
	select {
	case <-ch:
		return true, nil
	case <-t.C:
		return false, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// silentReason is what the gap and the Health warning say.
const silentReason = "Tetragon is not reporting file opens (a test file sentientd opened was never reported): the policy is missing or stale, Tetragon is stuck, or its events are being lost"

// Run probes until ctx is done. Gaps go to sink; status, when set, tells the
// Health page. A probe is skipped while the collector is not connected: that
// outage is recorded by the collector itself.
func (c *Canary) Run(ctx context.Context, sink collector.Sink, status *collector.Status) {
	lastOK := c.now()
	var gap int64
	var warned bool
	wait := c.first()
	for {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		wait = c.every()
		if status != nil && status.Snapshot(c.now()).State != collector.Connected {
			lastOK = c.now() // not watching anyway; the outage has its own gap
			continue
		}
		seen, err := c.probe(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if !warned {
				warned = true
				// the probe could not be made: nothing is known about Tetragon
				fmt.Fprintf(os.Stderr, "sentientd: the capture check cannot write in %s: %v\n", c.dir(), err)
			}
			continue
		}
		now := c.now()
		switch {
		case seen:
			lastOK = now
			status.SetSilent("", now)
			if gap != 0 {
				if sink.GapClosed(ctx, gap, now) == nil {
					gap = 0
				}
			}
		case gap == 0:
			status.SetSilent(silentReason, lastOK)
			if id, err := sink.GapOpened(ctx, lastOK, silentReason); err == nil {
				gap = id
			}
		}
	}
}
