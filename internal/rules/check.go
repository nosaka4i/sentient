package rules

import (
	"path/filepath"
	"slices"
)

// checks are the named conditions a rule can use when a path and an action are
// not enough: small Go functions, looked up by the name in the rules file.
var checks = map[string]func(Fact) bool{
	"credential_command": credentialCommand,
}

// Claude Code's own start-up lookups of its login and its GitHub integration
// (docs/rules.md, "Not alerts"). They are matched by the service the
// lookup names, since the other flags of the command vary.
var ownLoginServices = []string{"Claude Code-credentials", "Claude Code", "gh:github.com"}

// credentialCommand is a command that prints a stored credential:
// `security find-generic-password` or `find-internet-password`, and
// `gh auth token`, except the agent's own start-up lookups.
func credentialCommand(f Fact) bool {
	if f.Resource != "command" {
		return false
	}
	switch filepath.Base(f.Binary) {
	case "security":
		if len(f.Argv) == 0 || (f.Argv[0] != "find-generic-password" && f.Argv[0] != "find-internet-password") {
			return false
		}
		for i, a := range f.Argv {
			if a == "-s" && i+1 < len(f.Argv) && slices.Contains(ownLoginServices, f.Argv[i+1]) {
				return false
			}
		}
		return true
	case "gh":
		// plain `gh auth token` is the agent's own start-up lookup; the same command
		// with more on the line (another host, a scope) is not
		return len(f.Argv) > 2 && f.Argv[0] == "auth" && f.Argv[1] == "token"
	}
	return false
}
