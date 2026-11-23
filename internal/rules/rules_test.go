package rules

import (
	"strings"
	"testing"
)

func TestEmbeddedRulesLoad(t *testing.T) {
	f, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if f.Version < 1 || len(f.Rules) == 0 || len(f.Zones) == 0 {
		t.Fatalf("%+v", f)
	}
	for _, r := range f.Rules {
		if r.Kind != "match" || r.Group != "prompt_rule" {
			t.Errorf("rule %s: kind %q group %q", r.ID, r.Kind, r.Group)
		}
	}
	// the zones compile for real homes
	if _, err := NewZones(f.Zones, []string{"/home/u", "/Users/m"}); err != nil {
		t.Fatal(err)
	}
}

func TestParseRejectsBadRules(t *testing.T) {
	const zone = "zones:\n  - name: z\n    paths: [\"/z/**\"]\n"
	rule := func(body string) string {
		return "version: 1\n" + zone + "rules:\n  - id: r\n    severity: high\n    title: t\n    why: w\n" + body
	}
	for name, c := range map[string]struct{ src, want string }{
		"no version":         {"zones: []\nrules: []\n", "version"},
		"misspelled key":     {rule("    mtach: {zone: z}\n"), "mtach"},
		"unknown zone":       {rule("    match: {zone: nope}\n"), "unknown zone"},
		"unknown action":     {rule("    match: {zone: z, action: [explode]}\n"), "unknown action"},
		"unknown resource":   {rule("    match: {zone: z, resource: socket}\n"), "unknown resource"},
		"unknown by":         {rule("    match: {zone: z, by: nobody}\n"), "unknown by"},
		"unknown check":      {rule("    match: {check: nope}\n"), "unknown check"},
		"matches everything": {rule("    match: {resource: file}\n"), "matches everything"},
		"no match":           {rule(""), "no match"},
		"count not built":    {rule("    kind: count\n    match: {zone: z}\n"), "not built"},
		"group not built":    {rule("    group: day\n    match: {zone: z}\n"), "not built"},
		"bad severity":       {strings.Replace(rule("    match: {zone: z}\n"), "high", "loud", 1), "severity"},
		"duplicate id":       {rule("    match: {zone: z}\n") + "  - id: r\n    severity: low\n    title: t\n    why: w\n    match: {zone: z}\n", "twice"},
		"match is a string":  {rule("    match: z\n"), "match must be"},
		"zone twice":         {"version: 1\nzones:\n  - {name: z, paths: [a]}\n  - {name: z, paths: [b]}\nrules: []\n", "twice"},
		"reserved zone":      {"version: 1\nzones:\n  - {name: inside_project, paths: [a]}\nrules: []\n", "twice"},
		"zone without paths": {"version: 1\nzones:\n  - {name: z}\nrules: []\n", "needs a name and paths"},
		"no title":           {"version: 1\n" + zone + "rules:\n  - {id: r, severity: low, match: {zone: z}}\n", "title"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(c.src))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
}

func TestMatchIsOneSetOrAListOfSets(t *testing.T) {
	f, err := Parse([]byte(`
version: 1
zones:
  - {name: z, paths: ["/z/**"]}
rules:
  - {id: one, severity: low, title: t, why: w, match: {zone: z}}
  - id: many
    severity: low
    title: t
    why: w
    match:
      - {zone: z}
      - {check: credential_command}
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rules[0].Match) != 1 || len(f.Rules[1].Match) != 2 {
		t.Fatalf("%+v", f.Rules)
	}
}
