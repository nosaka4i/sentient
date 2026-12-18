package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DefaultPolicyFile is where `sen policy` output is installed.
const DefaultPolicyFile = "/etc/tetragon/tetragon.tp.d/sentient.yaml"

// DefaultConfDir is where Tetragon keeps its settings, one file per setting.
const DefaultConfDir = "/etc/tetragon/tetragon.conf.d"

// clockTicks is the unit of the start time in /proc/<pid>/stat. It is 100 on
// every Linux architecture sentient supports.
const clockTicks = 100

// CheckOptions says what Check looks at. Everything is read from the file
// system and /proc, so it needs no privileges and no running sentientd.
type CheckOptions struct {
	PolicyFile string   // the installed policy
	Homes      []string // whose files the policy should cover
	Proc       string   // the /proc directory ("/proc" when empty)
	ConfDir    string   // Tetragon's settings ("/etc/tetragon/tetragon.conf.d" when empty)
}

// Line is one line of a check report.
type Line struct {
	Label string
	Text  string
	OK    bool
}

// Report is the result of Check.
type Report struct {
	Lines []Line
}

// OK is true when every line is.
func (r Report) OK() bool {
	for _, l := range r.Lines {
		if !l.OK {
			return false
		}
	}
	return true
}

// Check compares what is installed with what sentient needs: the policy is
// installed and covers every home (it names no agent, so no agent update can stop
// it matching), it was loaded by the running Tetragon, and Tetragon's own JSON
// export, which would keep a copy of every process's events, is off.
func Check(o CheckOptions) Report {
	if o.PolicyFile == "" {
		o.PolicyFile = DefaultPolicyFile
	}
	if o.Proc == "" {
		o.Proc = "/proc"
	}
	if o.ConfDir == "" {
		o.ConfDir = DefaultConfDir
	}
	var r Report
	add := func(label string, ok bool, format string, args ...any) {
		r.Lines = append(r.Lines, Line{Label: label, OK: ok, Text: fmt.Sprintf(format, args...)})
	}

	text, err := os.ReadFile(o.PolicyFile)
	var policyTime time.Time
	switch {
	case err != nil:
		add("policy", false, "not installed (%s). Install it: sen policy | sudo tee %s", o.PolicyFile, o.PolicyFile)
	default:
		if fi, err := os.Stat(o.PolicyFile); err == nil {
			policyTime = fi.ModTime()
		}
		var missing []string
		for _, h := range o.Homes {
			if !strings.Contains(string(text), `"`+strings.TrimRight(h, "/")+`/"`) {
				missing = append(missing, h)
			}
		}
		if len(missing) > 0 {
			add("policy", false, "%s does not cover %s. Regenerate it: sen policy --home <each home> | sudo tee %s", o.PolicyFile, strings.Join(missing, ", "), o.PolicyFile)
		} else {
			add("policy", true, "%s names no agent, so an agent update never needs it changed", o.PolicyFile)
		}
	}

	boot, err := bootTime(o.Proc)
	if err != nil {
		add("tetragon", false, "cannot read %s: %v", o.Proc, err)
		return r
	}
	var tetragon *proc
	for _, p := range scan(o.Proc, boot) {
		if p.comm == "tetragon" {
			p := p
			tetragon = &p
			break
		}
	}
	switch {
	case tetragon == nil:
		add("tetragon", false, "not running. Start it")
	case !policyTime.IsZero() && policyTime.After(tetragon.start):
		add("tetragon", false, "running since %s, but the policy file changed after that. Restart Tetragon (it does not reload a changed policy)", stamp(tetragon.start))
	default:
		add("tetragon", true, "running since %s, policy loaded then", stamp(tetragon.start))
	}

	// Either setting is fine (decided 2026-12-07, docs/capture-without-pinning.md): the file is
	// root-only and rotated, and it holds nothing the gRPC socket does not already offer. The line
	// says which it is, so the owner of a shared machine can see what is kept.
	if b, err := os.ReadFile(filepath.Join(o.ConfDir, "export-filename")); err == nil && strings.TrimSpace(string(b)) != "" {
		add("export", true, "Tetragon's JSON export is on (%s); it keeps recent events of every process, not just the agent's", strings.TrimSpace(string(b)))
	} else {
		add("export", true, "Tetragon's JSON export is off")
	}
	return r
}

func stamp(t time.Time) string { return t.Local().Format("2006-01-02 15:04:05") }

type proc struct {
	pid, ppid int
	comm, exe string
	start     time.Time
}

func bootTime(procDir string) (time.Time, error) {
	b, err := os.ReadFile(filepath.Join(procDir, "stat"))
	if err != nil {
		return time.Time{}, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "btime "); ok {
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			return time.Unix(n, 0), err
		}
	}
	return time.Time{}, fmt.Errorf("no btime in %s/stat", procDir)
}

// scan reads every process it is allowed to see. exe is empty for processes
// of other users.
func scan(procDir string, boot time.Time) []proc {
	es, _ := os.ReadDir(procDir)
	var out []proc
	for _, e := range es {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(procDir, e.Name(), "stat"))
		if err != nil {
			continue
		}
		s := string(b)
		open, closing := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if open < 0 || closing < open {
			continue
		}
		rest := strings.Fields(s[closing+1:])
		if len(rest) < 20 {
			continue
		}
		ppid, err1 := strconv.Atoi(rest[1])
		ticks, err2 := strconv.ParseInt(rest[19], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		exe, _ := os.Readlink(filepath.Join(procDir, e.Name(), "exe"))
		out = append(out, proc{
			pid: pid, ppid: ppid, comm: s[open+1 : closing],
			exe:   strings.TrimSuffix(exe, " (deleted)"),
			start: boot.Add(time.Duration(ticks) * time.Second / clockTicks),
		})
	}
	return out
}
