// Package merge ties the commands an agent's log says it ran to the execs a
// kernel collector saw (docs/tetragon-integration.md "Merging the log's
// commands with kernel execs").
//
// Claude Code runs each Bash call as a wrapper shell whose argument holds the
// whole command, so a call is matched to its shell by that text, not by time:
// the command runs only after any approval, which can take days. A call's
// parts then pair with the shell's direct children. What the kernel saw and the
// log did not becomes a kernel-only action.
package merge

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/background"
	"github.com/nosaka4i/sentient/pro/internal/dbtime"
	"github.com/nosaka4i/sentient/pro/internal/store"
)

// matcherVersion changes whenever the matching of calls to execs does. A call
// is settled under a version; a newer one looks at it again.
const matcherVersion = 6

// slack allows for the log and the kernel disagreeing about the clock a little.
const slack = 5 * time.Second

// Merger merges in a store.
type Merger struct {
	St  *store.Store
	Log *slog.Logger
	// Paused, if set, says recording is paused: no pass is made until it is false.
	Paused func() bool
}

// Run merges every interval until ctx is cancelled.
func (m *Merger) Run(ctx context.Context, interval time.Duration) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	first := true
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if m.Paused != nil && m.Paused() {
				continue
			}
			// The first pass after a start can be long (after an upgrade it looks at
			// everything again), so it says what it is doing; later ones are silent.
			began := time.Now()
			if first && m.Log != nil {
				m.Log.Info("matching the agent's logged commands with what the kernel saw")
			}
			n, err := m.Once(ctx)
			switch {
			case err != nil && ctx.Err() == nil && m.Log != nil:
				m.Log.Error("merge log and kernel", "err", err)
			case err == nil && first && m.Log != nil:
				m.Log.Info("matched the agent's commands with kernel activity", "new_links", n, "took", time.Since(began).Round(time.Millisecond))
			}
			first = false
		}
	}
}

// Once makes one pass and returns how many links and kernel actions it made.
func (m *Merger) Once(ctx context.Context) (int, error) {
	tx, err := m.St.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	n, err := classifyBackground(ctx, tx)
	if err != nil {
		return 0, err
	}
	first, last, err := tx.KernelRange(ctx)
	if err != nil {
		return 0, err
	}
	if last != "" {
		k, err := mergeCalls(ctx, tx, first, last)
		if err != nil {
			return 0, err
		}
		n += k
		k, err = mergeFiles(ctx, tx, first, last)
		if err != nil {
			return 0, err
		}
		n += k
		k, err = kernelOnly(ctx, tx)
		if err != nil {
			return 0, err
		}
		n += k
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// classifyBackground checks the agent roots' new children against the
// background rules and drops the kernel-only actions the rules now explain.
func classifyBackground(ctx context.Context, tx *store.Tx) (int, error) {
	if err := tx.MarkStubs(ctx, background.RulesVersion); err != nil {
		return 0, err
	}
	procs, err := tx.UncheckedBackground(ctx, background.RulesVersion)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range procs {
		key, ok := background.Key(background.CommandLine(p.Binary, p.Argv))
		if !ok {
			key = ""
		}
		if err := tx.SetBackground(ctx, p.ExecID, key, background.RulesVersion); err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	dropped, err := tx.DropBackgroundActions(ctx)
	if err != nil {
		return n, err
	}
	return n + int(dropped), nil
}

// mergeCalls matches open Bash calls to wrapper shells and pairs their parts
// with the shells' children, and settles the calls nothing can change any more.
func mergeCalls(ctx context.Context, tx *store.Tx, kernelFirst, kernelLast string) (int, error) {
	calls, err := tx.OpenCalls(ctx, matcherVersion)
	if err != nil {
		return 0, err
	}
	if len(calls) == 0 {
		return 0, nil
	}
	shells, err := tx.FreeShells(ctx)
	if err != nil {
		return 0, err
	}
	payload := map[string]string{} // shell exec_id -> normalized command it runs
	for _, s := range shells {
		payload[s.ExecID] = norm(shellCommand(s.Argv))
	}
	taken := map[string]bool{}
	n := 0
	for _, c := range calls {
		if end := callEnd(c); end != "" && end < kernelFirst {
			// over before the kernel was being watched: nothing to find
			if err := tx.SettleCall(ctx, c.ToolUseID, matcherVersion); err != nil {
				return n, err
			}
			continue
		}
		if c.Shell == "" {
			want := norm(c.Command)
			for _, s := range shells {
				if taken[s.ExecID] || s.SessionID != c.SessionID || payload[s.ExecID] != want || !startedIn(s.StartedAt, c) {
					continue
				}
				if err := tx.LinkCall(ctx, c.ToolUseID, s.ExecID); err != nil {
					return n, err
				}
				taken[s.ExecID] = true
				c.Shell = s.ExecID
				n++
				break
			}
		}
		if c.Shell != "" {
			k, err := pairParts(ctx, tx, c)
			if err != nil {
				return n, err
			}
			n += k
		}
		if end := callEnd(c); end != "" {
			// nothing the call started can still arrive once the kernel has
			// been seen past its end
			if t, err := dbtime.Parse(end); err == nil && dbtime.Format(t.Add(slack)) < kernelLast {
				if err := tx.SettleCall(ctx, c.ToolUseID, matcherVersion); err != nil {
					return n, err
				}
			}
		}
	}
	return n, nil
}

// mergeFiles confirms logged file tool calls (Read, Edit, Write) against what the
// kernel saw the agent process do (store.FileEvent), and settles the ones nothing
// can change any more. A call's window is from when it was issued to when its
// result was logged (or its prompt ended); one kernel event confirms one action.
func mergeFiles(ctx context.Context, tx *store.Tx, kernelFirst, kernelLast string) (int, error) {
	files, err := tx.OpenFileActions(ctx, matcherVersion)
	if err != nil || len(files) == 0 {
		return 0, err
	}
	pids := map[int64][]int64{} // session -> agent pids
	n := 0
	settle := map[string]bool{}
	for _, f := range files {
		end := f.ResultTS
		if end == "" || (f.PromptEnd != "" && f.PromptEnd < end) {
			end = f.PromptEnd
		}
		if end != "" && end < kernelFirst {
			settle[f.ToolUseID] = true // over before the kernel was being watched
			continue
		}
		ps, ok := pids[f.SessionID]
		if !ok {
			if ps, err = tx.AgentPIDs(ctx, f.SessionID); err != nil {
				return n, err
			}
			pids[f.SessionID] = ps
		}
		from, to := "", kernelLast
		if t, err := dbtime.Parse(f.TS); err == nil {
			from = dbtime.Format(t.Add(-slack))
		}
		if end != "" {
			if t, err := dbtime.Parse(end); err == nil {
				to = dbtime.Format(t.Add(slack))
			}
		}
		if from != "" {
			id, err := tx.FileEvent(ctx, ps, f.Action, f.Path, from, to)
			if err != nil {
				return n, err
			}
			if id != 0 {
				if err := tx.LinkFile(ctx, f.ActionID, id); err != nil {
					return n, err
				}
				n++
			}
		}
		if end != "" && to < kernelLast {
			settle[f.ToolUseID] = true // the kernel has been seen past the call's end
		}
	}
	for id := range settle {
		if err := tx.SettleCall(ctx, id, matcherVersion); err != nil {
			return n, err
		}
	}
	return n, nil
}

// callEnd is when a call stopped being able to start processes: its result was
// logged, or its prompt ended (it was interrupted), whichever came first.
func callEnd(c store.CallRef) string {
	switch {
	case c.ResultTS == "":
		return c.PromptEnd
	case c.PromptEnd == "" || c.ResultTS < c.PromptEnd:
		return c.ResultTS
	}
	return c.PromptEnd
}

// startedIn says whether a shell that started at ts can be the one that ran c.
func startedIn(ts string, c store.CallRef) bool {
	start, err := dbtime.Parse(ts)
	if err != nil {
		return false
	}
	issued, err := dbtime.Parse(c.TS)
	if err != nil || start.Before(issued.Add(-slack)) {
		return false
	}
	if end := callEnd(c); end != "" {
		e, err := dbtime.Parse(end)
		if err != nil || start.After(e.Add(slack)) {
			return false
		}
	}
	return true
}

// pairParts pairs the parts of a call that have no exec yet with the direct
// children of its shell, in order, and returns how many it paired.
func pairParts(ctx context.Context, tx *store.Tx, c store.CallRef) (int, error) {
	kids, err := tx.Children(ctx, c.Shell)
	if err != nil {
		return 0, err
	}
	// the shell's grep and find run as the agent's binary with no parent recorded
	tools, err := tx.ToolRuns(ctx, c.Shell)
	if err != nil {
		return 0, err
	}
	direct := len(kids) // kids[direct:] are tool runs, matched by the end of their arguments
	kids = append(kids, tools...)
	used := make([]bool, len(kids))
	n := 0
	var paired []partMatcher // the parts that have a process, to claim repeats of themselves
	for _, p := range c.Parts {
		text := partCommand(p.Text)
		pm := partMatcher{actionID: p.ActionID, want: norm(text), matches: exactMatch}
		if re := expansion(text); re != nil {
			pm.matches = re // the shell expanded something the log shows unexpanded
		}
		if p.ExecID != "" {
			paired = append(paired, pm)
			continue
		}
		for i, k := range kids {
			if used[i] || !ranAs(pm, k, i >= direct) {
				continue
			}
			if err := tx.LinkPart(ctx, p.ActionID, k.ExecID); err != nil {
				return n, err
			}
			used[i] = true
			paired = append(paired, pm)
			n++
			break
		}
	}
	// A line the agent wrote once can run many times (in a loop, or a shell
	// function called more than once). Each run left over is one more run of
	// the line it repeats, not a command nobody logged.
	for i, k := range kids {
		if used[i] {
			continue
		}
		for _, pm := range paired {
			if ranAs(pm, k, i >= direct) {
				if err := tx.AddPartRun(ctx, pm.actionID, k.ExecID); err != nil {
					return n, err
				}
				n++
				break
			}
		}
	}
	return n, nil
}

// ranAs says whether process p is a run of the logged command pm describes.
//
// The shell's grep and find are the agent's own binary under another name, with
// flags in front that Claude Code chooses and changes between versions
// (2.1.330 added --encoding=UTF-8). So a tool run is not compared flag by flag:
// what the agent typed is always the END of its arguments, and the program name
// is the one the log gives. Any end of the argument list that matches counts.
func ranAs(pm partMatcher, p store.ProcRef, tool bool) bool {
	if !tool {
		return pm.matches(pm.want, norm(ranCommand(p)))
	}
	prog := ""
	if f := strings.Fields(pm.want); len(f) > 0 {
		prog = f[0]
	}
	a := argv(p.Argv)
	for j := 0; j <= len(a); j++ {
		if pm.matches(pm.want, norm(strings.TrimSpace(prog+" "+strings.Join(a[j:], " ")))) {
			return true
		}
	}
	return false
}

// shellVarRE finds a $VAR or ${VAR} in an already regexp-quoted pattern.
var shellVarRE = regexp.MustCompile(`\\\$(\\\{[^\\]*\\\}|[A-Za-z_][A-Za-z_0-9]*)`)

// partMatcher says whether a process is a run of one logged command.
type partMatcher struct {
	actionID int64
	want     string
	matches  func(want, got string) bool
}

// exactMatch says two normalized command lines are the same.
func exactMatch(want, got string) bool { return want == got }

// expansion returns a matcher for a command whose text the shell rewrites
// before running it: a glob (`internal/api/*.go` becomes the list of files),
// a variable, `~`, a command substitution or a brace list. The log shows what
// the agent typed, the kernel what ran, so a glob is matched as a pattern and
// the other expansions by the program alone. nil when the text has none.
func expansion(text string) func(want, got string) bool {
	switch {
	case strings.ContainsAny(text, "*?"):
		// the same line may also hold a `~` or a $VAR, which the shell
		// expands too (ls -d ~/src/*/rly runs as ls -d /home/u/src/x/rly)
		pat := regexp.QuoteMeta(norm(text))
		pat = strings.NewReplacer(`\*`, `.*`, `\?`, `.`, `~`, `.*`).Replace(pat)
		pat = shellVarRE.ReplaceAllString(pat, `.*`)
		re, err := regexp.Compile("^" + pat + "$")
		if err != nil {
			return nil
		}
		return func(_, got string) bool { return re.MatchString(got) }
	case strings.ContainsAny(text, "$~`{"):
		prog := ""
		if f := strings.Fields(text); len(f) > 0 {
			prog = norm(f[0])
		}
		if prog == "" || strings.ContainsAny(prog, "$~`{") {
			return nil
		}
		return func(_, got string) bool { return strings.HasPrefix(got, prog) }
	}
	return nil
}

// kernelOnly turns processes the log does not explain into actions.
func kernelOnly(ctx context.Context, tx *store.Tx) (int, error) {
	procs, err := tx.Unexplained(ctx)
	if err != nil {
		return 0, err
	}
	for _, p := range procs {
		text := procCommand(p)
		if cmd := shellCommand(p.Argv); cmd != "" {
			text = cmd // a wrapper no call matched: show the command it ran
		}
		err := tx.AddKernelAction(ctx, store.Action{
			SessionID: p.SessionID, PromptID: p.PromptID, ExecID: p.ExecID, TS: p.StartedAt,
			Resource: "command", Action: "execute", Path: text,
		})
		if err != nil {
			return 0, err
		}
	}
	return len(procs), nil
}

// norm makes two spellings of one command comparable: quoting differs between
// the log, the wrapper and the collector's argument splitting.
func norm(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\'', '"', '\\', ' ', '\t', '\n':
			return -1
		}
		return r
	}, s)
}

// argv decodes a process's JSON argument list; nothing on a bad value.
func argv(j string) []string {
	var a []string
	_ = json.Unmarshal([]byte(j), &a)
	return a
}

// procCommand is a process as one would type it: the program name and its arguments.
func procCommand(p store.ProcRef) string {
	return strings.TrimSpace(filepath.Base(p.Binary) + " " + strings.Join(argv(p.Argv), " "))
}

// ranCommand is the command a process ran as the agent's log would show it:
// the shell's grep and find are the agent's own binary under another name, so
// they are shown as the command that was typed.
func ranCommand(p store.ProcRef) string {
	return background.EffectiveCommand(p.Binary, p.Argv)
}

// shellCommand extracts the command a Claude Code wrapper shell evals from the
// shell's arguments ("" when it is not such a wrapper).
func shellCommand(argvJSON string) string {
	a := argv(argvJSON)
	if len(a) < 2 || a[0] != "-c" {
		return ""
	}
	s := strings.Join(a[1:], " ")
	const open = "eval "
	i := strings.Index(s, open)
	if i < 0 {
		return ""
	}
	s = s[i+len(open):]
	if j := strings.LastIndex(s, " < /dev/null"); j >= 0 {
		s = s[:j]
	} else if j := strings.LastIndex(s, " && pwd -P >| "); j >= 0 {
		// a command with a heredoc keeps its own stdin, so the wrapper adds no < /dev/null
		s = s[:j]
	}
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		s = s[1 : len(s)-1] // eval's own quoting
	}
	return s
}

// partCommand drops leading VAR=value assignments and a directory in the
// program's path, leaving what procCommand shows for the process it starts.
func partCommand(part string) string {
	f := strings.Fields(part)
	for len(f) > 0 && isAssignment(f[0]) {
		f = f[1:]
	}
	if len(f) == 0 {
		return ""
	}
	f[0] = filepath.Base(f[0])
	return strings.Join(f, " ")
}

func isAssignment(w string) bool {
	i := strings.IndexByte(w, '=')
	if i <= 0 {
		return false
	}
	for j, r := range w[:i] {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || j > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
