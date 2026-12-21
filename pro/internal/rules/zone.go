package rules

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/nosaka4i/sentient/pro/internal/paths"
)

// Zones classifies a path: the first named zone it falls in, else
// inside_project or outside_project.
type Zones struct {
	list []zone
}

type zone struct {
	name   string
	paths  []*regexp.Regexp
	except []*regexp.Regexp
}

// NewZones compiles the zone specs. `~` stands for each of homes.
func NewZones(specs []ZoneSpec, homes []string) (*Zones, error) {
	z := &Zones{}
	for _, s := range specs {
		c := zone{name: s.Name}
		var err error
		if c.paths, err = compile(s.Paths, homes); err != nil {
			return nil, fmt.Errorf("zone %s: %w", s.Name, err)
		}
		if c.except, err = compile(s.Except, homes); err != nil {
			return nil, fmt.Errorf("zone %s: %w", s.Name, err)
		}
		z.list = append(z.list, c)
	}
	return z, nil
}

func compile(patterns, homes []string) ([]*regexp.Regexp, error) {
	var out []*regexp.Regexp
	for _, p := range patterns {
		var expanded []string
		if rest, ok := strings.CutPrefix(p, "~"); ok {
			for _, h := range homes {
				expanded = append(expanded, strings.TrimSuffix(h, "/")+rest)
			}
		} else {
			expanded = []string{p}
		}
		for _, e := range expanded {
			re, err := glob(e)
			if err != nil {
				return nil, err
			}
			out = append(out, re)
		}
	}
	return out, nil
}

// glob compiles a path pattern: `**` is any depth, `*` and `?` stay inside one
// folder, and a trailing `/**` also matches the folder itself.
func glob(p string) (*regexp.Regexp, error) {
	all := strings.HasSuffix(p, "/**")
	p = strings.TrimSuffix(p, "/**")
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case c == '*' && i+1 < len(p) && p[i+1] == '*':
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	if all {
		b.WriteString("(/.*)?")
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

func anyMatch(res []*regexp.Regexp, p string) bool {
	for _, re := range res {
		if re.MatchString(p) {
			return true
		}
	}
	return false
}

// Named is the first named zone a path is in, "" if none. Every spelling of
// the path is tried (/tmp/x and /private/tmp/x).
func (z *Zones) Named(path string) string {
	if path == "" {
		return ""
	}
	for _, p := range paths.Spellings(path) {
		for _, c := range z.list {
			if anyMatch(c.paths, p) && !anyMatch(c.except, p) {
				return c.name
			}
		}
	}
	return ""
}

// Classify is the zone of a fact's path (for a rename, the source or the
// destination: the more specific of the two).
func (z *Zones) Classify(f Fact) string {
	if n := z.Named(f.Path); n != "" {
		return n
	}
	if n := z.Named(f.Path2); n != "" {
		return n
	}
	if f.Repo != "" && paths.Under(f.Repo, f.Path) {
		return "inside_project"
	}
	return "outside_project"
}
