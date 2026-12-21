// Package background says which commands a coding agent runs on its own to do
// its job (reading the repo's git state, helper runs of its own binary),
// without a tool call in its log. The kernel sees them; they belong to the
// agent process, not to a prompt or session, and are shown grouped per command.
// Anything not matched here stays visible as its own unreported command.
//
// To teach sentient a new one, add a rule to rules.
package background

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
)

// RulesVersion changes whenever the rules do. A process is checked once per
// version, so a new rule applies to what was already recorded.
const RulesVersion = 5

// versionBinary matches an agent binary named by its version, like 2.1.305.
var versionBinary = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// gitReadOnly are the git subcommands the agent polls: they only read.
var gitReadOnly = map[string]bool{
	"status": true, "rev-parse": true, "config": true, "remote": true, "ls-files": true,
}

// rules each take the program name and its arguments and return the group key
// ("" when the rule does not apply).
var rules = []func(prog string, args []string) string{
	// the GitHub CLI listing issues: Claude Code runs `gh issue list -R
	// anthropics/claude-code --author @me --state closed ...` on its own when it
	// (re)starts. It reaches the network with the user's login, which the agent's
	// page shows from the kernel's events; it is listed there, not hidden.
	func(prog string, args []string) string {
		if prog != "gh" {
			return ""
		}
		var words []string
		for i := 0; i < len(args) && len(words) < 2; i++ {
			switch a := args[i]; {
			case a == "-R" || a == "--repo":
				i++ // takes a value
			case strings.HasPrefix(a, "-"):
			default:
				words = append(words, a)
			}
		}
		if len(words) == 2 && words[0] == "issue" && words[1] == "list" {
			return "gh issue list"
		}
		return ""
	},
	// git queries the agent makes about the working tree
	func(prog string, args []string) string {
		if prog != "git" {
			return ""
		}
		for i := 0; i < len(args); i++ {
			switch a := args[i]; {
			case a == "-c" || a == "-C":
				i = valueEnd(args, i+1) // takes a value
			case strings.HasPrefix(a, "-"):
			case gitReadOnly[a]:
				return gitKey(a, args[i+1:])
			default:
				return "" // some other subcommand
			}
		}
		return ""
	},
	// the agent's own file search: Claude Code runs its bundled ripgrep as its
	// own binary (named by version) with --no-config first, for its Glob and
	// Grep tools. The agent's binary has no such flag of its own.
	func(prog string, args []string) string {
		if versionBinary.MatchString(prog) && len(args) > 0 && args[0] == "--no-config" {
			return "file search (ripgrep)"
		}
		return ""
	},
}

// valueEnd returns the index of the last field of the value that starts at
// args[i]. Usually that is i itself. Claude Code passes git a shell function as
// a -c value (`core.alternateRefsCommand=f() { git ...; }; f`), whose spaces
// split it into several fields; it ends at the field after the closing `};`.
func valueEnd(args []string, i int) int {
	if i+1 >= len(args) || !strings.HasSuffix(args[i], "()") || args[i+1] != "{" {
		return i
	}
	for j := i + 1; j+1 < len(args); j++ {
		if strings.HasSuffix(args[j], "};") {
			return j + 1
		}
	}
	return i
}

// gitKey names a git command group: the subcommand, and for `config` and
// `remote` what it does (get-url, --get), which tells apart commands that
// would otherwise share a row.
func gitKey(sub string, rest []string) string {
	switch sub {
	case "config":
		for _, a := range rest {
			if a == "--get" || a == "--get-all" || a == "--get-regexp" {
				return "git config " + a
			}
		}
		return "" // a config write is not housekeeping
	case "remote":
		if len(rest) > 0 && (rest[0] == "get-url" || rest[0] == "show") {
			return "git remote " + rest[0]
		}
		if len(rest) == 0 || (len(rest) == 1 && (rest[0] == "-v" || rest[0] == "--verbose")) {
			return "git remote" // only lists the names
		}
		return "" // add/remove/set-url change the repo
	}
	return "git " + sub
}

// Key says whether a command line is a known background command, and gives the
// key its runs are grouped under.
func Key(command string) (string, bool) {
	f := strings.Fields(command)
	if len(f) == 0 {
		return "", false
	}
	prog := filepath.Base(f[0])
	for _, rule := range rules {
		if k := rule(prog, f[1:]); k != "" {
			return k, true
		}
	}
	return "", false
}

// Display shortens a background command line for a page. Claude Code starts
// every git with a long run of `-c name=value` options (about 700 characters)
// before the subcommand, so a list of them all looks the same when cut to a
// line. Display drops those options and keeps the subcommand and its
// arguments, and any `-C <path>` (which repo it ran in is worth seeing); any
// other command is returned as it is.
func Display(command string) string {
	f := strings.Fields(command)
	if len(f) == 0 || filepath.Base(f[0]) != "git" {
		return command
	}
	args := f[1:]
	out := []string{"git"}
	i := 0
	for i < len(args) && (args[i] == "-c" || args[i] == "-C") {
		end := valueEnd(args, i+1)
		if args[i] == "-C" {
			out = append(out, args[i:end+1]...)
		}
		i = end + 1
	}
	if i >= len(args) {
		return command
	}
	return strings.Join(append(out, args[i:]...), " ")
}

// Claude Code's shell snapshot replaces grep and find with its own binary run
// under another name (`exec -a ugrep|bfs <claude> <injected flags> <args>`).
// The collector keeps the arguments but not argv[0], so these are recognized by
// the flags the wrapper injects.
const (
	grepFlagsPrefix = `["-G","--ignore-files","--hidden","-I"`
	findFlagsPrefix = `["-S","dfs","-regextype","findutils-default"`
)

// ToolRunPrefixes are the starts of the stored argument lists of the redirected
// grep and find, for a database to match on.
func ToolRunPrefixes() []string { return []string{grepFlagsPrefix, findFlagsPrefix} }

// IsToolRun says whether a run of the agent's own binary is a shell command
// the snapshot redirected (grep, find), not an agent. argvJSON is the JSON
// array the collector stored.
func IsToolRun(argvJSON string) bool {
	return strings.HasPrefix(argvJSON, grepFlagsPrefix) || strings.HasPrefix(argvJSON, findFlagsPrefix)
}

// EffectiveCommand is the command a process ran as the agent's log would
// show it: for a redirected grep or find, the command the agent typed (the
// injected flags removed), else the process as it was started.
func EffectiveCommand(binary, argvJSON string) string {
	var a []string
	if err := json.Unmarshal([]byte(argvJSON), &a); err != nil {
		return CommandLine(binary, argvJSON)
	}
	switch {
	case strings.HasPrefix(argvJSON, grepFlagsPrefix):
		i := 4
		// Claude Code 2.1.330 also injects --encoding=UTF-8 before the excludes
		for i < len(a) && (strings.HasPrefix(a[i], "--exclude-dir=") || strings.HasPrefix(a[i], "--encoding=")) {
			i++
		}
		return strings.TrimSpace("grep " + strings.Join(a[i:], " "))
	case strings.HasPrefix(argvJSON, findFlagsPrefix):
		return strings.TrimSpace("find " + strings.Join(a[4:], " "))
	}
	return CommandLine(binary, argvJSON)
}

// CommandLine is a process as one would type it: the program name and its
// arguments (argvJSON is the JSON array the collector stored).
func CommandLine(binary, argvJSON string) string {
	var a []string
	_ = json.Unmarshal([]byte(argvJSON), &a)
	// A script run through its #! line is recorded with its own path first
	// (/usr/bin/which sqlite3 is ["/usr/bin/which", "sqlite3"]), which nobody
	// typed: without it the command reads as it was typed.
	if len(a) > 0 && a[0] == binary {
		a = a[1:]
	}
	return strings.TrimSpace(filepath.Base(binary) + " " + strings.Join(a, " "))
}
