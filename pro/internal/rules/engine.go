package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/dbtime"
	"github.com/nosaka4i/sentient/pro/internal/store"
)

// Defaults for the settings below.
const (
	DefaultBatch = 2000
	DefaultGrace = 5 * time.Minute
)

// source names the stream of facts the cursor follows.
const source = "kernel"

// Engine reads the kernel events recorded since it last ran, judges each
// against the rules and raises alerts (docs/alert-rule-engine.md).
type Engine struct {
	St    *store.Store
	Rules *File
	// Homes are the home folders `~` stands for in the zones.
	Homes []string
	// IsAgent says whether a program is the coding agent's own binary.
	IsAgent func(binary string) bool
	Log     *slog.Logger
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// Paused, if set, says recording is paused: no pass is made until it is false.
	Paused func() bool
	// Batch is how many events one transaction reads (DefaultBatch when 0).
	Batch int
	// Grace is how long an event waits for its process to be attributed to a
	// session before it is judged without one (DefaultGrace when 0).
	Grace time.Duration

	zones *Zones
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Engine) batch() int {
	if e.Batch > 0 {
		return e.Batch
	}
	return DefaultBatch
}

func (e *Engine) grace() time.Duration {
	if e.Grace > 0 {
		return e.Grace
	}
	return DefaultGrace
}

// Run judges new events every interval until ctx is cancelled.
func (e *Engine) Run(ctx context.Context, interval time.Duration) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	first := true
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if e.Paused != nil && e.Paused() {
				continue
			}
			began := time.Now()
			if first && e.Log != nil {
				e.Log.Info("checking what the kernel saw against the alert rules", "rules_version", e.Rules.Version)
			}
			n, err := e.Once(ctx)
			switch {
			case err != nil && ctx.Err() == nil && e.Log != nil:
				e.Log.Error("alert rules", "err", err)
			case err == nil && first && e.Log != nil:
				e.Log.Info("checked against the alert rules", "alerts_raised_or_counted", n, "took", time.Since(began).Round(time.Millisecond))
			}
			first = false
		}
	}
}

// Once judges every event it can and returns how many alert writes it made. It
// stops at an event whose process is not attributed yet and is younger than
// the grace period; the next pass tries again.
func (e *Engine) Once(ctx context.Context) (int, error) {
	if e.zones == nil {
		z, err := NewZones(e.Rules.Zones, e.Homes)
		if err != nil {
			return 0, err
		}
		e.zones = z
	}
	total := 0
	for {
		n, done, err := e.pass(ctx)
		total += n
		if err != nil || done {
			return total, err
		}
	}
}

// pass is one batch in one transaction. done is true when there is nothing
// more to read now: the end of the events, or an event that must still wait.
func (e *Engine) pass(ctx context.Context) (n int, done bool, err error) {
	tx, err := e.St.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()

	last, version, ok, err := tx.RuleCursor(ctx, source)
	if err != nil {
		return 0, false, err
	}
	if !ok || version != e.Rules.Version {
		last = 0 // a new rules version: read everything again
	}
	kfacts, err := tx.KernelFacts(ctx, last, e.batch())
	if err != nil {
		return 0, false, err
	}
	now := e.now()
	waiting := false
	for _, k := range kfacts {
		f, ok := FromKernel(k, e.IsAgent)
		if !ok {
			last = k.EventID
			continue
		}
		if !f.Attributed() {
			if at, err := dbtime.Parse(f.TS); err == nil && now.Sub(at) < e.grace() {
				waiting = true
				break
			}
		}
		w, err := e.judge(ctx, tx, f, now)
		if err != nil {
			return n, false, err
		}
		n += w
		last = k.EventID
	}
	atEnd := !waiting && len(kfacts) < e.batch()
	if atEnd {
		if _, err := tx.MarkUnmatched(ctx, e.Rules.Version, dbtime.Format(now)); err != nil {
			return n, false, err
		}
	}
	if err := tx.SetRuleCursor(ctx, source, last, e.Rules.Version); err != nil {
		return n, false, err
	}
	if err := tx.Commit(); err != nil {
		return n, false, err
	}
	return n, waiting || atEnd, nil
}

type hit struct {
	rule *Rule
	m    Match
}

// judge matches one fact against every rule and writes the alert. When one act
// matches several rules it is one alert at the highest severity (the first
// such rule on a tie) and the others are recorded as its matches.
func (e *Engine) judge(ctx context.Context, tx *store.Tx, f Fact, now time.Time) (int, error) {
	zone := e.zones.Classify(f)
	if f.Resource == "file" && f.Action == "delete" && f.PromptID != 0 && zone != "scratch" && zone != "agent_log" {
		if err := tx.CountPrompt(ctx, f.PromptID, "delete", f.EventID); err != nil {
			return 0, err
		}
	}
	var hits []hit
	for i := range e.Rules.Rules {
		r := &e.Rules.Rules[i]
		for _, m := range r.Match {
			if matches(m, f, zone) {
				hits = append(hits, hit{r, m})
				break
			}
		}
	}
	if len(hits) == 0 {
		return 0, nil
	}
	best := 0
	for i, h := range hits {
		if severityRank[h.rule.Severity] > severityRank[hits[best].rule.Severity] {
			best = i
		}
	}
	h := hits[best]
	title, why := h.rule.Title, h.rule.Why
	if h.m.Title != "" {
		title = h.m.Title
	}
	if h.m.Why != "" {
		why = h.m.Why
	}
	v := values(f)
	fields, err := json.Marshal(map[string]string{
		"path": f.Path, "path2": f.Path2, "process": filepath.Base(f.Binary), "binary": f.Binary,
		"argv": v["argv"], "zone": zone, "repo": f.Repo,
	})
	if err != nil {
		return 0, fmt.Errorf("alert fields: %w", err)
	}
	group := "p"
	if f.PromptID == 0 {
		group = "x:" + f.ExecID // no prompt: one alert per process
	}
	id, _, err := tx.RaiseAlert(ctx, store.AlertIn{
		TS: f.TS, Severity: h.rule.Severity, Rule: h.rule.ID, GroupKey: group,
		SessionID: f.SessionID, PromptID: f.PromptID, EventID: f.EventID,
		Fields: string(fields), Title: Render(title, v), Why: Render(why, v),
		RulesVersion: e.Rules.Version, Now: dbtime.Format(now),
	})
	if err != nil {
		return 0, err
	}
	for i, other := range hits {
		if i == best {
			continue
		}
		if err := tx.AddAlertMatch(ctx, id, other.rule.ID, other.rule.Severity); err != nil {
			return 0, err
		}
	}
	return 1, nil
}

func matches(m Match, f Fact, zone string) bool {
	if m.Resource != "" && m.Resource != f.Resource {
		return false
	}
	if len(m.Action) > 0 && !slices.Contains(m.Action, f.Action) {
		return false
	}
	if m.By == byNotAgentBinary && f.AgentBinary {
		return false
	}
	if m.Zone != "" && m.Zone != zone {
		return false
	}
	if m.Check != "" && !checks[m.Check](f) {
		return false
	}
	return true
}
