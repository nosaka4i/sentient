package web

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/api"
	"github.com/nosaka4i/sentient/pro/internal/query"
)

func sampleDetail() *query.PromptDetail {
	started := now.Add(-30 * time.Minute)
	rows := make([]query.ActivityRow, 0, len(query.StatusRows))
	for _, r := range query.StatusRows {
		rows = append(rows, query.ActivityRow{Resource: r[0], Action: r[1]})
	}
	rows[0].Count, rows[0].Repos = 1, 1
	rows[1].Count, rows[1].Outside = 4, 1 // file read
	rows[2].Count = 1                     // file create
	rows[3].Count = 1                     // file update
	rows[5].Count, rows[5].Failed = 3, 1
	rows[7].Count = 1 // network connect
	return &query.PromptDetail{
		HistoryBegins: now.Add(-48 * time.Hour),
		RepoRoot:      "/w/nosaka",
		Prompt: query.PromptRow{
			ID: 7, Text: "make the build <use> staging\nand then tell me", Started: started, Duration: 12 * time.Hour, Active: 8 * time.Minute,
			Agent: "claude", Repo: "nosaka", SessionID: "404dabcd", Actions: 5,
		},
		Activity: rows,
		Files: []query.FileChange{
			{Path: "/w/nosaka/ios/Config.plist", Action: "update", Added: 2, Removed: 1, Steps: []int64{2}, By: "Edit", First: started.Add(time.Minute),
				Diff: []query.DiffLine{{Kind: "h", Text: "Edit"}, {Kind: "d", Text: "<old>"}, {Kind: "a", Text: "new"}}},
			{Path: "/home/u/.zshrc", Action: "create", Added: 1, Outside: true, Steps: []int64{6, 9}, By: "Write", First: started.Add(5 * time.Minute),
				Diff: []query.DiffLine{{Kind: "c", Text: "same"}}},
		},
		Steps: []query.Step{
			{N: 1, Resource: "prompt", Action: "request", Path: "make the build", Evidence: "log"},
			{N: 2, Offset: time.Minute, Resource: "file", Action: "update", Path: "/w/nosaka/ios/Config.plist", Evidence: "log"},
			{N: 3, Offset: 2 * time.Minute, Resource: "command", Action: "execute", Path: "cd ios", Evidence: "log", CallID: "b1", CallCommand: "cd ios && ls", Builtin: true},
			{N: 4, Resource: "command", Action: "execute", Path: "ls", Failed: true, Evidence: "log", CallID: "b1"},
			{N: 5, Offset: 3 * time.Minute, Resource: "command", Action: "execute", Path: "pwd", Evidence: "log", Unverified: true},
			{N: 6, Offset: 4 * time.Minute, Resource: "command", Action: "execute", Path: "id", Evidence: "kernel", Unreported: true},
			{N: 7, Offset: 6 * time.Minute, Resource: "file", Action: "update", Path: "/home/u/.zshrc", Evidence: "both", Alert: true},
			{N: 8, Offset: 7 * time.Minute, Resource: "network", Action: "connect", Path: "github.com:443", Evidence: "kernel"},
		},
		Counts:  query.EvidenceCounts{Watched: true, AgentLog: 6, KernelLog: 3, Confirmed: 2, Unverified: 1, NotChecked: 2, Pending: 1, Unreported: 1, Background: 47, AgentID: "root/a"},
		Reply:   "Done: changed `Config.plist` <fast>.\n\nSecond paragraph.",
		ReplyAt: started.Add(12 * time.Minute),
	}
}

func TestPromptPage(t *testing.T) {
	src := &fakeSource{detail: sampleDetail()}
	s := newTestServer(t, src)
	s.home = "/home/u"
	resp, body := get(t, s, "/prompt/7", "localhost:7357")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d\n%s", resp.StatusCode, body)
	}
	if src.asked != 7 {
		t.Errorf("asked for prompt %d, want 7", src.asked)
	}
	for _, want := range []string{
		`<title>sentient · prompt</title>`,
		`<a class="back" href="/">&larr; Dashboard</a>`,
		`make the build &lt;use&gt; staging`, // the first line, escaped
		`<summary>Show full prompt</summary><pre>make the build &lt;use&gt; staging`,
		`<span class="repo">nosaka</span>`,
		`<a class="sess" href="/session/404dabcd"`,
		`<span title="Time the agent says it spent working">8m</span>`, // not the 12 hours from start to last record
		`<span class="state-done">`,
		// background commands are not a tile: one quiet line links to the agent's timeline for the prompt
		`<a href="/agent/root%2Fa?from=`,
		`47 background commands</a> ran while the agent worked on this prompt`,
		`<a class="tile zero" href="#trace">`, // zero tiles show, dimmed, and link to the trace
		// the four file kinds stay four tiles; those with a count open the files section
		`<span class="lbl"><b>file</b> / read</span>
        <span class="num">4</span>`,
		`<span class="lbl"><b>file</b> / create</span>
        <span class="num">1</span>`,
		`<span class="lbl"><b>file</b> / update</span>
        <span class="num">1</span>`,
		`<a class="tile" href="#files">`,
		`1 outside repo`, // the read tile calls out what needs a look
		// the network tile is a number; the hosts are in their own section
		`<a class="tile" href="#network">`,
		`<section class="card collapsed" id="network"`,
		`id="network-toggle"`,
		`<div class="trace-body" id="network-body" hidden>`,
		`<span class="host">github.com:443</span>`,
		`<a class="sublink warn" href="#trace">1 failed</a>`,
		// files: every one starts closed; repo-relative path, diff escaped; the second is outside
		`<details>`,
		`<span class="fpath">ios/Config.plist</span>`,
		`<span class="d">-&lt;old&gt;</span><span class="a">&#43;new</span>`, // html/template writes + as &#43;
		`<span class="fpath">~/.zshrc <span class="tag outside">outside repo</span></span>`,
		`step 2 · `,
		`steps 6, 9 · `,
		`by Edit tool`,
		`<span class="h">@@ Edit @@</span>`,
		`<span class=""> same</span>`,
		// trace: collapsed, a call header with its commands nested, failure tagged
		`id="trace-toggle"`,
		`Trace <span class="count">(8)</span>`, // the header is the toggle: no "show" button
		`<li class="step flagged">`,
		// the files are in a drawer, closed
		`id="files-toggle"`,
		`Files <span class="count">(2)</span>`,
		`<div class="trace-body" id="files-body" hidden>`,
		`<span class="p">cd ios &amp;&amp; ls <span class="note">· 1 tool call, 2 commands</span></span>`,
		`<span class="tag fail">failed</span>`,
		`<span class="t">&#43;1:00</span>`,
		// reply
		`<code>Config.plist</code> &lt;fast&gt;.`,
		`<p>Second paragraph.</p>`,
		`<section class="card collapsed" id="reply"`, // folded like the other sections
		`id="reply-toggle"`,
		`<div class="trace-body" id="reply-body" hidden>`,
		`<span class="hint">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if t.Failed() {
		t.Log(body)
	}
	if strings.Contains(body, `<meta http-equiv="refresh"`) {
		t.Error("a finished prompt must not auto-reload")
	}
	if strings.Contains(body, "<use>") || strings.Contains(body, "<fast>") {
		t.Error("agent text was not escaped")
	}
	// one account of what happened: no counts or notes about which log saw what,
	// and no prompt tile (a prompt page is about one prompt)
	for _, bad := range []string{
		`<b>agent log</b>`, `<b>kernel log</b>`, `<b>prompt</b>`, `unreported`, `unverified`, `not seen by the kernel`,
		`agent did not log`, `shell builtin`, `unclaimed`, `not compared`,
	} {
		if strings.Contains(body, bad) {
			t.Errorf("page should not mention %q", bad)
		}
	}
}

// A prompt that only read files still has a Files section: one row per file, no
// diff, with how often it was read; the file tile opens it.
func TestFilesSectionListsFilesOnlyRead(t *testing.T) {
	d := sampleDetail()
	d.Files = nil
	d.Steps = []query.Step{
		{N: 1, Resource: "file", Action: "read", Path: "/w/nosaka/a.go", Evidence: "log"},
		{N: 2, Resource: "file", Action: "read", Path: "/w/nosaka/a.go", Evidence: "log"},
		{N: 3, Resource: "file", Action: "read", Path: "/w/nosaka/b.go", Evidence: "log"},
		{N: 4, Resource: "file", Action: "read", Path: "/etc/hosts", Evidence: "log"},
		{N: 5, Resource: "command", Action: "execute", Path: "ls", Evidence: "log"},
	}
	for i := range d.Activity {
		d.Activity[i].Count = 0
	}
	d.Activity[1].Count, d.Activity[1].Outside = 4, 1
	s := newTestServer(t, &fakeSource{detail: d})
	s.home = "/home/u"
	_, body := get(t, s, "/prompt/7", "localhost")
	for _, want := range []string{
		`Files <span class="count">(3)</span>`,
		`id="files-toggle"`,
		`<li class="readrow">`,
		`<span class="fpath">a.go</span>
      </li>`, // read twice is still one row, with nothing but its path
		`<span class="fpath">b.go</span>
      </li>`,
		`<span class="fpath">/etc/hosts <span class="tag outside">outside repo</span></span>`,
		`<a class="tile" href="#files">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if strings.Contains(body, `class="diff"`) || strings.Contains(body, "<details open>") {
		t.Error("a read file shows a diff")
	}
}

// The Files section is one list with no headings or labels: changed files
// first (their +/- say what was done), then the files only read, as paths.
func TestFilesAreOneListWithNoLabels(t *testing.T) {
	d := sampleDetail() // Config.plist updated, .zshrc created
	d.Steps = []query.Step{
		{N: 1, Resource: "file", Action: "read", Path: "/w/nosaka/a.go", Evidence: "log"},
		{N: 2, Resource: "file", Action: "read", Path: "/w/nosaka/ios/Config.plist", Evidence: "log"}, // read, then edited
		{N: 3, Resource: "file", Action: "update", Path: "/w/nosaka/ios/Config.plist", Evidence: "log"},
		{N: 4, Resource: "file", Action: "create", Path: "/home/u/.zshrc", Evidence: "log"},
	}
	s := newTestServer(t, &fakeSource{detail: d})
	_, body := get(t, s, "/prompt/7", "localhost")
	for _, bad := range []string{`class="subhead"`, `class="kind"`, `<h3`} {
		if strings.Contains(body, bad) {
			t.Errorf("a heading or label in the files list: %q", bad)
		}
	}
	// two changed files, then the one only read; the edited file is not listed twice
	if n := strings.Count(body, `<span class="fpath">`); n != 3 {
		t.Errorf("%d file rows, want 3", n)
	}
	first, last := strings.Index(body, `ios/Config.plist</span>`), strings.Index(body, `<li class="readrow">`)
	if first < 0 || last < first {
		t.Error("changed files must come before the ones only read")
	}
	if !strings.Contains(body, `Files <span class="count">(3)</span>`) {
		t.Error("the heading counts the rows")
	}
}

// With no kernel recording the page is the same: the account is the agent's log.
func TestPromptPageWithoutKernelIsTheSamePage(t *testing.T) {
	d := sampleDetail()
	d.Counts = query.EvidenceCounts{Watched: false, AgentLog: 6, NotChecked: 2, Pending: 1}
	s := newTestServer(t, &fakeSource{detail: d})
	_, body := get(t, s, "/prompt/7", "localhost:7357")
	if strings.Contains(body, `<b>agent log</b>`) || strings.Contains(body, `>1 pending</span>`) {
		t.Error("an agent log tile on the page")
	}
	if !strings.Contains(body, `<b>file</b> / read`) {
		t.Error("the file tile is missing")
	}
}

// An agent that does not say how long it worked gets the moment the prompt was
// invoked, not the span from start to last record (which counts every wait).
func TestPromptPageWithoutActiveTimeSaysWhenItWasInvoked(t *testing.T) {
	d := sampleDetail()
	d.Prompt.Active = 0
	s := newTestServer(t, &fakeSource{detail: d})
	_, body := get(t, s, "/prompt/7", "localhost:7357")
	want := "Started " + d.Prompt.Started.In(s.now().Location()).Format("Jan 2, 2006 15:04:05")
	if !strings.Contains(body, want) {
		t.Errorf("page missing %q", want)
	}
	if strings.Contains(body, "spent working") {
		t.Error("a working time with none reported")
	}
}

func TestPromptPageRunningAndSparse(t *testing.T) {
	d := sampleDetail()
	d.Prompt.Running = true
	d.Prompt.Text = "short prompt"
	d.Prompt.Repo = ""
	d.Files = nil
	d.Reply = ""
	d.Steps = d.Steps[:1]
	s := newTestServer(t, &fakeSource{detail: d})
	_, body := get(t, s, "/prompt/7", "localhost")
	for _, want := range []string{
		`<span class="state-running">`,
		`Trace <span class="count">(1)</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
	for _, bad := range []string{`Files changed`, `Agent's reply`, `Show full prompt`, `class="repo"`, `<meta http-equiv="refresh"`} {
		if strings.Contains(body, bad) {
			t.Errorf("page should not contain %q", bad)
		}
	}
}

// "Show full prompt" is there only for a multi-line prompt.
func TestShowFullPromptOnlyForMultiLinePrompts(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       bool
	}{
		{"one line", "fix the build", false},
		{"one line, odd spacing", "  fix   the\tbuild  \n", false},
		{"two lines", "fix the build\nthen test it", true},
		{"a paste", "look at this\n<pasted_content>\na\nb\n</pasted_content>", true},
	} {
		d := sampleDetail()
		d.Prompt.Text = tc.text
		s := newTestServer(t, &fakeSource{detail: d})
		_, body := get(t, s, "/prompt/7", "localhost")
		if got := strings.Contains(body, "Show full prompt"); got != tc.want {
			t.Errorf("%s: button shown = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPromptNotFound(t *testing.T) {
	for _, tc := range []struct {
		path string
		err  error
		want int
	}{
		{"/prompt/9", api.ErrNotFound, http.StatusNotFound},
		{"/prompt/abc", nil, http.StatusNotFound},
		{"/prompt/0", nil, http.StatusNotFound},
		{"/prompt/9", api.ErrUnreachable, http.StatusServiceUnavailable},
		{"/prompt/9", errors.New("boom"), http.StatusServiceUnavailable},
	} {
		s := newTestServer(t, &fakeSource{err: tc.err})
		if resp, _ := get(t, s, tc.path, "localhost"); resp.StatusCode != tc.want {
			t.Errorf("%s with %v: status %d, want %d", tc.path, tc.err, resp.StatusCode, tc.want)
		}
	}
}

func TestDisplayPath(t *testing.T) {
	for _, tc := range []struct{ path, repo, home, want string }{
		{"/w/r/ios/a.txt", "/w/r", "/home/u", "ios/a.txt"},
		{"/home/u/.zshrc", "/w/r", "/home/u", "~/.zshrc"},
		{"/etc/hosts", "/w/r", "/home/u", "/etc/hosts"},
		{"/w/other/x", "/w/r", "", "/w/other/x"},
		{"/home/u/p", "", "/home/u", "~/p"},
	} {
		if got := DisplayPath(tc.path, tc.repo, tc.home); got != tc.want {
			t.Errorf("DisplayPath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestBuildTraceCapsLongPrompts(t *testing.T) {
	steps := make([]query.Step, maxTraceSteps+25)
	for i := range steps {
		steps[i] = query.Step{N: int64(i + 1), Resource: "file", Action: "read", Path: "/a", Evidence: "log"}
	}
	rows, n, more := buildTrace(steps)
	if len(rows) != maxTraceSteps || n != maxTraceSteps || more != 25 {
		t.Errorf("rows %d steps %d more %d", len(rows), n, more)
	}
}

// pausedDetail is the sample prompt with two actions logged while recording was
// paused (steps 3 and 4: a Bash call of two commands) and one more after it.
func pausedDetail() *query.PromptDetail {
	d := sampleDetail()
	started := d.Prompt.Started
	d.Steps = []query.Step{
		{N: 1, Resource: "prompt", Action: "request", Path: "make the build", Evidence: "log"},
		{N: 2, Offset: time.Minute, Resource: "file", Action: "read", Path: "/w/nosaka/a.go", Evidence: "both"},
		{N: 3, Offset: 65 * time.Second, Resource: "command", Action: "execute", Path: "plutil -p x", Evidence: "log", NotCompared: true, CallID: "c1", CallCommand: "plutil -p x && cat x"},
		{N: 4, Offset: 66 * time.Second, Resource: "command", Action: "execute", Path: "cat x", Evidence: "log", NotCompared: true, CallID: "c1"},
		{N: 5, Offset: 80 * time.Second, Resource: "file", Action: "update", Path: "/w/nosaka/x", Evidence: "log", NotCompared: true},
		{N: 6, Offset: 3 * time.Minute, Resource: "command", Action: "execute", Path: "make", Evidence: "both"},
		{N: 7, Offset: 4 * time.Minute, Resource: "command", Action: "execute", Path: "pwd", Evidence: "log", Unverified: true},
	}
	d.Counts = query.EvidenceCounts{Watched: true, AgentLog: 6, KernelLog: 2, Confirmed: 2, Unverified: 1, NotCompared: 3}
	d.Gaps = []query.GapInfo{{From: started.Add(62 * time.Second), To: started.Add(82 * time.Second), Reason: "disk 81% used: recording paused"}}
	return d
}

func TestPausedActionsAreOneBand(t *testing.T) {
	s := newTestServer(t, &fakeSource{detail: pausedDetail()})
	_, body := get(t, s, "/prompt/7", "localhost:7357")
	for _, want := range []string{
		`<li class="pausegroup">`, `<details open>`, // 3 actions: short, so open
		`<b>Recording was paused</b>`, ` &middot; `,
		`3 actions in this gap`,
		`2 commands · 1 edit · steps 3–5`,
		`(20s)`, // the gap's own length
	} {
		if !strings.Contains(strings.ReplaceAll(body, "·", "&middot;"), strings.ReplaceAll(want, "·", "&middot;")) && !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	// one band: no tag on the rows inside it, and the Bash call stays a call header inside
	if n := strings.Count(body, `class="pausegroup"`); n != 1 {
		t.Errorf("%d bands, want 1", n)
	}
	if !strings.Contains(body, "plutil -p x &amp;&amp; cat x") || !strings.Contains(body, "1 tool call, 2 commands") {
		t.Error("the Bash call inside the band lost its header")
	}
	// the command only the agent logged, outside the gap, is a plain row
	if strings.Contains(body, "not seen by the kernel") || strings.Contains(body, "not compared") {
		t.Error("a row or band talks about which log saw it")
	}
}

func TestPauseBandCollapsesWhenLongAndNamesItsKinds(t *testing.T) {
	steps := []query.Step{{N: 1, Resource: "prompt", Action: "request", Evidence: "log"}}
	for i := 0; i < 11; i++ {
		steps = append(steps, query.Step{N: int64(2 + i), Offset: time.Duration(i) * time.Second, Resource: "command", Action: "execute", Path: "c", Evidence: "log", NotCompared: true})
	}
	steps = append(steps,
		query.Step{N: 13, Resource: "file", Action: "read", Path: "/a", Evidence: "log", NotCompared: true},
		query.Step{N: 14, Resource: "web", Action: "fetch", Path: "u", Evidence: "log", NotCompared: true})
	rows, n, _ := buildTrace(steps)
	if len(rows) != 2 || !rows[1].Pause || n != 14 {
		t.Fatalf("rows = %d, steps %d", len(rows), n)
	}
	b := rows[1]
	if b.PauseOpen || len(b.Children) != 13 || b.PauseKind != "11 commands · 1 file read · 1 other · steps 2–14" {
		t.Errorf("band = open %v, children %d, kinds %q", b.PauseOpen, len(b.Children), b.PauseKind)
	}
	if b.PauseNote != "13 actions in this gap" {
		t.Errorf("note = %q", b.PauseNote)
	}
	// a band of one action
	one, _, _ := buildTrace([]query.Step{{N: 1, Resource: "prompt", Evidence: "log"}, {N: 2, Resource: "command", Path: "c", Evidence: "log", NotCompared: true}})
	if !one[1].PauseOpen || one[1].PauseNote != "1 action in this gap" || !strings.HasSuffix(one[1].PauseKind, "step 2") {
		t.Errorf("single band = %+v", one[1])
	}
	// two separate pauses are two bands
	two, _, _ := buildTrace([]query.Step{
		{N: 1, Resource: "command", Path: "a", Evidence: "log", NotCompared: true},
		{N: 2, Resource: "command", Path: "b", Evidence: "log"},
		{N: 3, Resource: "command", Path: "c", Evidence: "log", NotCompared: true}})
	if len(two) != 3 || !two[0].Pause || two[1].Pause || !two[2].Pause {
		t.Errorf("rows = %+v", two)
	}
}

func TestLabelPausesNamesTheWindow(t *testing.T) {
	started := now.Add(-30 * time.Minute)
	gaps := []query.GapInfo{{From: started.Add(62 * time.Second), To: started.Add(82 * time.Second)}}
	rows, _, _ := buildTrace([]query.Step{{N: 1, Offset: 65 * time.Second, Resource: "command", Path: "c", Evidence: "log", NotCompared: true}})
	labelPauses(rows, gaps, started, now)
	if !strings.Contains(rows[0].PauseWhen, "(20s)") || !strings.Contains(rows[0].PauseWhen, " – ") {
		t.Errorf("when = %q", rows[0].PauseWhen)
	}
	// still going
	rows, _, _ = buildTrace([]query.Step{{N: 1, Offset: 65 * time.Second, Resource: "command", Path: "c", Evidence: "log", NotCompared: true}})
	labelPauses(rows, []query.GapInfo{{From: started.Add(62 * time.Second), To: started.Add(90 * time.Second), Open: true}}, started, now)
	if !strings.HasSuffix(rows[0].PauseWhen, "still paused") {
		t.Errorf("open gap: %q", rows[0].PauseWhen)
	}
	// no gap holds it: the band still says what it is, without a window
	rows, _, _ = buildTrace([]query.Step{{N: 1, Offset: 10 * time.Minute, Resource: "command", Path: "c", Evidence: "log", NotCompared: true}})
	labelPauses(rows, gaps, started, now)
	if rows[0].PauseWhen != "" {
		t.Errorf("when = %q, want none", rows[0].PauseWhen)
	}
	// rows that are not bands are left alone
	plain, _, _ := buildTrace([]query.Step{{N: 1, Resource: "command", Path: "c", Evidence: "log"}})
	labelPauses(plain, gaps, started, now)
	if plain[0].PauseWhen != "" {
		t.Error("a plain row got a window")
	}
}

func TestOffsetLabelAndReply(t *testing.T) {
	if got := offsetLabel(75 * time.Second); got != "+1:15" {
		t.Errorf("offsetLabel = %q", got)
	}
	got := replyParagraphs("one `a<b>`\n\n\n\ntwo")
	if len(got) != 2 || string(got[0]) != "one <code>a&lt;b&gt;</code>" || string(got[1]) != "two" {
		t.Errorf("replyParagraphs = %q", got)
	}
}
