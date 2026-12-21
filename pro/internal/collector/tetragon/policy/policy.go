// Package policy renders the Tetragon TracingPolicy that makes Tetragon report
// the events sentient records, and checks that it is installed. The policy names
// no agent: Tetragon reports every process and sentientd keeps the agent's tree,
// so an agent update needs nothing (docs/capture-without-pinning.md). It has no
// dependency on Tetragon's API, so the sen client can print the policy without
// linking the collector.
package policy

import (
	_ "embed"
	"strings"
	"text/template"
)

//go:embed sentient.yaml.tmpl
var source string

var tmpl = template.Must(template.New("policy").Parse(source))

// AgentPrefixes is where each home's agent binaries live, for the collector's
// own user-space filter. An entry ending in "/" matches everything under it
// (Claude's path contains its version and changes on every auto-update); any
// other entry is a single file.
func AgentPrefixes(homes []string) []string {
	out := []string{"/usr/local/bin/claude"}
	for _, h := range homes {
		out = append(out, h+"/.local/bin/claude", h+"/.local/share/claude/versions/")
	}
	return out
}

// IsAgent reports whether binary is one of the agent paths in prefixes (see
// AgentPrefixes).
func IsAgent(prefixes []string, binary string) bool {
	for _, p := range prefixes {
		if strings.HasSuffix(p, "/") {
			if strings.HasPrefix(binary, p) {
				return true
			}
		} else if binary == p {
			return true
		}
	}
	return false
}
