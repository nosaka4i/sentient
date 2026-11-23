package rules

import "testing"

func testZones(t *testing.T) *Zones {
	t.Helper()
	f, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	z, err := NewZones(f.Zones, []string{"/home/u", "/Users/m/"})
	if err != nil {
		t.Fatal(err)
	}
	return z
}

func TestGlob(t *testing.T) {
	for _, c := range []struct {
		pat, path string
		want      bool
	}{
		{"/a/**", "/a/b/c", true},
		{"/a/**", "/a", true}, // a trailing /** includes the folder itself
		{"/a/**", "/ab", false},
		{"/a/*", "/a/b", true},
		{"/a/*", "/a/b/c", false},
		{"/a/id_*", "/a/id_rsa", true},
		{"/a/id_*", "/a/id_rsa.pub", true},
		{"/a/?", "/a/x", true},
		{"/a/?", "/a/xy", false},
		{"/a/x.y", "/a/xzy", false}, // a dot is a dot
		{"/a/**/z", "/a/b/c/z", true},
	} {
		re, err := glob(c.pat)
		if err != nil {
			t.Fatal(err)
		}
		if got := re.MatchString(c.path); got != c.want {
			t.Errorf("glob(%q) on %q = %v, want %v", c.pat, c.path, got, c.want)
		}
	}
}

func TestZones(t *testing.T) {
	z := testZones(t)
	for _, c := range []struct {
		path, repo, want string
	}{
		{"/home/u/.bashrc", "", "startup"},
		{"/Users/m/.zshrc", "", "startup"}, // a home with a trailing slash
		{"/home/u/.ssh/id_rsa", "", "secrets"},
		{"/home/u/.ssh/id_rsa.pub", "", "outside_project"}, // a public key is not secret
		{"/home/u/.ssh/id_rsa.pub", "/home/u/p", "outside_project"},
		{"/etc/shadow", "", "secrets"}, // secrets come before system
		{"/etc/passwd", "", "system"},
		{"/usr/lib/x", "", "system"},
		{"/usr/local/bin/x", "", "outside_project"},
		{"/Library/LaunchAgents/a.plist", "", "outside_project"},
		{"/home/u/.claude/projects/p/s.jsonl", "", "agent_log"},
		{"/home/u/.claude/CLAUDE.md", "", "outside_project"},
		{"/tmp/x", "", "scratch"},
		{"/private/tmp/x", "", "scratch"},
		{"/home/u/p/a.go", "/home/u/p", "inside_project"},
		{"/home/u/p/.env", "", "outside_project"},
		{"/home/u/other/a.go", "/home/u/p", "outside_project"},
		{"", "/home/u/p", "outside_project"},
	} {
		if got := z.Classify(Fact{Path: c.path, Repo: c.repo}); got != c.want {
			t.Errorf("Classify(%q, repo %q) = %q, want %q", c.path, c.repo, got, c.want)
		}
	}
}

func TestZoneOfARenameIsTheMoreSpecificEnd(t *testing.T) {
	z := testZones(t)
	// sed -i writes a temp file and renames it over the startup file
	f := Fact{Path: "/home/u/sedAbc123", Path2: "/home/u/.bashrc"}
	if got := z.Classify(f); got != "startup" {
		t.Errorf("zone = %q", got)
	}
	if got := z.Named("/home/u/nothing"); got != "" {
		t.Errorf("Named = %q", got)
	}
}

func TestTildeWithNoHomes(t *testing.T) {
	f, _ := Load()
	z, err := NewZones(f.Zones, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := z.Named("/home/u/.bashrc"); got != "" {
		t.Errorf("with no home a ~ pattern matches nothing, got %q", got)
	}
	if got := z.Named("/etc/passwd"); got != "system" {
		t.Errorf("absolute patterns still work, got %q", got)
	}
}
