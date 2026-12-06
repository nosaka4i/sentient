package policy

import (
	"slices"
	"testing"
)

func TestAgentPrefixes(t *testing.T) {
	got := AgentPrefixes([]string{"/home/a"})
	want := []string{"/usr/local/bin/claude", "/home/a/.local/bin/claude", "/home/a/.local/share/claude/versions/"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A version that does not exist yet is recognised: the folder is a prefix. That
// is why sentientd needs nothing when Claude updates.
func TestIsAgentRecognisesAnyVersionByItsFolder(t *testing.T) {
	prefixes := AgentPrefixes([]string{"/home/a"})
	for binary, want := range map[string]bool{
		"/home/a/.local/share/claude/versions/2.1.330":       true,
		"/home/a/.local/share/claude/versions/9.99.0-future": true,
		"/home/a/.local/bin/claude":                          true,
		"/usr/local/bin/claude":                              true,
		"/home/a/.local/bin/claude-other":                    false, // an exact file, not a prefix
		"/usr/bin/git":                                       false,
		"/home/b/.local/share/claude/versions/2.1.330":       false, // another home, not listed
	} {
		if got := IsAgent(prefixes, binary); got != want {
			t.Errorf("IsAgent(%q) = %v, want %v", binary, got, want)
		}
	}
}
