package rules

import (
	"strings"
	"testing"

	"github.com/nosaka4i/sentient/pro/internal/store"
)

func TestCredentialCommand(t *testing.T) {
	cmd := func(binary string, argv ...string) Fact {
		return Fact{Resource: "command", Action: "execute", Binary: binary, Argv: argv}
	}
	for _, c := range []struct {
		name string
		f    Fact
		want bool
	}{
		{"another service", cmd("/usr/bin/security", "find-generic-password", "-s", "my-bank"), true},
		{"internet password", cmd("/usr/bin/security", "find-internet-password", "-s", "x"), true},
		{"no service named", cmd("/usr/bin/security", "find-generic-password", "-w"), true},
		{"claude login", cmd("/usr/bin/security", "find-generic-password", "-a", "u", "-w", "-s", "Claude Code-credentials"), false},
		{"claude", cmd("/usr/bin/security", "find-generic-password", "-s", "Claude Code"), false},
		{"gh github", cmd("/usr/bin/security", "find-generic-password", "-s", "gh:github.com"), false},
		{"dash s last, no value", cmd("/usr/bin/security", "find-generic-password", "-s"), true},
		{"security, other subcommand", cmd("/usr/bin/security", "list-keychains"), false},
		{"security, no args", cmd("/usr/bin/security"), false},
		{"gh auth token (own start-up lookup)", cmd("/usr/bin/gh", "auth", "token"), false},
		{"gh auth token for a host", cmd("/usr/bin/gh", "auth", "token", "--hostname", "x"), true},
		{"gh other", cmd("/usr/bin/gh", "pr", "list", "a"), false},
		{"not a command", Fact{Resource: "file", Binary: "/usr/bin/security", Argv: []string{"find-generic-password"}}, false},
		{"another program", cmd("/bin/ls", "find-generic-password"), false},
	} {
		if got := credentialCommand(c.f); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRender(t *testing.T) {
	f := Fact{Path: "/home/u/.bashrc", Binary: "/usr/bin/sed", Argv: []string{"-i", "s/a/b/", ".bashrc"}, Repo: "/w"}
	v := values(f)
	for tpl, want := range map[string]string{
		"Agent edited {file} ({process})": "Agent edited .bashrc (sed)",
		"{path} in {dir}":                 "/home/u/.bashrc in /home/u",
		"{cmd} {argv}":                    "sed -i s/a/b/ .bashrc",
		"in {repo}":                       "in /w",
		"{nope} stays":                    "{nope} stays",
		"open { brace":                    "open { brace",
		"no placeholders":                 "no placeholders",
	} {
		if got := Render(tpl, v); got != want {
			t.Errorf("Render(%q) = %q, want %q", tpl, got, want)
		}
	}
}

func TestLongValuesAreClippedOnARuneBoundary(t *testing.T) {
	long := strings.Repeat("é", 200) // two bytes each
	got := clip(long)
	if len(got) > maxValue+len("…") || !strings.HasSuffix(got, "…") {
		t.Errorf("clip = %d bytes", len(got))
	}
	for _, r := range got {
		if r == '�' {
			t.Fatal("clipped in the middle of a character")
		}
	}
	if clip("short") != "short" {
		t.Error("short text changed")
	}
}

func TestFromKernel(t *testing.T) {
	agent := func(b string) bool { return b == "/opt/claude" }
	for _, c := range []struct {
		typ, action, resource string
		ok                    bool
	}{
		{"file_create", "create", "file", true},
		{"file_write", "update", "file", true},
		{"file_unlink", "delete", "file", true},
		{"file_rename", "rename", "file", true},
		{"file_open", "open", "file", true},
		{"exec", "execute", "command", true},
		{"net_connect", "", "", false},
		{"exit", "", "", false},
	} {
		f, ok := FromKernel(store.KernelFact{Type: c.typ, Path: "/p", Binary: "/opt/claude", Argv: `["-x"]`, SessionID: 3}, agent)
		if ok != c.ok || f.Action != c.action || (ok && f.Resource != c.resource) {
			t.Errorf("%s: %+v ok=%v", c.typ, f, ok)
		}
		if ok && (!f.AgentBinary || !f.Attributed() || len(f.Argv) != 1) {
			t.Errorf("%s: %+v", c.typ, f)
		}
	}
	f, _ := FromKernel(store.KernelFact{Type: "exec", Binary: "/bin/ls", Argv: `not json`}, nil)
	if f.Path != "/bin/ls" || f.AgentBinary || f.Attributed() || f.Argv != nil {
		t.Errorf("exec with no agent check and bad argv: %+v", f)
	}
}
