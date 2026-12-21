package query

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nosaka4i/sentient/pro/internal/dbtime"
)

// PromptRow is one row of PROMPTS (sen status, dashboard).
type PromptRow struct {
	ID        int64
	Text      string // full prompt text
	Started   time.Time
	Duration  time.Duration // start to the session's last activity within the prompt: includes every wait for the person
	Active    time.Duration // time the agent says it spent working; 0 when it does not say
	Running   bool
	Agent     string
	Repo      string // repo (or cwd) basename
	SessionID string // the agent's session id
	Actions   int64  // all actions linked to the prompt
	Flags     int64  // open alerts the prompt caused
}

// RunningWindow: a session's latest prompt counts as still running when
// the session had activity this recently. The log has no reliable
// "turn finished" marker across versions; kernel process state will
// replace this guess.
const RunningWindow = 5 * time.Minute

// RecentPrompts returns the total number of prompts started in [from, to)
// and the newest `limit` of them, newest first.
func RecentPrompts(ctx context.Context, db *sql.DB, from, to time.Time, limit int) (int64, []PromptRow, error) {
	f, t := dbtime.Format(from), dbtime.Format(to)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM prompts WHERE started_at >= ? AND started_at < ?`, f, t).Scan(&total); err != nil {
		return 0, nil, fmt.Errorf("prompt total: %w", err)
	}
	rows, err := loadPrompts(ctx, db, `p.started_at >= ? AND p.started_at < ?`, []any{f, t}, `p.started_at DESC, p.id DESC LIMIT ?`, limit, to)
	if err != nil {
		return 0, nil, err
	}
	return total, rows, nil
}

// promptSelect is the common SELECT for prompt rows (aliases p and s).
const promptSelect = `
SELECT p.id, p.session_id, p.text, p.started_at, p.ended_at, s.agent, COALESCE(s.repo_root, s.cwd, ''), s.agent_session_id
FROM prompts p JOIN sessions s ON s.id = p.session_id`

// loadPrompts returns the prompts matching where (with args), in the given
// order, with their derived fields filled in. orderLimit is an ORDER BY
// clause that may end in `LIMIT ?`, whose value is limit (pass 0 and no
// LIMIT for none). now bounds the activity window of running prompts.
func loadPrompts(ctx context.Context, db *sql.DB, where string, args []any, orderLimit string, limit int, now time.Time) ([]PromptRow, error) {
	if strings.Contains(orderLimit, "LIMIT ?") {
		args = append(append([]any(nil), args...), limit)
	}
	r, err := db.QueryContext(ctx, promptSelect+` WHERE `+where+` ORDER BY `+orderLimit, args...)
	if err != nil {
		return nil, fmt.Errorf("prompts: %w", err)
	}
	type raw struct {
		row     PromptRow
		session int64
		start   string
		end     sql.NullString
	}
	var raws []raw
	for r.Next() {
		var x raw
		var dir string
		if err := r.Scan(&x.row.ID, &x.session, &x.row.Text, &x.start, &x.end, &x.row.Agent, &dir, &x.row.SessionID); err != nil {
			r.Close()
			return nil, err
		}
		if dir != "" {
			x.row.Repo = filepath.Base(dir)
		}
		raws = append(raws, x)
	}
	r.Close()
	if err := r.Err(); err != nil {
		return nil, err
	}

	rows := make([]PromptRow, 0, len(raws))
	for _, x := range raws {
		p := x.row
		if err := finishPrompt(ctx, db, &p, x.start, x.end, now); err != nil {
			return nil, err
		}
		rows = append(rows, p)
	}
	return rows, nil
}

// openFlags counts a prompt's open alerts (alias p).
const openFlags = `(SELECT COUNT(*) FROM alerts al JOIN actions a ON a.id = al.action_id WHERE a.prompt_id = p.id AND al.status = 'open')`

// finishPrompt fills in what a prompt row shows beyond its text: its start,
// duration, running state, action count and flags. The first three come
// from columns the store keeps (prompts.last_activity_at, action_count), so
// this is one primary-key lookup. now decides whether a prompt that hasn't
// ended is still running.
func finishPrompt(ctx context.Context, db *sql.DB, p *PromptRow, start string, endAt sql.NullString, now time.Time) error {
	var err error
	if p.Started, err = dbtime.Parse(start); err != nil {
		return err
	}
	var last sql.NullString
	var active sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT p.last_activity_at, p.action_count, `+openFlags+`, p.active_ms FROM prompts p WHERE p.id = ?`, p.ID).
		Scan(&last, &p.Actions, &p.Flags, &active); err != nil {
		return fmt.Errorf("prompt counts: %w", err)
	}
	p.Active = activeFor(active)
	if last.Valid {
		lt, err := dbtime.Parse(last.String)
		if err != nil {
			return err
		}
		p.Duration = max(lt.Sub(p.Started), 0)
		p.Running = !endAt.Valid && now.Sub(lt) <= RunningWindow
	}
	return nil
}

// systemAction is the SQL condition (on actions alias a) for actions on
// the system, which a prompt's ACTIONS count (design.md "Counting
// commands"): file, dir, command, process, network, git, web fetch and
// launch item. Subagent starts and web searches (server-side) don't touch
// this machine and aren't counted.
const systemAction = `(a.resource IN ('file', 'dir', 'command', 'process', 'network', 'git', 'launch item')
	OR (a.resource = 'web' AND a.action = 'fetch'))`

var pastedRE = regexp.MustCompile(`(?s)<pasted_content[^>]*>(.*?)</pasted_content[^>]*>`)

// PromptLine reduces a prompt to what a table row shows: the number of
// pasted lines (Claude Code wraps pastes in <pasted_content>), and the
// first non-empty line of the rest with whitespace collapsed.
func PromptLine(text string) (pastedLines int, line string) {
	rest := pastedRE.ReplaceAllStringFunc(text, func(m string) string {
		body := strings.Trim(pastedRE.FindStringSubmatch(m)[1], "\n")
		if body != "" {
			pastedLines += strings.Count(body, "\n") + 1
		}
		return "\n"
	})
	for _, l := range strings.Split(rest, "\n") {
		if f := strings.Fields(l); len(f) > 0 {
			return pastedLines, strings.Join(f, " ")
		}
	}
	return pastedLines, ""
}

// Ellipsis shortens s to at most n runes, ending in "…" when cut.
func Ellipsis(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimRight(string(r[:n-1]), " ") + "…"
}

// activeFor turns the stored milliseconds of working time into a duration.
func activeFor(ms sql.NullInt64) time.Duration {
	if !ms.Valid || ms.Int64 <= 0 {
		return 0
	}
	return time.Duration(ms.Int64) * time.Millisecond
}

// ShortDuration formats a prompt's duration: `<1m`, `12m`, `1h 5m`.
func ShortDuration(d time.Duration) string {
	m := int(d / time.Minute)
	switch {
	case m < 1:
		return "<1m"
	case m < 60:
		return fmt.Sprintf("%dm", m)
	case m%60 == 0:
		return fmt.Sprintf("%dh", m/60)
	default:
		return fmt.Sprintf("%dh %dm", m/60, m%60)
	}
}

// ShortSession is the session id as shown in tables (first 4 characters).
func ShortSession(id string) string {
	if len(id) > 4 {
		return id[:4]
	}
	return id
}
