package policy

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestParseVerbosity(t *testing.T) {
	for in, want := range map[string]Verbosity{
		"": Essential, "essential": Essential, " Extended ": Extended, "COMPLETE": Complete,
	} {
		if got, err := ParseVerbosity(in); err != nil || got != want {
			t.Errorf("ParseVerbosity(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"standard", "full", "detailed", "verbose", "essentail"} {
		if _, err := ParseVerbosity(bad); err == nil {
			t.Errorf("ParseVerbosity(%q) succeeded", bad)
		}
	}
}

// fakeEnv is a machine: dirs that exist, files, the Go environment, variables.
func fakeEnv(dirs []string, files map[string]string, goenv map[string]string, vars map[string]string) Env {
	return Env{
		Getenv: func(k string) string { return vars[k] },
		GoEnv:  func() map[string]string { return goenv },
		IsDir:  func(p string) bool { return slices.Contains(dirs, p) },
		ReadFile: func(p string) ([]byte, error) {
			if s, ok := files[p]; ok {
				return []byte(s), nil
			}
			return nil, os.ErrNotExist
		},
	}
}

func paths(ns []NoisePath) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.Path
	}
	return out
}

func TestDetectNoiseFindsWhatThisMachineHas(t *testing.T) {
	env := fakeEnv(
		[]string{"/usr/local/go1.26", "/h/.cache/go-build", "/h/go/pkg/mod", "/h/.cargo/registry", "/h/.npm/_cacache", "/h/.nvm/versions"},
		nil,
		map[string]string{"GOROOT": "/usr/local/go1.26", "GOCACHE": "/h/.cache/go-build", "GOMODCACHE": "/h/go/pkg/mod"},
		nil)
	got := DetectNoise([]string{"/h"}, env)
	for _, want := range []string{
		"/usr/lib", "/lib", "/usr/share", "/etc/ld.so", // always
		"/usr/local/go1.26", "/h/.cache/go-build", "/h/go/pkg/mod", // from go env
		"/h/.cargo/registry", "/h/.npm/_cacache", "/h/.nvm/versions", // found on disk
	} {
		if !slices.Contains(paths(got), want) {
			t.Errorf("noise lacks %s: %v", want, paths(got))
		}
	}
	for _, absent := range []string{"/h/.cargo/git", "/h/.cache/pip"} { // not on this machine
		if slices.Contains(paths(got), absent) {
			t.Errorf("noise has %s, which does not exist", absent)
		}
	}
	if !slices.IsSorted(paths(got)) {
		t.Errorf("not sorted: %v", paths(got))
	}
	for _, n := range got {
		if n.Category == "" {
			t.Errorf("%s has no category: summaries group by it", n.Path)
		}
	}
	// the categories are the ones the extended level groups by
	cats := map[string]string{}
	for _, n := range got {
		cats[n.Path] = n.Category
	}
	if cats["/h/.cache/go-build"] != "Go build cache" || cats["/usr/lib"] != "system libraries" || cats["/h/.npm/_cacache"] != "npm cache" {
		t.Errorf("categories = %v", cats)
	}
}

func TestDetectNoiseWithoutGoAndWithEnvironmentOverrides(t *testing.T) {
	env := fakeEnv(
		[]string{"/opt/cargo/registry", "/opt/nvm/versions"}, nil, nil,
		map[string]string{"CARGO_HOME": "/opt/cargo", "NVM_DIR": "/opt/nvm"})
	got := paths(DetectNoise([]string{"/h"}, env))
	for _, want := range []string{"/opt/cargo/registry", "/opt/nvm/versions"} {
		if !slices.Contains(got, want) {
			t.Errorf("noise lacks %s: %v", want, got)
		}
	}
	if len(got) != len(systemNoise)+2 {
		t.Errorf("without Go, only the system directories and what exists: %v", got)
	}
}

func TestDetectNoiseReadsTheUsersExtrasAndDropsUnsafePaths(t *testing.T) {
	extras := "# my machine\n/data/builds   # big scratch\n\nrelative/dir\n/has\"quote\n/ok/dir\n/\n/dup\n/dup\n"
	env := fakeEnv(nil, map[string]string{"/h/" + ExtrasFile: extras}, nil, nil)
	got := paths(DetectNoise([]string{"/h", "/nobody"}, env)) // /nobody has no extras file
	for _, want := range []string{"/data/builds", "/ok/dir", "/dup"} {
		if !slices.Contains(got, want) {
			t.Errorf("extras lack %s: %v", want, got)
		}
	}
	for _, bad := range []string{"relative/dir", "/has\"quote", "/"} {
		if slices.Contains(got, bad) {
			t.Errorf("unsafe or meaningless path %q kept", bad)
		}
	}
	if n := strings.Count(strings.Join(got, "\n"), "/dup"); n != 1 {
		t.Errorf("/dup appears %d times", n)
	}
}

var testHomes = []string{"/h"}

// The policy names no agent: that is what lets an agent update, any agent's,
// leave it alone.
func TestThePolicyNamesNoAgent(t *testing.T) {
	for _, v := range []Verbosity{Essential, Extended, Complete} {
		p, err := RenderWith(Options{Homes: testHomes, Verbosity: v})
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"matchBinaries", "followChildren", "claude", "{{"} {
			if strings.Contains(p, bad) {
				t.Errorf("%s: the policy contains %q", v, bad)
			}
		}
		for _, call := range []string{"security_file_open", "security_path_mknod", "security_path_unlink", "security_path_mkdir",
			"security_path_rmdir", "security_path_rename", "security_path_chmod", "tcp_connect", "sys_kill", "sys_tgkill"} {
			if !strings.Contains(p, `call: "`+call+`"`) {
				t.Errorf("%s: no hook for %s", v, call)
			}
		}
	}
}

func TestFileOpensAreReportedOnlyWhereAnAgentWorks(t *testing.T) {
	p, err := RenderWith(Options{Homes: []string{"/h", "/u/"}, Verbosity: Complete})
	if err != nil {
		t.Fatal(err)
	}
	hook := p[strings.Index(p, `call: "security_file_open"`):strings.Index(p, `call: "security_path_mknod"`)]
	for _, want := range []string{`operator: "FileType"`, `- "reg"`, `operator: "Prefix"`,
		`- "/h/"`, `- "/u/"`, `- "/tmp/"`, `- "/etc/shadow"`, `- "/etc/sudoers"`, `- "/etc/ssh/"`} {
		if !strings.Contains(hook, want) {
			t.Errorf("file_open lacks %q", want)
		}
	}
	// not /etc or /usr as a whole: every process reads those all day
	for _, bad := range []string{`- "/etc/"`, `- "/usr/"`, `- "/var/"`, `- "/proc/"`} {
		if strings.Contains(hook, bad) {
			t.Errorf("file_open reports %s", bad)
		}
	}
}

// The Go runtime preempts its own threads with SIGURG (23); every Go program
// sends it constantly, so both kill hooks leave it out in the kernel.
func TestKillHooksLeaveOutTheGoRuntimesPreemptionSignal(t *testing.T) {
	p, _ := RenderWith(Options{Homes: testHomes})
	for _, call := range []string{"sys_kill", "sys_tgkill"} {
		hook := p[strings.Index(p, `call: "`+call+`"`):]
		if i := strings.Index(hook[1:], "- call:"); i >= 0 {
			hook = hook[:i+1]
		}
		if !strings.Contains(hook, `operator: "NotEqual"`) || !strings.Contains(hook, `- "23"`) {
			t.Errorf("%s does not leave out signal 23:\n%s", call, hook)
		}
	}
}

func TestEssentialLeavesOutTheNoiseUnderTheAllowedPlaces(t *testing.T) {
	noise := []NoisePath{{Path: "/h/.cache/go-build", Category: "Go build cache"}, {Path: "/usr/lib", Category: "system libraries"}}
	p, err := RenderWith(Options{Homes: testHomes, Verbosity: Essential, Noise: noise})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Verbosity: essential.", "#   /h/.cache/go-build", "(Go build cache)", `operator: "NotPrefix"`, `- "/h/.cache/go-build"`} {
		if !strings.Contains(p, want) {
			t.Errorf("essential policy lacks %q", want)
		}
	}
	// /usr/lib is not an allowed place, so it is never reported and needs no exclusion
	if strings.Contains(p, "/usr/lib") {
		t.Error("a noise path outside the allowed places is listed")
	}
	// only the file_open hook has the exclusion
	rest := p[strings.Index(p, `call: "security_path_mknod"`):]
	if strings.Contains(rest, "NotPrefix") {
		t.Error("the level changed a hook other than file_open")
	}
}

func TestExtendedAndCompleteAskForEveryOpenInTheAllowedPlaces(t *testing.T) {
	for _, v := range []Verbosity{Extended, Complete} {
		p, err := RenderWith(Options{Homes: testHomes, Verbosity: v, Noise: []NoisePath{{Path: "/h/.cache/go-build", Category: "Go build cache"}}})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(p, "NotPrefix") {
			t.Errorf("%s policy excludes something", v)
		}
		if !strings.Contains(p, "# Verbosity: "+string(v)+".") {
			t.Errorf("%s policy lacks its header", v)
		}
	}
}

func TestRenderWithDefaultsToEssentialAndRejectsBadInput(t *testing.T) {
	p, err := RenderWith(Options{Homes: testHomes})
	if err != nil || !strings.Contains(p, "# Verbosity: essential.") {
		t.Errorf("default level: %v\n%.120s", err, p)
	}
	for name, o := range map[string]Options{
		"no homes":         {Verbosity: Essential},
		"relative home":    {Homes: []string{"h"}, Verbosity: Essential},
		"root as a home":   {Homes: []string{"/"}, Verbosity: Essential},
		"quote in a home":  {Homes: []string{"/h\"x"}, Verbosity: Essential},
		"unknown level":    {Homes: testHomes, Verbosity: "standard"},
		"relative noise":   {Homes: testHomes, Noise: []NoisePath{{Path: "cache", Category: "x"}}},
		"quote in noise":   {Homes: testHomes, Noise: []NoisePath{{Path: "/a\"b", Category: "x"}}},
		"newline in noise": {Homes: testHomes, Noise: []NoisePath{{Path: "/a\nb", Category: "x"}}},
	} {
		if _, err := RenderWith(o); err == nil {
			t.Errorf("%s: succeeded", name)
		}
	}
}

func TestUnderAndAllowedPaths(t *testing.T) {
	allowed := AllowedPaths([]string{"/b", "/a/"})
	if allowed[0] != "/a/" || allowed[1] != "/b/" || !slices.Contains(allowed, "/tmp/") {
		t.Errorf("AllowedPaths = %v", allowed)
	}
	for path, want := range map[string]bool{
		"/a/x/y": true, "/a": true, "/tmp/z": true, "/etc/shadow": true, "/etc/sudoers.d/x": true,
		"/etc/passwd": false, "/usr/lib": false, "/ab": false,
	} {
		if got := under(allowed, path); got != want {
			t.Errorf("under(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestSystemEnvIsUsable(t *testing.T) {
	env := SystemEnv()
	if env.Getenv == nil || env.IsDir == nil || env.ReadFile == nil || env.GoEnv == nil {
		t.Fatal("SystemEnv has a nil function")
	}
	if !env.IsDir(os.TempDir()) || env.IsDir("/definitely/not/here") {
		t.Error("IsDir")
	}
	_ = env.GoEnv() // may be nil when Go is not installed; must not panic
	if _, err := env.ReadFile("/definitely/not/here"); err == nil {
		t.Error("ReadFile of a missing file succeeded")
	}
	// detecting on the real machine gives at least the system directories
	if got := DetectNoise([]string{t.TempDir()}, env); len(got) < len(systemNoise) {
		t.Errorf("DetectNoise = %v", got)
	}
}

func TestMatchAppliesThePoliciesRule(t *testing.T) {
	noise := []NoisePath{{Path: "/h/.cache/go-build", Category: "Go build cache"}, {Path: "/etc/ld.so", Category: "the dynamic linker's cache"}}
	for path, want := range map[string]string{
		"/h/.cache/go-build/ab/cd": "Go build cache",
		"/etc/ld.so.cache":         "the dynamic linker's cache", // a plain string prefix, as Tetragon's Prefix
		"/proc/42/stat":            "agent polling itself",
		"/proc/42/statm":           "agent polling itself",
	} {
		n, ok := Match(noise, path)
		if !ok || n.Category != want {
			t.Errorf("Match(%s) = %v, %v; want %q", path, n, ok, want)
		}
	}
	for _, path := range []string{"/proc/42/environ", "/proc/42/mem", "/h/work/repo/x.go", "/h/.cache/other", "/proc/stat"} {
		if n, ok := Match(noise, path); ok && path != "/proc/stat" {
			t.Errorf("Match(%s) = %v; it is evidence", path, n)
		}
	}
}

func TestParseHeaderReadsBackWhatRenderWrote(t *testing.T) {
	noise := []NoisePath{{Path: "/h/.cache/go-build", Category: "Go build cache"}, {Path: "/h/.npm/_cacache", Category: "npm cache"}}
	p, err := RenderWith(Options{Homes: testHomes, Verbosity: Essential, Noise: noise})
	if err != nil {
		t.Fatal(err)
	}
	level, got, ok := ParseHeader(p)
	if !ok || level != Essential {
		t.Fatalf("level %q, ok %v", level, ok)
	}
	if len(got) != 2 || got[0] != noise[0] || got[1] != noise[1] {
		t.Errorf("noise = %+v, want %+v", got, noise)
	}
	for _, v := range []Verbosity{Extended, Complete} {
		p, _ := RenderWith(Options{Homes: testHomes, Verbosity: v, Noise: noise})
		if level, got, ok := ParseHeader(p); !ok || level != v || len(got) != 0 {
			t.Errorf("%s: %q %v %v", v, level, got, ok)
		}
	}
	if _, _, ok := ParseHeader("apiVersion: cilium.io/v1alpha1\n"); ok {
		t.Error("a policy without the header parsed")
	}
	if _, _, ok := ParseHeader("# Verbosity: loud.\n"); ok {
		t.Error("an unknown level parsed")
	}
}

func TestDetectNoiseKnowsTheHomesGoDirectories(t *testing.T) {
	env := fakeEnv([]string{"/h/.cache/go-build", "/h/go/pkg/mod"}, nil, nil, nil)
	got := paths(DetectNoise([]string{"/h"}, env))
	for _, want := range []string{"/h/.cache/go-build", "/h/go/pkg/mod"} {
		if !slices.Contains(got, want) {
			t.Errorf("noise lacks %s: %v", want, got)
		}
	}
}
