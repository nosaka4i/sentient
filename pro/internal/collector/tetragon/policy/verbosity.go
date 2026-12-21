package policy

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Verbosity is how much of the kernel's stream the policy asks for (see
// docs/capture-verbosity.md).
type Verbosity string

const (
	// Essential leaves out the opens of build caches, toolchains and system
	// libraries: noise that is not evidence. The default.
	Essential Verbosity = "essential"
	// Extended asks for everything; sentientd counts the noise per command
	// instead of storing it.
	Extended Verbosity = "extended"
	// Complete asks for everything and sentientd stores all of it.
	Complete Verbosity = "complete"
)

// ParseVerbosity reads a level name; the empty string is Essential.
func ParseVerbosity(s string) (Verbosity, error) {
	switch v := Verbosity(strings.ToLower(strings.TrimSpace(s))); v {
	case "":
		return Essential, nil
	case Essential, Extended, Complete:
		return v, nil
	}
	return "", fmt.Errorf("unknown verbosity %q (use essential, extended or complete)", s)
}

// NoisePath is a location whose file opens are noise, and its named category
// ("Go build cache", "system libraries"): `extended` groups the counts by it.
type NoisePath struct {
	Path     string
	Category string
	// Anywhere makes Path match wherever it appears in a path, not only at the
	// start: a dependency cache whose folder is set by the user (Go's module
	// cache under any GOPATH, ".../pkg/mod/"). Only sentientd's own filter uses
	// it; a Tetragon policy can only exclude by prefix, so the policy never
	// gets such an entry.
	Anywhere bool
	// Exact makes Path match only that path itself: the root directory, which
	// every process opens, must not make every path noise. Like Anywhere it is
	// only for sentientd's own filter, never a kernel mute or a policy entry.
	Exact bool
}

// systemNoise is always excluded at Essential: loaded by every program on exec.
var systemNoise = []NoisePath{
	{Path: "/usr/lib", Category: "system libraries"},
	{Path: "/usr/lib64", Category: "system libraries"},
	{Path: "/lib", Category: "system libraries"},
	{Path: "/lib64", Category: "system libraries"},
	{Path: "/usr/share", Category: "shared system files"},
	{Path: "/etc/ld.so", Category: "the dynamic linker's cache"},
}

// procNoise is /proc/<pid>/stat and statm: an agent polling its own process.
// The rest of /proc stays recorded (/proc/<pid>/environ and mem are how one
// process reads another's secrets), so it is excluded by two selectors in the
// template, not by a path here.
const procPrefix = "/proc/"

// Env is what noise detection reads from the machine, so tests can supply it.
type Env struct {
	Getenv func(string) string
	// GoEnv returns `go env` values (GOROOT, GOCACHE, GOMODCACHE); nil or an
	// empty map when Go is not installed.
	GoEnv func() map[string]string
	// IsDir reports whether a directory exists.
	IsDir func(string) bool
	// ReadFile reads a user's extra noise paths.
	ReadFile func(string) ([]byte, error)
}

// SystemEnv is the real machine.
func SystemEnv() Env {
	return Env{
		Getenv: os.Getenv,
		GoEnv: func() map[string]string {
			out, err := exec.Command("go", "env", "GOROOT", "GOCACHE", "GOMODCACHE").Output()
			if err != nil {
				return nil
			}
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(lines) < 3 {
				return nil
			}
			return map[string]string{"GOROOT": lines[0], "GOCACHE": lines[1], "GOMODCACHE": lines[2]}
		},
		IsDir:    func(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() },
		ReadFile: os.ReadFile,
	}
}

// ExtrasFile is where a user lists more noise locations, one absolute prefix
// per line (# starts a comment), relative to their home.
const ExtrasFile = ".config/sentient/noise-paths"

// DetectNoise finds the locations whose opens are noise on this machine, for
// the given homes: build caches and toolchains of the ecosystems found, the
// system library directories, and what each home lists in ExtrasFile. A path
// that has to be quoted into YAML safely (no quotes, backslashes or newlines)
// and is absolute is kept; the rest is dropped.
func DetectNoise(homes []string, env Env) []NoisePath {
	seen := map[string]NoisePath{}
	add := func(p, why string, mustExist bool) {
		p = filepath.Clean(strings.TrimSpace(p))
		if !filepath.IsAbs(p) || p == "/" || strings.ContainsAny(p, "\"\\\n\r") {
			return
		}
		if mustExist && !env.IsDir(p) {
			return
		}
		if _, ok := seen[p]; !ok {
			seen[p] = NoisePath{Path: p, Category: why}
		}
	}
	for _, n := range systemNoise {
		add(n.Path, n.Category, false)
	}
	if goenv := env.GoEnv(); goenv != nil {
		add(goenv["GOROOT"], "Go toolchain", true)
		add(goenv["GOCACHE"], "Go build cache", true)
		add(goenv["GOMODCACHE"], "Go module cache", true)
	}
	for _, h := range homes {
		cargo := env.Getenv("CARGO_HOME")
		if cargo == "" {
			cargo = filepath.Join(h, ".cargo")
		}
		add(filepath.Join(cargo, "registry"), "Rust crate cache", true)
		add(filepath.Join(cargo, "git"), "Rust git cache", true)
		add(filepath.Join(h, ".npm/_cacache"), "npm cache", true)
		nvm := env.Getenv("NVM_DIR")
		if nvm == "" {
			nvm = filepath.Join(h, ".nvm")
		}
		add(filepath.Join(nvm, "versions"), "Node toolchains", true)
		add(filepath.Join(h, ".cache/pip"), "pip cache", true)
		// sentientd runs as another user than the one who builds, so go env is not enough
		add(filepath.Join(h, ".cache/go-build"), "Go build cache", true)
		add(filepath.Join(h, "go/pkg/mod"), "Go module cache", true)

		if b, err := env.ReadFile(filepath.Join(h, ExtrasFile)); err == nil {
			sc := bufio.NewScanner(strings.NewReader(string(b)))
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if i := strings.Index(line, "#"); i >= 0 {
					line = strings.TrimSpace(line[:i])
				}
				if line != "" {
					add(line, "listed in "+filepath.Join("~", ExtrasFile), false)
				}
			}
		}
	}
	out := make([]NoisePath, 0, len(seen))
	for _, n := range seen {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// comment is the policy's header lines about the level: what was left out, so
// the installed file explains itself.
func comment(v Verbosity, noise []NoisePath) string {
	var b strings.Builder
	switch v {
	case Essential:
		b.WriteString("# Verbosity: essential. Opens of these locations are not reported:\n")
		for _, n := range noise {
			fmt.Fprintf(&b, "#   %-40s (%s)\n", n.Path, n.Category)
		}
	case Extended:
		b.WriteString("# Verbosity: extended. Every event is reported; sentientd counts the noise per command and stores the rest.\n")
	default:
		b.WriteString("# Verbosity: complete. Every event is reported; sentientd stores all of them.\n")
	}
	return b.String()
}

// Options are what RenderWith writes.
type Options struct {
	// Homes are the home directories whose files the policy reports opens of.
	Homes     []string
	Verbosity Verbosity // empty is Essential
	Noise     []NoisePath
}

// sharedPlaces are the places outside a home directory the file_open hook
// reports opens of: scratch space, and the system files an agent has no business
// reading (see rules.yaml). The hook does not report opens anywhere else: every
// process on the machine reads /etc, /usr and /var all day, and none of it is
// evidence about an agent.
var sharedPlaces = []string{"/tmp/", "/etc/shadow", "/etc/sudoers", "/etc/ssh/"}

// AllowedPaths are the prefixes the file_open hook reports opens under: each
// home directory, and sharedPlaces.
func AllowedPaths(homes []string) []string {
	out := make([]string, 0, len(homes)+len(sharedPlaces))
	for _, h := range homes {
		out = append(out, strings.TrimRight(h, "/")+"/")
	}
	sort.Strings(out)
	return append(out, sharedPlaces...)
}

// RenderWith returns the policy for the given options. It names no agent:
// Tetragon reports the events for every process and sentientd keeps the
// agent's tree, so nothing has to be regenerated when an agent updates. At
// Essential the file_open hook leaves out the noise locations under the
// allowed places; at the other levels it asks for every open there.
func RenderWith(o Options) (string, error) {
	if o.Verbosity == "" {
		o.Verbosity = Essential
	}
	if _, err := ParseVerbosity(string(o.Verbosity)); err != nil {
		return "", err
	}
	if len(o.Homes) == 0 {
		return "", fmt.Errorf("policy: no home directory")
	}
	for _, h := range o.Homes {
		if !strings.HasPrefix(h, "/") || h == "/" || strings.ContainsAny(h, "\"\\\n\r") {
			return "", fmt.Errorf("policy: %q is not an absolute home directory", h)
		}
	}
	allowed := AllowedPaths(o.Homes)
	var excluded []string
	var shown []NoisePath
	for _, n := range o.Noise {
		if !strings.HasPrefix(n.Path, "/") || strings.ContainsAny(n.Path, "\"\\\n\r") {
			return "", fmt.Errorf("policy: noise path %q is not an absolute path", n.Path)
		}
		if o.Verbosity == Essential && under(allowed, n.Path) { // a noise path outside the allowed places is never reported anyway
			excluded = append(excluded, n.Path)
			shown = append(shown, n)
		}
	}
	var b strings.Builder
	err := tmpl.Execute(&b, struct {
		Allowed  []string
		Excluded []string
		Comment  string
	}{allowed, excluded, comment(o.Verbosity, shown)})
	if err != nil {
		return "", err
	}
	return b.String(), nil
}

// under reports whether path is at or below one of the prefixes.
func under(prefixes []string, path string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(path, p) || path+"/" == p || path == strings.TrimSuffix(p, "/") {
			return true
		}
	}
	return false
}

// Match reports which noise location a file open belongs to, with the same
// rule the policy applies: a plain string prefix, and /proc/<pid>/stat and
// statm. The category of /proc polling is "agent polling itself".
func Match(noise []NoisePath, path string) (NoisePath, bool) {
	if strings.HasPrefix(path, procPrefix) && (strings.HasSuffix(path, "/stat") || strings.HasSuffix(path, "/statm")) {
		return NoisePath{Path: procPrefix, Category: "agent polling itself"}, true
	}
	for _, n := range noise {
		switch {
		case n.Exact:
			if path == n.Path {
				return n, true
			}
		case n.Anywhere:
			if strings.Contains(path, n.Path) {
				return n, true
			}
		case strings.HasPrefix(path, n.Path):
			return n, true
		case strings.HasSuffix(n.Path, "/") && path == strings.TrimSuffix(n.Path, "/"):
			return n, true // opening the directory itself: "/dev" for "/dev/"
		}
	}
	return NoisePath{}, false
}

// ParseHeader reads the level and the noise locations back out of a policy
// that Render wrote (the "# Verbosity:" comment). ok is false when the text has
// no such header, e.g. a policy written before levels existed.
func ParseHeader(text string) (level Verbosity, noise []NoisePath, ok bool) {
	for _, line := range strings.Split(text, "\n") {
		if rest, found := strings.CutPrefix(line, "# Verbosity: "); found {
			word, _, _ := strings.Cut(rest, ".")
			v, err := ParseVerbosity(word)
			if err != nil {
				return "", nil, false
			}
			level, ok = v, true
			continue
		}
		rest, found := strings.CutPrefix(line, "#   /")
		if !ok || !found || strings.Contains(rest, "<pid>") {
			continue
		}
		path, cat, _ := strings.Cut("/"+rest, " ")
		cat = strings.TrimSpace(cat)
		cat = strings.TrimSuffix(strings.TrimPrefix(cat, "("), ")")
		noise = append(noise, NoisePath{Path: path, Category: cat})
	}
	return level, noise, ok
}
