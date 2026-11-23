package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// The queries the alert-rule engine runs (docs/alert-rule-engine.md): kernel
// events with the process and attribution they belong to, the engine's
// cursor, and raising, updating and recording alerts.

// KernelFact is a kernel event with what the engine needs to judge it.
type KernelFact struct {
	EventID    int64
	TS         string
	Type       string // exec, file_create, file_write, file_unlink, file_rename, file_open, ...
	Path       string
	Path2      string // rename target
	ExecID     string
	Binary     string // the process's executable
	Argv       string // JSON array, without the program name
	SessionID  int64  // 0: the process is not attributed to a session (yet)
	PromptID   int64  // the prompt in effect at the event's time; 0 if none
	Repo       string // the session's repo root
	RootBinary string // the executable of the agent process the process belongs to
}

// KernelFacts returns up to limit kernel events after afterID, oldest first.
func (t *Tx) KernelFacts(ctx context.Context, afterID int64, limit int) ([]KernelFact, error) {
	rows, err := t.tx.QueryContext(ctx, `
SELECT e.id, e.ts, e.type, COALESCE(e.path, ''), COALESCE(e.path2, ''), COALESCE(e.exec_id, ''),
       COALESCE(p.binary, ''), COALESCE(p.argv, '[]'),
       COALESCE(a.session_id, 0),
       COALESCE((SELECT pr.id FROM prompts pr WHERE pr.session_id = a.session_id AND pr.started_at <= e.ts
                 ORDER BY pr.started_at DESC, pr.seq DESC LIMIT 1), 0),
       COALESCE(s.repo_root, ''),
       COALESCE(rp.binary, '')
FROM kernel_events e
LEFT JOIN processes p ON p.exec_id = e.exec_id
LEFT JOIN process_attribution a ON a.exec_id = e.exec_id
LEFT JOIN sessions s ON s.id = a.session_id
LEFT JOIN processes rp ON rp.exec_id = a.root_exec_id
WHERE e.id > ? ORDER BY e.id LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("kernel facts: %w", err)
	}
	defer rows.Close()
	var out []KernelFact
	for rows.Next() {
		var f KernelFact
		if err := rows.Scan(&f.EventID, &f.TS, &f.Type, &f.Path, &f.Path2, &f.ExecID, &f.Binary, &f.Argv,
			&f.SessionID, &f.PromptID, &f.Repo, &f.RootBinary); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// RuleCursor returns how far the engine has read a source and the rules
// version it read under; ok is false when it has not started on that source.
func (t *Tx) RuleCursor(ctx context.Context, source string) (lastID int64, version int, ok bool, err error) {
	err = t.tx.QueryRowContext(ctx, `SELECT last_id, rules_version FROM rule_cursor WHERE source = ?`, source).Scan(&lastID, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, fmt.Errorf("rule cursor: %w", err)
	}
	return lastID, version, true, nil
}

// SetRuleCursor records how far the engine has read a source.
func (t *Tx) SetRuleCursor(ctx context.Context, source string, lastID int64, version int) error {
	_, err := t.tx.ExecContext(ctx, `
INSERT INTO rule_cursor (source, last_id, rules_version) VALUES (?, ?, ?)
ON CONFLICT(source) DO UPDATE SET last_id = excluded.last_id, rules_version = excluded.rules_version`,
		source, lastID, version)
	if err != nil {
		return fmt.Errorf("set rule cursor: %w", err)
	}
	return nil
}

// AlertIn is one fact's match of one rule, to be raised or added to an alert.
type AlertIn struct {
	TS, Severity, Rule string
	GroupKey           string // never empty: it is the alert's identity beside session, prompt and rule
	SessionID          int64  // 0: none
	PromptID           int64  // 0: none
	EventID            int64  // the kernel event
	Fields, Title, Why string // JSON of the placeholders, and the rendered words
	RulesVersion       int
	Now                string // when the engine judged it, for the history
}

// Alert outcomes, for the engine's log and tests.
const (
	AlertRaised   = "raised"
	AlertCounted  = "counted"
	AlertChanged  = "severity changed"
	AlertReplayed = "unchanged"
)

var severityRank = map[string]int{"low": 1, "medium": 2, "high": 3}

// RaiseAlert raises the alert for a match, or updates the one already there for
// the same session, prompt, rule and group. A fact newer than the last one
// counted adds to the alert's count; one already counted (the engine is
// reading everything again after a rules change) does not. A changed severity
// is written to alert_history, and an upgrade of a reviewed alert opens it again.
func (t *Tx) RaiseAlert(ctx context.Context, a AlertIn) (id int64, outcome string, err error) {
	var (
		sev        string
		lastEvent  sql.NullInt64
		version    sql.NullInt64
		status     string
		existingID int64
	)
	err = t.tx.QueryRowContext(ctx, `
SELECT id, severity, last_event_id, rules_version, status FROM alerts
WHERE COALESCE(session_id, 0) = ? AND COALESCE(prompt_id, 0) = ? AND rule = ? AND group_key = ?`,
		a.SessionID, a.PromptID, a.Rule, a.GroupKey).Scan(&existingID, &sev, &lastEvent, &version, &status)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := t.tx.ExecContext(ctx, `
INSERT INTO alerts (ts, severity, rule, status, session_id, prompt_id, kernel_event_id, last_event_id,
                    group_key, count, fields, title, why, rules_version)
VALUES (?, ?, ?, 'open', NULLIF(?, 0), NULLIF(?, 0), ?, ?, ?, 1, ?, ?, ?, ?)`,
			a.TS, a.Severity, a.Rule, a.SessionID, a.PromptID, a.EventID, a.EventID,
			a.GroupKey, a.Fields, a.Title, a.Why, a.RulesVersion)
		if err != nil {
			return 0, "", fmt.Errorf("raise alert: %w", err)
		}
		id, err = res.LastInsertId()
		if err != nil {
			return 0, "", err
		}
		return id, AlertRaised, t.addHistory(ctx, id, a.Now, a.RulesVersion, a.Rule, a.Severity, "raised")
	}
	if err != nil {
		return 0, "", fmt.Errorf("find alert: %w", err)
	}

	id, outcome = existingID, AlertReplayed
	if int64(a.EventID) > lastEvent.Int64 {
		if _, err := t.tx.ExecContext(ctx, `UPDATE alerts SET count = count + 1, last_event_id = ?, fields = ? WHERE id = ?`,
			a.EventID, a.Fields, id); err != nil {
			return 0, "", fmt.Errorf("count alert: %w", err)
		}
		outcome = AlertCounted
	}
	if sev != a.Severity {
		reopen := ""
		if severityRank[a.Severity] > severityRank[sev] && status == "reviewed" {
			reopen = `, status = 'open', reviewed_at = NULL` // never seen at this severity
		}
		if _, err := t.tx.ExecContext(ctx, `UPDATE alerts SET severity = ?, title = ?, why = ?, rules_version = ?`+reopen+` WHERE id = ?`,
			a.Severity, a.Title, a.Why, a.RulesVersion, id); err != nil {
			return 0, "", fmt.Errorf("change alert: %w", err)
		}
		return id, AlertChanged, t.addHistory(ctx, id, a.Now, a.RulesVersion, a.Rule, a.Severity, "severity changed")
	}
	if !version.Valid || int(version.Int64) != a.RulesVersion {
		if _, err := t.tx.ExecContext(ctx, `UPDATE alerts SET rules_version = ? WHERE id = ?`, a.RulesVersion, id); err != nil {
			return 0, "", fmt.Errorf("update alert version: %w", err)
		}
	}
	return id, outcome, nil
}

func (t *Tx) addHistory(ctx context.Context, alertID int64, now string, version int, rule, severity, reason string) error {
	_, err := t.tx.ExecContext(ctx, `
INSERT INTO alert_history (alert_id, ts, rules_version, rule, severity, reason) VALUES (?, ?, ?, ?, ?, ?)`,
		alertID, now, version, rule, severity, reason)
	if err != nil {
		return fmt.Errorf("alert history: %w", err)
	}
	return nil
}

// AddAlertMatch records another rule that matched the same act as the alert.
func (t *Tx) AddAlertMatch(ctx context.Context, alertID int64, rule, severity string) error {
	_, err := t.tx.ExecContext(ctx, `INSERT OR IGNORE INTO alert_matches (alert_id, rule, severity) VALUES (?, ?, ?)`,
		alertID, rule, severity)
	if err != nil {
		return fmt.Errorf("alert match: %w", err)
	}
	return nil
}

// MarkUnmatched records, once per rules version, that an alert raised under an
// older version was not matched again when everything was read again. The
// alert stays as it was: the agent still did the thing. It returns how many.
// Call it only when the engine has read all the way to the end.
func (t *Tx) MarkUnmatched(ctx context.Context, version int, now string) (int64, error) {
	res, err := t.tx.ExecContext(ctx, `
INSERT INTO alert_history (alert_id, ts, rules_version, rule, severity, reason)
SELECT a.id, ?, ?, a.rule, a.severity, 'no longer matched' FROM alerts a
WHERE a.rules_version IS NOT NULL AND a.rules_version < ?
  AND NOT EXISTS (SELECT 1 FROM alert_history h WHERE h.alert_id = a.id AND h.reason = 'no longer matched' AND h.rules_version = ?)`,
		now, version, version, version)
	if err != nil {
		return 0, fmt.Errorf("mark unmatched: %w", err)
	}
	return res.RowsAffected()
}

// CountPrompt adds one to a prompt's tally for key, for a fact newer than the
// last one counted (so reading everything again does not count twice).
func (t *Tx) CountPrompt(ctx context.Context, promptID int64, key string, eventID int64) error {
	_, err := t.tx.ExecContext(ctx, `
INSERT INTO prompt_counts (prompt_id, key, n, last_event_id) VALUES (?, ?, 1, ?)
ON CONFLICT(prompt_id, key) DO UPDATE SET n = n + 1, last_event_id = excluded.last_event_id
WHERE excluded.last_event_id > prompt_counts.last_event_id`, promptID, key, eventID)
	if err != nil {
		return fmt.Errorf("count prompt: %w", err)
	}
	return nil
}
