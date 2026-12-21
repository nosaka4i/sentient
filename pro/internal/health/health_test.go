package health

import (
	"strings"
	"testing"
	"time"
)

func TestProblemsAndWarnings(t *testing.T) {
	r := &Report{}
	if p, w := r.Problems(), r.Warnings(); len(p) != 0 || len(w) != 0 {
		t.Errorf("empty report: problems %+v, warnings %+v", p, w)
	}

	r = &Report{
		Integrity: Integrity{CheckedAt: time.Now(), OK: false, BadRecordID: 7},
		Sudo:      Sudo{Checked: true, Passwordless: []string{"ubuntu", "dev"}},
		Ingest:    []IngestAgent{{Agent: "claude", Unknown: 1}},
		Storage:   Storage{FreeBytes: 5, SizeBytes: 100, UsedPct: 95},
	}
	// what is wrong with sentient itself: Health's
	p := r.Problems()
	if len(p) != 2 { // the unknown record is not one of them
		t.Fatalf("problems = %d: %+v", len(p), p)
	}
	if !p[0].Critical || p[0].What != "Hash chain broken" || p[0].Headline != "Integrity check failed" {
		t.Errorf("first problem = %+v", p[0])
	}
	if p[1].What != "Disk filling up" || p[1].Critical {
		t.Errorf("disk problem = %+v", p[1]) // not paused: only a warning sign, whatever the share
	}
	// what is true of the agents: the dashboard's
	w := r.Warnings()
	if len(w) != 2 || w[0].Account != "ubuntu" || w[1].Account != "dev" || w[0].FixHref == "" {
		t.Errorf("warnings = %+v", w)
	}

	// A chain that hasn't been checked yet isn't broken, and records of types
	// sentient does not interpret yet are neither (agents add types).
	r = &Report{Integrity: Integrity{OK: false}, Ingest: []IngestAgent{{Unknown: 2}, {Unknown: 3}}}
	if p, w := r.Problems(), r.Warnings(); len(p) != 0 || len(w) != 0 {
		t.Errorf("problems %+v, warnings %+v", p, w)
	}
}

func TestCaptureWarnings(t *testing.T) {
	policyAt := func(level string) Capture {
		return Capture{Enabled: true, Level: "essential", PolicyKnown: true, PolicyLevel: level}
	}
	// agreeing, unknown, or capture off: nothing to say
	for name, c := range map[string]Capture{
		"agree":       policyAt("essential"),
		"unknown":     {Enabled: true, Level: "essential"},
		"capture off": {Level: "essential", PolicyKnown: true, PolicyLevel: "complete"},
	} {
		if w := (&Report{Capture: c}).Problems(); len(w) != 0 {
			t.Errorf("%s: warnings = %+v", name, w)
		}
	}
	w := (&Report{Capture: policyAt("complete")}).Problems()
	if len(w) != 1 || w[0].Critical || w[0].What != "The Tetragon policy records at complete, sentientd is set to essential" ||
		!strings.Contains(w[0].Why, "sen policy --verbosity essential") {
		t.Errorf("mismatch warning = %+v", w)
	}
}

func TestLostCollectorWarnsOnlyAfterTheGracePeriod(t *testing.T) {
	now := time.Date(2026, 11, 5, 14, 12, 0, 0, time.UTC)
	lost := func(since time.Duration, on bool, state string) *Report {
		return &Report{CheckedAt: now, Collector: Collector{On: on, System: "Tetragon", State: state,
			Since: now.Add(-since), LastError: "connect to unix:///t.sock: permission denied"}}
	}
	for name, r := range map[string]*Report{
		"a routine restart":      lost(10*time.Second, true, "reconnecting"),
		"connected":              lost(time.Hour, true, "connected"),
		"connecting at start":    lost(time.Hour, true, "connecting"),
		"agent logs only":        lost(time.Hour, false, "reconnecting"),
		"just under the grace":   lost(CollectorGrace-time.Second, true, "reconnecting"),
		"no collector, no state": {CheckedAt: now},
	} {
		if w := r.Problems(); len(w) != 0 {
			t.Errorf("%s: warnings = %+v", name, w)
		}
	}
	w := lost(CollectorGrace, true, "reconnecting").Problems()
	if len(w) != 1 || !w[0].Critical || w[0].Headline != "Kernel capture lost" || w[0].What != "Tetragon is not reachable" ||
		!strings.Contains(w[0].Why, "permission denied") || !strings.Contains(w[0].Why, "marked not compared") {
		t.Fatalf("warnings = %+v", w)
	}
	r := lost(4*time.Minute, true, "reconnecting")
	r.Collector.LastError = ""
	if w := r.Problems(); len(w) != 1 || strings.Contains(w[0].Why, "Last error") {
		t.Errorf("no error text known: %+v", w)
	}
}

func TestSilentCollectorWarnsWhileConnected(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	r := &Report{CheckedAt: now, Collector: Collector{On: true, System: "Tetragon", State: "connected"}}
	if w := r.Problems(); len(w) != 0 {
		t.Fatalf("warnings = %+v", w)
	}
	r.Collector.Silent, r.Collector.SilentSince = "no event", now.Add(-time.Minute)
	w := r.Problems()
	if len(w) != 1 || !w[0].Critical || w[0].Headline != "Kernel capture not working" || !strings.Contains(w[0].Why, "sen policy --check") {
		t.Fatalf("warnings = %+v", w)
	}
}

func TestDiskWarningsFollowTheUsedShare(t *testing.T) {
	at := func(used int, high int, paused bool) []Warning {
		return (&Report{Storage: Storage{SizeBytes: 100_000_000_000, UsedPct: used, HighPct: high, LowPct: max(high-5, 0), Paused: paused, DBBytes: 700_000_000}}).Problems()
	}
	if w := at(69, 80, false); len(w) != 0 {
		t.Errorf("69%% used: %+v", w)
	}
	w := at(70, 80, false)
	if len(w) != 1 || w[0].Critical || w[0].What != "Disk filling up" || !strings.Contains(w[0].Why, "700 MB") ||
		!strings.Contains(w[0].Why, "70%") || !strings.Contains(w[0].Why, "At 80% sentientd pauses recording") {
		t.Errorf("70%% used: %+v", w)
	}
	if w := at(79, 80, false); len(w) != 1 || w[0].Critical {
		t.Errorf("79%% used: %+v", w)
	}
	// paused: critical, with its own headline, and the numbers in the text
	w = at(81, 80, true)
	if len(w) != 1 || !w[0].Critical || w[0].Headline != "Recording paused" || w[0].What != "Recording paused: the disk is 81% used" ||
		!strings.Contains(w[0].Why, "stops recording at 80% used") || !strings.Contains(w[0].Why, "resumes at 75% used") ||
		!strings.Contains(w[0].Why, "700 MB") || !strings.Contains(w[0].Why, "Nothing is deleted automatically") {
		t.Errorf("paused: %+v", w)
	}
	// the warning is always 10 points before the stop, whatever it is set to
	if w := at(49, 60, false); len(w) != 0 {
		t.Errorf("49%% used, stop at 60: %+v", w)
	}
	if w := at(50, 60, false); len(w) != 1 {
		t.Errorf("50%% used, stop at 60: %+v", w)
	}
	// a daemon that does not say its threshold: the warning stays at 70
	if w := at(70, 0, false); len(w) != 1 || strings.Contains(w[0].Why, "pauses") {
		t.Errorf("unknown threshold: %+v", w)
	}
	if w := (&Report{}).Problems(); len(w) != 0 {
		t.Errorf("size unknown: %+v", w)
	}
}
