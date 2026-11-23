// Package rules is the alert-rule engine (docs/alert-rule-engine.md): rules are
// data in an embedded YAML file, evaluated over the facts the kernel
// collector recorded, and the matches become alerts.
//
// A rule says "this kind of action in this kind of place". The places are
// zones, defined once in the file. A condition YAML cannot express is a named
// check, a small Go function the rule refers to by name.
package rules

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed rules.yaml
var defaultRules []byte

// Severities, lowest to highest.
const (
	Low    = "low"
	Medium = "medium"
	High   = "high"
)

var severityRank = map[string]int{Low: 1, Medium: 2, High: 3}

// The actions a rule can name.
var knownActions = []string{"read", "open", "create", "update", "delete", "rename", "execute"}

// Who made the change.
const (
	byAny            = "any"
	byNotAgentBinary = "not_agent_binary"
)

// File is the whole rules file.
type File struct {
	Version int        `yaml:"version"`
	Zones   []ZoneSpec `yaml:"zones"`
	Rules   []Rule     `yaml:"rules"`
}

// ZoneSpec is one zone: path patterns, and patterns inside them that do not count.
type ZoneSpec struct {
	Name   string   `yaml:"name"`
	Paths  []string `yaml:"paths"`
	Except []string `yaml:"except"`
}

// Rule is one rule.
type Rule struct {
	ID       string  `yaml:"id"`
	Kind     string  `yaml:"kind"` // match (the default); count, sequence and first_seen are reserved
	Severity string  `yaml:"severity"`
	Match    Matches `yaml:"match"`
	Title    string  `yaml:"title"`
	Why      string  `yaml:"why"`
	Group    string  `yaml:"group"` // prompt_rule (the default)
}

// Match is one set of conditions; all must hold.
type Match struct {
	Zone     string   `yaml:"zone"`
	Resource string   `yaml:"resource"` // file or command
	Action   []string `yaml:"action"`
	By       string   `yaml:"by"`    // any (the default) or not_agent_binary
	Check    string   `yaml:"check"` // a named Go check
	Title    string   `yaml:"title"` // overrides the rule's title when this one matched
	Why      string   `yaml:"why"`
}

// Matches is a rule's conditions: one set, or a list of sets of which any one
// is enough.
type Matches []Match

// UnmarshalYAML accepts a mapping (one set) or a sequence (any of several).
func (m *Matches) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.MappingNode:
		var one Match
		if err := n.Decode(&one); err != nil {
			return err
		}
		*m = Matches{one}
	case yaml.SequenceNode:
		var many []Match
		if err := n.Decode(&many); err != nil {
			return err
		}
		*m = many
	default:
		return fmt.Errorf("line %d: match must be a set of conditions or a list of them", n.Line)
	}
	return nil
}

// Load parses and checks the embedded rules.
func Load() (*File, error) { return Parse(defaultRules) }

// Parse parses and checks a rules file.
func Parse(b []byte) (*File, error) {
	var f File
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true) // a misspelled key is an error, not a rule that never matches
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("rules: %w", err)
	}
	if err := f.check(); err != nil {
		return nil, err
	}
	return &f, nil
}

func (f *File) check() error {
	if f.Version < 1 {
		return fmt.Errorf("rules: version must be 1 or more")
	}
	zones := map[string]bool{"inside_project": true, "outside_project": true}
	for _, z := range f.Zones {
		if z.Name == "" || len(z.Paths) == 0 {
			return fmt.Errorf("rules: zone %q needs a name and paths", z.Name)
		}
		if zones[z.Name] {
			return fmt.Errorf("rules: zone %q is defined twice", z.Name)
		}
		zones[z.Name] = true
	}
	ids := map[string]bool{}
	for i := range f.Rules {
		r := &f.Rules[i]
		if r.ID == "" || ids[r.ID] {
			return fmt.Errorf("rules: rule %q: the id is empty or used twice", r.ID)
		}
		ids[r.ID] = true
		if r.Kind == "" {
			r.Kind = "match"
		}
		if r.Kind != "match" {
			return fmt.Errorf("rules: rule %s: kind %q is not built yet (only match)", r.ID, r.Kind)
		}
		if severityRank[r.Severity] == 0 {
			return fmt.Errorf("rules: rule %s: severity %q is not low, medium or high", r.ID, r.Severity)
		}
		if r.Title == "" || r.Why == "" {
			return fmt.Errorf("rules: rule %s needs a title and a why", r.ID)
		}
		if r.Group == "" {
			r.Group = "prompt_rule"
		}
		if r.Group != "prompt_rule" {
			return fmt.Errorf("rules: rule %s: group %q is not built yet (only prompt_rule)", r.ID, r.Group)
		}
		if len(r.Match) == 0 {
			return fmt.Errorf("rules: rule %s has no match", r.ID)
		}
		for _, m := range r.Match {
			if m.Zone != "" && !zones[m.Zone] {
				return fmt.Errorf("rules: rule %s: unknown zone %q", r.ID, m.Zone)
			}
			if m.Resource != "" && m.Resource != "file" && m.Resource != "command" {
				return fmt.Errorf("rules: rule %s: unknown resource %q", r.ID, m.Resource)
			}
			for _, a := range m.Action {
				if !slices.Contains(knownActions, a) {
					return fmt.Errorf("rules: rule %s: unknown action %q", r.ID, a)
				}
			}
			if m.By != "" && m.By != byAny && m.By != byNotAgentBinary {
				return fmt.Errorf("rules: rule %s: unknown by %q", r.ID, m.By)
			}
			if m.Check != "" && checks[m.Check] == nil {
				return fmt.Errorf("rules: rule %s: unknown check %q", r.ID, m.Check)
			}
			if m.Zone == "" && len(m.Action) == 0 && m.Check == "" {
				return fmt.Errorf("rules: rule %s: a set of conditions that matches everything", r.ID)
			}
		}
	}
	return nil
}
