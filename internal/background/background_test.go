package background

import "testing"

func TestKey(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		key  string
		want bool
	}{
		// the agent's own binary is not a background command: a copy of it is only
		// the stub a process is before it runs its program
		{"2.1.305 -c", "", false},
		{"claude --resume f95ecbb7 --model opus", "", false},
		{"2.1.305 -G --hidden", "", false},
		{"node server.js", "", false},
		{"git status --short", "git status", true},
		{"git -c core.askPass= -c protocol.ext.allow=never status --short", "git status", true},
		{"git -C /repo rev-parse --show-toplevel", "git rev-parse", true},
		{"git -c core.fsmonitor= --no-optional-locks config --get remote.origin.url", "git config --get", true},
		{"git config --get-regexp ^remote", "git config --get-regexp", true},
		{"git config user.name x", "", false}, // a write
		{"git remote get-url origin", "git remote get-url", true},
		{"git remote add x y", "", false},
		{"git remote", "git remote", true}, // only lists the names
		{"git remote -v", "git remote", true},
		{"git remote -v add x y", "", false},
		{"git ls-files --others", "git ls-files", true},
		{"git push origin main", "", false},
		// Claude Code's git: a long list of -c settings, one of them a shell function
		// whose spaces split it into fields
		{"git -c core.askPass= -c core.alternateRefsCommand=f() { git --git-dir=$1 for-each-ref --format='%(objectname)'; }; f -c submodule.recurse=false -c core.hooksPath=/dev/null --no-optional-locks status --porcelain --ignore-submodules=dirty", "git status", true},
		{"git -c core.alternateRefsCommand=f() { git --git-dir=$1 for-each-ref; }; f -c core.quotepath=false ls-files --others --exclude-standard", "git ls-files", true},
		{"git -c core.alternateRefsCommand=f() { git --git-dir=$1 for-each-ref; }; f --no-optional-locks rev-parse --abbrev-ref HEAD", "git rev-parse", true},
		{"git -c core.alternateRefsCommand=f() { git x; }; f push origin main", "", false}, // the brace value doesn't make a push housekeeping
		{"git -c core.alternateRefsCommand=f() { git x; }", "", false},                     // never closed
		{"git -c", "", false},
		// the agent's bundled ripgrep, run as its own binary for the Glob and Grep tools
		{"2.1.316 --no-config --files --follow --hidden --glob !.git/ /home/u/.codex/sessions", "file search (ripgrep)", true},
		{"2.1.316 --resume x", "", false},
		{"claude --no-config", "", false}, // only the version-named binary
		// the GitHub CLI's issue listing, as Claude Code runs it when it starts
		{"gh issue list -R anthropics/claude-code --author @me --state closed --search closed:>2026-09-30 --json number,title --limit 30", "gh issue list", true},
		{"gh issue list", "gh issue list", true},
		{"gh --repo x/y issue list", "gh issue list", true},
		{"gh issue create --title x", "", false}, // writes to GitHub: not housekeeping
		{"gh pr list", "", false},
		{"gh issue", "", false},
		{"gh", "", false},
		{"git", "", false},
		{"ls -la", "", false},
		{"", "", false},
	} {
		key, ok := Key(tc.cmd)
		if key != tc.key || ok != tc.want {
			t.Errorf("Key(%q) = %q, %v; want %q, %v", tc.cmd, key, ok, tc.key, tc.want)
		}
	}
}

func TestIsToolRun(t *testing.T) {
	for argv, want := range map[string]bool{
		`["-G","--ignore-files","--hidden","-I","--exclude-dir=.git","-n","x"]`: true, // the shell's grep
		`["-S","dfs","-regextype","findutils-default",".","-name","x"]`:         true, // the shell's find
		`["-G","--hidden"]`: false, // not the injected flags
		`["-c"]`:            false, // `claude -c`, continuing a conversation
		`[]`:                false,
		``:                  false,
	} {
		if got := IsToolRun(argv); got != want {
			t.Errorf("IsToolRun(%q) = %v, want %v", argv, got, want)
		}
	}
}

func TestEffectiveCommand(t *testing.T) {
	for _, tc := range []struct{ argv, want string }{
		{`["-G","--ignore-files","--hidden","-I","--exclude-dir=.git","--exclude-dir=.svn","-n","a b","f.go"]`, "grep -n a b f.go"},
		// 2.1.330 adds --encoding=UTF-8 first (a grep left unreported on 2026-11-30)
		{`["-G","--ignore-files","--hidden","-I","--encoding=UTF-8","--exclude-dir=.git","-n","Clock","web/t.html"]`, "grep -n Clock web/t.html"},
		{`["-G","--ignore-files","--hidden","-I"]`, "grep"},
		{`["-S","dfs","-regextype","findutils-default",".","-name","x"]`, "find . -name x"},
		{`["status"]`, "claude status"},
		{`bad json`, "claude"},
	} {
		if got := EffectiveCommand("/x/claude", tc.argv); got != tc.want {
			t.Errorf("EffectiveCommand(%q) = %q, want %q", tc.argv, got, tc.want)
		}
	}
	if p := ToolRunPrefixes(); len(p) != 2 {
		t.Errorf("ToolRunPrefixes = %v", p)
	}
}

// Claude Code starts every git with a long run of -c options, so rows cut to a
// line all looked the same: Display keeps the subcommand.
func TestDisplayDropsGitsLeadingOptions(t *testing.T) {
	fn := "core.alternateRefsCommand=f() { git --git-dir=$1 for-each-ref --format='%(objectname)'; }; f"
	for _, tc := range []struct{ in, want string }{
		{"git -c core.askPass= -c protocol.ext.allow=never config --get remote.origin.url", "git config --get remote.origin.url"},
		{"git -c core.askPass= -c " + fn + " -c gc.auto=0 remote get-url origin", "git remote get-url origin"},
		{"git -C /repo status --short", "git -C /repo status --short"}, // which repo stays visible
		{"git -c a=b -C /repo -c c=d remote get-url origin", "git -C /repo remote get-url origin"},
		{"git status", "git status"},
		{"git -c a=b", "git -c a=b"}, // nothing after the options: unchanged
		{"/usr/bin/git -c a=b rev-parse HEAD", "git rev-parse HEAD"},
		{"ls -l", "ls -l"},
		{"", ""},
	} {
		if got := Display(tc.in); got != tc.want {
			t.Errorf("Display(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCommandLine(t *testing.T) {
	for _, tc := range []struct{ bin, argv, want string }{
		{"/usr/bin/git", `["status","--short"]`, "git status --short"},
		{"/x/2.1.305", `["-c"]`, "2.1.305 -c"},
		{"/bin/ls", ``, "ls"},
		{"/bin/ls", `not json`, "ls"},
		// a script run through its #! line carries its own path first
		{"/usr/bin/which", `["/usr/bin/which","sqlite3"]`, "which sqlite3"},
		{"/usr/bin/which", `["sqlite3","/usr/bin/which"]`, "which sqlite3 /usr/bin/which"},
	} {
		if got := CommandLine(tc.bin, tc.argv); got != tc.want {
			t.Errorf("CommandLine(%q, %q) = %q, want %q", tc.bin, tc.argv, got, tc.want)
		}
	}
}
