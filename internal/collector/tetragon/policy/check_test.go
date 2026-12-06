package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const boot = 1_000_000 // btime of the fake machine, unix seconds

// fakeProc writes a /proc entry. start is seconds after boot.
func fakeProc(t *testing.T, proc string, pid, ppid int, comm, exe string, start int) {
	t.Helper()
	dir := filepath.Join(proc, fmt.Sprint(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// pid (comm) S ppid ... starttime is field 22: 19 fields after ppid
	fields := make([]string, 17)
	for i := range fields {
		fields[i] = "0"
	}
	stat := fmt.Sprintf("%d (%s) S %d %s %d 0\n", pid, comm, ppid, strings.Join(fields, " "), start*clockTicks)
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o644); err != nil {
		t.Fatal(err)
	}
	if exe != "" {
		if err := os.Symlink(exe, filepath.Join(dir, "exe")); err != nil {
			t.Fatal(err)
		}
	}
}

// env is a fake machine: a home, a /proc, Tetragon's settings and the folder the
// policy is installed in.
type env struct {
	home, proc, conf, dir, policy string
}

func newEnv(t *testing.T) env {
	t.Helper()
	proc := t.TempDir()
	if err := os.WriteFile(filepath.Join(proc, "stat"), []byte(fmt.Sprintf("cpu 1 2 3\nbtime %d\n", boot)), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	conf := t.TempDir()
	if err := os.WriteFile(filepath.Join(conf, "export-filename"), nil, 0o644); err != nil { // the export is off
		t.Fatal(err)
	}
	return env{home: "/home/u", proc: proc, conf: conf, dir: dir, policy: filepath.Join(dir, "sentient.yaml")}
}

// install writes the current policy for the home, with the given modification time.
func (e env) install(t *testing.T, mtime time.Time) {
	t.Helper()
	text, err := RenderWith(Options{Homes: []string{e.home}})
	if err != nil {
		t.Fatal(err)
	}
	e.write(t, e.policy, text, mtime)
}

func (e env) write(t *testing.T, path, text string, mtime time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func (e env) check() Report {
	return Check(CheckOptions{PolicyFile: e.policy, Homes: []string{e.home}, Proc: e.proc, ConfDir: e.conf})
}

func at(sec int) time.Time { return time.Unix(boot+int64(sec), 0) }

func lineFor(r Report, label string) []Line {
	var out []Line
	for _, l := range r.Lines {
		if l.Label == label {
			out = append(out, l)
		}
	}
	return out
}

func TestCheckPassesWithTheCurrentPolicyLoadedByTetragonAndTheExportOff(t *testing.T) {
	e := newEnv(t)
	e.install(t, at(50))
	fakeProc(t, e.proc, 10, 1, "tetragon", "/usr/local/bin/tetragon", 100)
	r := e.check()
	if !r.OK() {
		t.Fatalf("report = %+v", r.Lines)
	}
	for _, label := range []string{"policy", "tetragon", "export"} {
		if l := lineFor(r, label); len(l) != 1 || !l[0].OK {
			t.Errorf("%s = %+v", label, l)
		}
	}
	if l := lineFor(r, "policy"); !strings.Contains(l[0].Text, "an agent update never needs it changed") {
		t.Errorf("policy line = %q", l[0].Text)
	}
	// an agent that started before Tetragon is no longer a problem: nothing follows children
	fakeProc(t, e.proc, 20, 1, "claude", "/home/u/.local/share/claude/versions/2.1.9", 10)
	if r := e.check(); !r.OK() || len(lineFor(r, "agents")) != 0 {
		t.Errorf("an early agent is flagged: %+v", r.Lines)
	}
}

func TestCheckFlagsAMissingPolicyFile(t *testing.T) {
	e := newEnv(t)
	fakeProc(t, e.proc, 10, 1, "tetragon", "/usr/local/bin/tetragon", 100)
	r := e.check()
	l := lineFor(r, "policy")
	if r.OK() || len(l) != 1 || l[0].OK || !strings.Contains(l[0].Text, "not installed") {
		t.Errorf("policy = %+v", l)
	}
}

func TestCheckFlagsAPolicyThatDoesNotCoverTheHome(t *testing.T) {
	e := newEnv(t)
	text, err := RenderWith(Options{Homes: []string{"/home/someone-else"}})
	if err != nil {
		t.Fatal(err)
	}
	e.write(t, e.policy, text, at(50))
	fakeProc(t, e.proc, 10, 1, "tetragon", "/usr/local/bin/tetragon", 100)
	l := lineFor(e.check(), "policy")
	if len(l) != 1 || l[0].OK || !strings.Contains(l[0].Text, "does not cover /home/u") {
		t.Errorf("policy = %+v", l)
	}
}

func TestCheckFlagsAPolicyChangedAfterTetragonStarted(t *testing.T) {
	e := newEnv(t)
	e.install(t, at(500))
	fakeProc(t, e.proc, 10, 1, "tetragon", "/usr/local/bin/tetragon", 100)
	l := lineFor(e.check(), "tetragon")
	if len(l) != 1 || l[0].OK || !strings.Contains(l[0].Text, "Restart Tetragon") {
		t.Errorf("tetragon = %+v", l)
	}
}

func TestCheckFlagsTetragonNotRunning(t *testing.T) {
	e := newEnv(t)
	e.install(t, at(50))
	l := lineFor(e.check(), "tetragon")
	if len(l) != 1 || l[0].OK || !strings.Contains(l[0].Text, "not running") {
		t.Errorf("tetragon = %+v", l)
	}
}

// Tetragon's own JSON export would keep a copy of every process's events.
func TestCheckFlagsTetragonsJSONExportBeingOn(t *testing.T) {
	e := newEnv(t)
	e.install(t, at(50))
	fakeProc(t, e.proc, 10, 1, "tetragon", "/usr/local/bin/tetragon", 100)
	if err := os.WriteFile(filepath.Join(e.conf, "export-filename"), []byte("/var/log/tetragon/tetragon.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := e.check()
	l := lineFor(r, "export")
	if r.OK() || len(l) != 1 || l[0].OK || !strings.Contains(l[0].Text, "/var/log/tetragon/tetragon.log") || !strings.Contains(l[0].Text, "echo -n | sudo tee") {
		t.Errorf("export = %+v", l)
	}
	// no setting file at all means no export
	if err := os.Remove(filepath.Join(e.conf, "export-filename")); err != nil {
		t.Fatal(err)
	}
	if l := lineFor(e.check(), "export"); len(l) != 1 || !l[0].OK {
		t.Errorf("export without a setting = %+v", l)
	}
}

func TestCheckWithoutProc(t *testing.T) {
	e := newEnv(t)
	e.install(t, at(50))
	r := Check(CheckOptions{PolicyFile: e.policy, Homes: []string{e.home}, Proc: filepath.Join(t.TempDir(), "nope"), ConfDir: e.conf})
	l := lineFor(r, "tetragon")
	if len(l) != 1 || l[0].OK || !strings.Contains(l[0].Text, "cannot read") {
		t.Errorf("tetragon = %+v", l)
	}
}

func TestCheckUsesTheDefaultPaths(t *testing.T) {
	// the defaults point at the real machine; all this asserts is that they are filled in
	r := Check(CheckOptions{Homes: []string{"/home/u"}, Proc: filepath.Join(t.TempDir(), "nope")})
	if len(r.Lines) == 0 {
		t.Error("no lines")
	}
}

func TestBootTimeNeedsBtime(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte("cpu 1 2 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bootTime(dir); err == nil {
		t.Error("a /proc/stat without btime was accepted")
	}
}
