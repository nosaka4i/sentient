package web

import (
	"strings"
	"testing"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/api"
	"github.com/nosaka4i/sentient/pro/internal/health"
)

func healthReport() *health.Report {
	return &health.Report{
		CheckedAt:     now,
		HistoryBegins: now.Add(-(30*time.Hour + 28*time.Minute)),
		Daemon: health.Daemon{
			Version: "0.0.1", Started: now.Add(-(12*time.Hour + 32*time.Minute)), CPUPercent: 0.42, CPUWindow: 5 * time.Minute,
			RSSBytes: 31_000_000, Socket: "/run/sentient/sentientd.sock", User: "root", Root: true,
		},
		API: health.API{
			Since: now.Add(-12 * time.Hour), Requests: 18204, PerSecNow: 2.1,
			P50: 4 * time.Millisecond, P95: 22 * time.Millisecond, P99: 61 * time.Millisecond, LatencyCount: 1024,
			Errors: 3, ErrorsByCode: []health.NamedCount{{Name: "Unavailable", Count: 2}, {Name: "DeadlineExceeded", Count: 1}},
			Methods: []health.NamedCount{{Name: "Status", Count: 14880}, {Name: "Health", Count: 3324}},
			Clients: []string{"sen serve", "sen status"},
		},
		Storage: health.Storage{DataDir: "/opt/sentient/data", DBPath: "/opt/sentient/data/sentient.db",
			DBBytes: 1_600_000_000, FreeBytes: 118_000_000_000, SizeBytes: 240_000_000_000, UsedPct: 51, HighPct: 80, LowPct: 75,
			KernelEventBytes: 960_000_000, AgentLogBytes: 500_000_000, BytesAt: now.Add(-25 * time.Minute)},
		Ingest: []health.IngestAgent{
			{Agent: "claude", LastRecord: now.Add(-400 * time.Millisecond), Files: 38},
			{Agent: "codex", LastRecord: now.Add(-50 * time.Hour), Files: 11, Unknown: 0},
		},
		Integrity: health.Integrity{CheckedAt: now.Add(-40 * time.Minute), FullAt: now.Add(-40 * time.Minute),
			Records: 2481906, OK: true, Interval: time.Hour},
		Agents: []health.Agent{{Agent: "claude", Version: "2.1.302", Logs: "~/.claude/projects"}, {Agent: "codex", Logs: "~/.codex/sessions"}},
		Live:   []health.LiveSession{{SessionID: "9c1e0000-x", Agent: "codex", Repo: "git-backlog", LastActivity: now}},
		Sudo:   health.Sudo{Checked: true, Passwordless: []string{"ubuntu"}},
	}
}

func TestHealthPage(t *testing.T) {
	resp, body := get(t, newTestServer(t, &fakeSource{health: healthReport()}), "/health", "127.0.0.1:7357")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d\n%s", resp.StatusCode, body)
	}
	for _, want := range []string{
		`<title>sentient · health</title>`,
		`<meta http-equiv="refresh" content="30">`, // a status page with nothing to open: it keeps itself current
		`<a class="icon-btn" href="/health" aria-current="page"`,
		`<main class="wrap sub">`,
		`<a class="back" href="/">&larr; Dashboard</a>`,
		// one warning (passwordless sudo): a warning is not a health state; the dashboard shows it
		`<span class="okdot" role="img" aria-label="ok"></span>All systems normal`,
		`last checked <time`,
		`sentientd · root`,
		`<span class="num">12h 32m</span>`,
		`<span class="num">0.4%</span>`, `avg last 5m`,
		`<span class="num">31 MB</span>`,
		`<span class="num txt mono">/run/sentient/sentientd.sock</span>`,
		`<span class="num txt">ubuntu</span>`, // sudo tile
		`<section class="card muted" aria-labelledby="h-cap">`,
		`<span class="state-off">agent logs only</span>`,
		`gRPC on /run/sentient/sentientd.sock`,
		`<span class="num">18,204</span>`, `2.1 / sec now`,
		`<span class="num">4 <small>ms</small></span>`, `p50 · p95 22 ms · p99 61 ms`,
		`Unavailable 2 · DeadlineExceeded 1`,
		`sen serve · sen status`,
		`<span class="num">Status</span>`, `Status 14,880 · Health 3,324`,
		`<span class="num">1.6 GB</span>`, `data/sentient.db`,
		`<span class="num">960 MB</span>`, `60% of the database · measured 25m ago`, // kernel events
		`<span class="num">500 MB</span>`, `31% of the database · measured 25m ago`, // agent logs
		`<span class="num">118 GB</span>`, `of 240 GB`,
		`<span class="v">38 <small>jsonl</small></span>`,
		`Verified <span class="okt"`, `2,481,906 agent log records checked`,
		`Agents <span class="count">(2)</span>`,
		`<b>claude code</b>`, `<use href="#i-claude"/></svg>2.1.302`,
		`<a class="tile" href="/session/9c1e0000-x" title="Open the running session">`,
		`<span class="running-dot" aria-hidden="true"></span>1 <small>running</small>`,
		`codex · git-backlog · 9c1e`,
		`<code>sen health</code> (later)`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("health page missing %q", want)
		}
	}
	// the time since an agent's newest record is not a lag: it is idle time, and the
	// last-record column already says it
	wantNone(t, body, `<span>Lag</span>`, `<span class="k">Lag</span>`)
}

// Health is about sentient itself: its own problems make the headline, and a
// finding about the agents (passwordless sudo) never does.
func TestHealthSubheaderFollowsTheCollector(t *testing.T) {
	_, body := get(t, newTestServer(t, &fakeSource{health: healthReport()}), "/health", "127.0.0.1:7357") // agent logs only
	wantAll(t, body, `Recording agent logs · `)
	wantNone(t, body, `kernel capture not set up yet`, `and kernel events`)

	wantAll(t, problemsBody(t, withCollector(tetragonUp())), `Recording agent logs and kernel events · `)
}

// The sizes are measured in the background; until the first measure the tiles
// say so, and the page never shows a made-up zero.
func TestStorageTilesSayWhenTheSizesAreNotMeasuredYet(t *testing.T) {
	r := healthReport()
	r.Storage.KernelEventBytes, r.Storage.AgentLogBytes, r.Storage.BytesAt = 0, 0, time.Time{}
	_, body := get(t, newTestServer(t, &fakeSource{health: r}), "/health", "127.0.0.1:7357")
	wantAll(t, body, `not measured yet · measured after each integrity check`)
	wantNone(t, body, `of the database · measured`)
}

func TestHealthHeadlineFollowsSentientsOwnProblems(t *testing.T) {
	sudoOnly := healthReport() // only an agent warning
	_, body := get(t, newTestServer(t, &fakeSource{health: sudoOnly}), "/health", "127.0.0.1:7357")
	wantAll(t, body, `<span class="okdot" role="img" aria-label="ok"></span>All systems normal`)
	wantNone(t, body, `no problems`, `okdot warn`, `okdot bad`, `Running, with`, `has passwordless sudo`, `class="notice`)

	disk := healthReport()
	disk.Storage.FreeBytes, disk.Storage.UsedPct = 1_000_000_000, 99
	_, body = get(t, newTestServer(t, &fakeSource{health: disk}), "/health", "127.0.0.1:7357")
	wantAll(t, body, `okdot warn`, `Running, with 1 problem`, `<strong>1 problem</strong>`, `Disk filling up`, `class="notice`)
	wantNone(t, body, `All systems normal`)

	bad := healthReport()
	bad.Integrity = health.Integrity{CheckedAt: now, FullAt: now, OK: false, BadRecordID: 42, Interval: time.Hour}
	_, body = get(t, newTestServer(t, &fakeSource{health: bad}), "/health", "127.0.0.1:7357")
	wantAll(t, body, `okdot bad`, `Integrity check failed`, `Hash chain broken`)
	wantNone(t, body, `All systems normal`)
}

// Findings about the agents are on the dashboard, in a card of their own apart
// from the alerts, and in full on /warnings; sentient's own problems are on Health.
func TestWarningsAreOnTheDashboardAndOwnPage(t *testing.T) {
	r := healthReport() // passwordless sudo
	r.Storage.FreeBytes, r.Storage.UsedPct = 1_000_000_000, 99
	src := &fakeSource{st: fullStatus(), health: r}
	_, body := get(t, newTestServer(t, src), "/", "127.0.0.1:7357")
	wantAll(t, body,
		`<h2 id="h-warn">Warnings <span class="count">(1)</span></h2>`,
		`Agent account &#39;ubuntu&#39; has passwordless sudo`,
		`href="/warnings"`,
		`Needs attention <span class="count">(0)</span>`, // the alerts' count is not touched by them
		`Nothing needs your attention`,
	)
	wantNone(t, body, `class="notice`, `Disk filling up`) // short rows; why and fix are on /warnings; the disk is Health's

	_, body = get(t, newTestServer(t, src), "/warnings", "127.0.0.1:7357")
	wantAll(t, body, `<h1>Warnings <span class="count">(1)</span></h1>`, `has passwordless sudo`,
		`href="https://github.com/nosaka4i/sentient#passwordless-sudo"`, `class="notice`)
	wantNone(t, body, `Disk filling up`)

	// more than the dashboard lists
	many := healthReport()
	many.Sudo = health.Sudo{Checked: true, Passwordless: []string{"a", "b", "c", "d", "e"}}
	_, body = get(t, newTestServer(t, &fakeSource{st: fullStatus(), health: many}), "/", "127.0.0.1:7357")
	wantAll(t, body, `Warnings <span class="count">(5)</span>`, `2 more`)

	clean := healthReport()
	clean.Sudo = health.Sudo{Checked: true}
	_, body = get(t, newTestServer(t, &fakeSource{st: fullStatus(), health: clean}), "/", "127.0.0.1:7357")
	wantNone(t, body, `id="h-warn"`)
	_, body = get(t, newTestServer(t, &fakeSource{st: fullStatus(), health: clean}), "/warnings", "127.0.0.1:7357")
	wantAll(t, body, `No warnings`)

	// Health unreachable: the dashboard still shows, without the card
	_, body = get(t, newTestServer(t, &fakeSource{st: fullStatus()}), "/", "127.0.0.1:7357")
	wantAll(t, body, `Needs attention`)
	wantNone(t, body, `id="h-warn"`)
}

// A check older than the start is the last run's: the tile says so, until this
// run's first full check replaces it.
func TestTheHashChainTileSaysWhenTheResultIsFromBeforeTheRestart(t *testing.T) {
	r := healthReport() // sentientd started 12h32m ago; its check ran 40 minutes ago
	_, body := get(t, newTestServer(t, &fakeSource{health: r}), "/health", "127.0.0.1:7357")
	wantAll(t, body, `Verified`)
	wantNone(t, body, `from before the restart`)

	r.Integrity.CheckedAt, r.Integrity.FullAt = now.Add(-20*time.Hour), now.Add(-20*time.Hour)
	_, body = get(t, newTestServer(t, &fakeSource{health: r}), "/health", "127.0.0.1:7357")
	wantAll(t, body, `Verified`, `from before the restart · last check`)
}

func TestTheHashChainTileCoversTheKernelEventsToo(t *testing.T) {
	r := healthReport()
	r.Integrity = health.Integrity{CheckedAt: now, FullAt: now, OK: true, Records: 2000, KernelRecords: 913452, Interval: time.Hour}
	_, body := get(t, newTestServer(t, &fakeSource{health: r}), "/health", "127.0.0.1:7357")
	wantAll(t, body, `2,000 agent log records and 913,452 kernel events checked`, `Verified`)

	for name, in := range map[string]health.Integrity{
		"kernel":  {CheckedAt: now, FullAt: now, BadKernelEventID: 77, Interval: time.Hour},
		"both":    {CheckedAt: now, FullAt: now, BadRecordID: 5, BadKernelEventID: 77, Interval: time.Hour},
		"records": {CheckedAt: now, FullAt: now, BadRecordID: 5, Interval: time.Hour},
	} {
		r.Integrity = in
		_, body = get(t, newTestServer(t, &fakeSource{health: r}), "/health", "127.0.0.1:7357")
		switch name {
		case "kernel":
			wantAll(t, body, `Broken at kernel event #77`)
			wantNone(t, body, `Broken at record`)
		case "both":
			wantAll(t, body, `Broken at log record #5 and kernel event #77`)
		case "records":
			wantAll(t, body, `Broken at record #5`)
		}
		dash := problemsBody(t, func(h *health.Report) { h.Integrity = in })
		switch name {
		case "kernel":
			wantAll(t, dash, `A stored kernel event was changed or removed after it was written.`)
			wantNone(t, dash, `agent log record was changed`)
		case "both":
			wantAll(t, dash, `A stored agent log record and a stored kernel event were changed or removed`)
		case "records":
			wantAll(t, dash, `A stored agent log record was changed or removed after it was written.`)
		}
	}
}

func TestHealthPageStates(t *testing.T) {
	r := healthReport()
	r.Integrity = health.Integrity{CheckedAt: now, FullAt: now, OK: false, BadRecordID: 42, Interval: time.Hour}
	r.Sudo = health.Sudo{Reason: "unknown (sentientd not running as root)"}
	r.Ingest[0].Unknown = 3
	r.Storage.FreeBytes, r.Storage.UsedPct = 1_000_000_000, 99
	r.Live = nil
	r.API = health.API{Since: now}
	r.HistoryBegins = time.Time{}
	r.Daemon.CPUWindow = 2 * time.Second
	_, body := get(t, newTestServer(t, &fakeSource{health: r}), "/health", "127.0.0.1:7357")
	for _, want := range []string{
		`okdot bad`, `Integrity check failed`,
		`Broken at record #42`,
		`<span class="num txt">unknown</span>`, `unknown (sentientd not running as root)`,
		`none active in the last 5m`,
		`no requests yet`,
		`nothing recorded yet`,
		`measuring (just started)`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("health page missing %q", want)
		}
	}

	r.Integrity = health.Integrity{Interval: time.Hour}
	r.Sudo = health.Sudo{Checked: true}
	_, body = get(t, newTestServer(t, &fakeSource{health: r}), "/health", "127.0.0.1:7357")
	for _, want := range []string{"Not checked yet", `<span class="num txt">none</span>`} {
		if !strings.Contains(body, want) {
			t.Errorf("health page missing %q", want)
		}
	}
}

func TestHealthDown(t *testing.T) {
	resp, body := get(t, newTestServer(t, &fakeSource{err: api.ErrUnreachable}), "/health", "127.0.0.1:7357")
	if resp.StatusCode != 503 || !strings.Contains(body, "sentientd is not reachable") {
		t.Errorf("down: %d", resp.StatusCode)
	}
}

func TestFormatters(t *testing.T) {
	for d, want := range map[time.Duration]string{
		45 * time.Second: "45s", 5 * time.Minute: "5m", 2 * time.Hour: "2h",
		12*time.Hour + 32*time.Minute: "12h 32m", 72 * time.Hour: "3d", 76 * time.Hour: "3d 4h",
	} {
		if got := uptime(d); got != want {
			t.Errorf("uptime(%v) = %q, want %q", d, got, want)
		}
	}
	if msNum(400*time.Microsecond) != "0.4" || msNum(4*time.Millisecond) != "4" || msNum(61*time.Millisecond) != "61" {
		t.Error("msNum")
	}
	if shortPath("/opt/sentient/data/sentient.db") != "data/sentient.db" || shortPath("x.db") != "x.db" {
		t.Error("shortPath")
	}
	if clock(now.Add(-time.Hour), now) != now.Add(-time.Hour).Format("15:04:05") {
		t.Error("clock today")
	}
	if agentName("codex") != "codex" {
		t.Error("agentName")
	}
}

// problemsBody is the Health page for a report the test changes: where sentient's own problems are listed in full.
func problemsBody(t *testing.T, mutate func(*health.Report)) string {
	t.Helper()
	rep := healthReport()
	mutate(rep)
	resp, body := get(t, newTestServer(t, &fakeSource{health: rep, st: fullStatus()}), "/health", "127.0.0.1:7357")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	return body
}

func captureBody(t *testing.T, mutate func(*health.Report)) string {
	t.Helper()
	rep := healthReport()
	mutate(rep)
	resp, body := get(t, newTestServer(t, &fakeSource{health: rep}), "/health", "127.0.0.1:7357")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	return body
}

func TestHealthCaptureCardMatching(t *testing.T) {
	body := captureBody(t, func(r *health.Report) {
		r.Capture = health.Capture{Enabled: true, Level: "essential", PolicyKnown: true, PolicyLevel: "essential",
			PolicyFile: "/etc/tetragon/tetragon.tp.d/sentient.yaml", PolicyInstalled: now.Add(-48 * time.Hour)}
	})
	for _, want := range []string{
		`<h2 id="h-cap">Kernel capture</h2>`, `<span class="state-ok"><span class="okdot"></span>recording</span>`,
		`<span class="lbl"><b>level</b> / policy</span>`,
		`<span class="num txt">essential <span class="okt"`, `default · build caches, toolchains and system libraries are not recorded`,
		`policy matches · installed `,
		`<span class="lbl"><b>disk</b> used</span>`, `<span class="num">51 <small>%</small></span>`, `whole disk: 118 GB free of 240 GB · recording pauses at 80%`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, bad := range []string{`warnstate`, `does not match`, `The Tetragon policy records at`, `<b>policy</b>`} {
		if strings.Contains(body, bad) {
			t.Errorf("page has %q although the levels agree", bad)
		}
	}
}

func TestHealthCaptureCardMismatch(t *testing.T) {
	body := captureBody(t, func(r *health.Report) {
		r.Capture = health.Capture{Enabled: true, Level: "essential", PolicyKnown: true, PolicyLevel: "complete", PolicyFile: "/p.yaml"}
	})
	for _, want := range []string{
		`class="tile warnstate"`, `does not match sentientd · restart sentientd with --verbosity complete, or sen policy --verbosity essential`,
		`<span class="okdot warn"></span>recording`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	wantAll(t, problemsBody(t, func(r *health.Report) {
		r.Capture = health.Capture{Enabled: true, Level: "essential", PolicyKnown: true, PolicyLevel: "complete", PolicyFile: "/p.yaml"}
	}), `The Tetragon policy records at complete, sentientd is set to essential`,
		`Either restart sentientd with --verbosity complete to match the policy`)
}

func TestHealthCaptureCardOffAndUnknown(t *testing.T) {
	body := captureBody(t, func(r *health.Report) { r.Capture = health.Capture{Level: "essential"} })
	if !strings.Contains(body, `<section class="card muted" aria-labelledby="h-cap">`) || !strings.Contains(body, `Nothing independent confirms them`) ||
		!strings.Contains(body, `Start sentientd with --tetragon to add kernel evidence`) ||
		!strings.Contains(body, `<span class="state-off">agent logs only</span>`) {
		t.Errorf("capture off:\n%s", body)
	}
	body = captureBody(t, func(r *health.Report) {
		r.Capture = health.Capture{Enabled: true, Level: "complete", PolicyFile: "/opt/p.yaml"}
	})
	for _, want := range []string{`everything the policy reports is stored`, `no verbosity header in `, `rerun sen policy and install it`} {
		if !strings.Contains(body, want) {
			t.Errorf("unknown policy: page lacks %q", want)
		}
	}
	body = captureBody(t, func(r *health.Report) {
		r.Capture = health.Capture{Enabled: true, Level: "extended", PolicyKnown: true, PolicyLevel: "extended"}
		r.Storage = health.Storage{}
	})
	if !strings.Contains(body, `per-command counts are not built yet`) || !strings.Contains(body, `<span class="sum">unknown</span>`) {
		t.Errorf("extended, unknown disk")
	}
	body = captureBody(t, func(r *health.Report) {
		r.Capture = health.Capture{Enabled: true, Level: "essential", PolicyKnown: true, PolicyLevel: "essential"}
		r.Storage.FreeBytes, r.Storage.UsedPct = 60_000_000_000, 75
	})
	if !strings.Contains(body, `class="tile warnstate"`) || !strings.Contains(body, `60 GB free of 240 GB`) {
		t.Errorf("disk at 75%% used is not shaded")
	}
}
