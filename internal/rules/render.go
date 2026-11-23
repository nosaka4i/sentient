package rules

import (
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// maxValue caps one placeholder's text so a long command line cannot make a title unreadable.
const maxValue = 120

// values are the placeholders of a fact: {path} {file} {dir} {process} {cmd}
// {argv} {repo}. See docs/rules.md.
func values(f Fact) map[string]string {
	process := filepath.Base(f.Binary)
	file := filepath.Base(f.Path)
	return map[string]string{
		"path":    clip(f.Path),
		"file":    clip(file),
		"dir":     clip(filepath.Dir(f.Path)),
		"process": clip(process),
		"cmd":     clip(process),
		"argv":    clip(strings.Join(f.Argv, " ")),
		"repo":    clip(f.Repo),
	}
}

func clip(s string) string {
	if len(s) <= maxValue {
		return s
	}
	cut := maxValue
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

// Render fills the {placeholders} of a title or why. A placeholder it does not
// know is left as written, so a typo in a rule shows rather than vanishes.
func Render(tpl string, v map[string]string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(tpl, '{')
		if i < 0 {
			b.WriteString(tpl)
			return b.String()
		}
		j := strings.IndexByte(tpl[i:], '}')
		if j < 0 {
			b.WriteString(tpl)
			return b.String()
		}
		b.WriteString(tpl[:i])
		name := tpl[i+1 : i+j]
		if val, ok := v[name]; ok {
			b.WriteString(val)
		} else {
			b.WriteString(tpl[i : i+j+1])
		}
		tpl = tpl[i+j+1:]
	}
}
