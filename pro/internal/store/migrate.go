package store

import (
	"context"
	"database/sql"
	"fmt"
)

// migrations are applied in order; migrations[i] brings the schema to
// version i+1. Never edit a released migration — append a new one.
var migrations = []string{
	// 1: plumbing (build step 1). Tables from docs/design.md "Store" that
	// sen status needs; processes, kernel_events, file_changes and
	// monitor_gaps arrive with kernel capture.
	`
CREATE TABLE sessions (
	id               INTEGER PRIMARY KEY,
	agent            TEXT NOT NULL,
	agent_session_id TEXT NOT NULL,
	repo_root        TEXT,
	cwd              TEXT,
	started_at       TEXT,
	ended_at         TEXT,
	UNIQUE (agent, agent_session_id)
);

CREATE TABLE prompts (
	id         INTEGER PRIMARY KEY,
	session_id INTEGER NOT NULL REFERENCES sessions(id),
	seq        INTEGER NOT NULL,
	text       TEXT NOT NULL,
	started_at TEXT NOT NULL,
	ended_at   TEXT,
	UNIQUE (session_id, seq)
);
CREATE INDEX prompts_started ON prompts(started_at);

-- Evidence: every agent log record verbatim, hash-chained.
CREATE TABLE raw_log_records (
	id          INTEGER PRIMARY KEY,
	session_id  INTEGER REFERENCES sessions(id),
	ts          TEXT,
	source_file TEXT NOT NULL,
	type        TEXT NOT NULL,
	unknown     INTEGER NOT NULL DEFAULT 0, -- 1 = unknown record type or unparsable line
	record      TEXT NOT NULL,              -- JSON as written by the agent
	prev_hash   TEXT NOT NULL,
	hash        TEXT NOT NULL
);
CREATE INDEX raw_log_records_ts ON raw_log_records(ts);

-- Normalized rows every view shows.
CREATE TABLE actions (
	id            INTEGER PRIMARY KEY,
	session_id    INTEGER REFERENCES sessions(id),
	prompt_id     INTEGER REFERENCES prompts(id),
	exec_id       TEXT,
	ts            TEXT NOT NULL,
	resource      TEXT NOT NULL,
	action        TEXT NOT NULL,
	path          TEXT,
	summary       TEXT,
	evidence      TEXT NOT NULL,            -- kernel | log | both
	raw_record_id INTEGER REFERENCES raw_log_records(id),
	tool_use_id   TEXT,                     -- links a log tool call to its result
	failed        INTEGER NOT NULL DEFAULT 0,
	lines_added   INTEGER NOT NULL DEFAULT 0,
	lines_removed INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX actions_ts ON actions(ts);
CREATE UNIQUE INDEX actions_tool_use ON actions(tool_use_id) WHERE tool_use_id IS NOT NULL;

CREATE TABLE alerts (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	action_id   INTEGER REFERENCES actions(id),
	ts          TEXT NOT NULL,
	severity    TEXT NOT NULL,
	rule        TEXT NOT NULL,
	status      TEXT NOT NULL DEFAULT 'open', -- open | reviewed
	reviewed_at TEXT
);

-- Ingester bookkeeping: how far each transcript file has been read, so a
-- restart resumes instead of re-ingesting.
CREATE TABLE ingest_files (
	path   TEXT PRIMARY KEY,
	offset INTEGER NOT NULL
);
`,
	// 2: one command execute per simple command (design.md "Counting
	// commands"): a Bash tool call becomes several actions, numbered by
	// part. Rows ingested before this keep part 0 (one per tool call).
	`
ALTER TABLE actions ADD COLUMN part INTEGER NOT NULL DEFAULT 0;
DROP INDEX actions_tool_use;
CREATE UNIQUE INDEX actions_tool_use ON actions(tool_use_id, part) WHERE tool_use_id IS NOT NULL;
CREATE INDEX actions_prompt ON actions(prompt_id);
`,
	// 3: health page. The agent's version as seen in its records, and a
	// partial index so counting unknown records doesn't scan the table.
	`
ALTER TABLE sessions ADD COLUMN agent_version TEXT;
CREATE INDEX raw_log_records_unknown ON raw_log_records(unknown) WHERE unknown = 1;
CREATE INDEX sessions_ended ON sessions(ended_at);
`,
	// 4: per-prompt values the lists sort and show, kept as columns instead
	// of derived on every read: the time of the prompt's last log record
	// (duration = this − started_at) and its count of actions on the system
	// (the systemAction rule in internal/query). Maintained by AppendRaw,
	// AddPrompt and AddAction; backfilled here.
	`
ALTER TABLE prompts ADD COLUMN last_activity_at TEXT;
ALTER TABLE prompts ADD COLUMN action_count INTEGER NOT NULL DEFAULT 0;
UPDATE prompts SET
	last_activity_at = COALESCE((SELECT MAX(r.ts) FROM raw_log_records r
		WHERE r.session_id = prompts.session_id AND r.ts >= prompts.started_at AND r.ts < COALESCE(prompts.ended_at, '9999')), prompts.started_at),
	action_count = (SELECT COUNT(*) FROM actions a WHERE a.prompt_id = prompts.id
		AND (a.resource IN ('file', 'dir', 'command', 'process', 'network', 'git', 'launch item') OR (a.resource = 'web' AND a.action = 'fetch')));
`,
	// 5: kernel evidence (docs/tetragon-integration.md). processes are the
	// agent's process tree as a collector saw it (Tetragon on Linux, eslogger
	// on macOS); kernel_events are what those processes did, verbatim and
	// hash-chained like raw_log_records; monitor_gaps are the times a
	// collector wasn't watching.
	`
CREATE TABLE processes (
	exec_id        TEXT PRIMARY KEY,                  -- unique per exec, from the collector
	collector      TEXT NOT NULL,                     -- tetragon | eslogger
	session_id     INTEGER REFERENCES sessions(id),   -- the agent session it belongs to, once attributed
	prompt_id      INTEGER REFERENCES prompts(id),
	pid            INTEGER NOT NULL,
	parent_exec_id TEXT,
	binary         TEXT NOT NULL,
	argv           TEXT,                              -- JSON array
	cwd            TEXT,
	uid            INTEGER,
	started_at     TEXT NOT NULL,
	exited_at      TEXT,
	exit_code      INTEGER
);
CREATE INDEX processes_session ON processes(session_id);
CREATE INDEX processes_parent ON processes(parent_exec_id);
CREATE INDEX processes_started ON processes(started_at);

CREATE TABLE kernel_events (
	id        INTEGER PRIMARY KEY,
	exec_id   TEXT,                                   -- the process that did it
	ts        TEXT NOT NULL,
	type      TEXT NOT NULL,                          -- exec | exit | file_create | file_write | file_unlink | file_rename | file_setmode | net_connect | kill | ...
	path      TEXT,
	path2     TEXT,                                   -- rename target
	payload   TEXT NOT NULL,                          -- the collector's record, verbatim JSON
	prev_hash TEXT NOT NULL,
	hash      TEXT NOT NULL
);
CREATE INDEX kernel_events_ts ON kernel_events(ts);
CREATE INDEX kernel_events_exec ON kernel_events(exec_id);

CREATE TABLE monitor_gaps (
	id         INTEGER PRIMARY KEY,
	collector  TEXT NOT NULL,
	started_at TEXT NOT NULL,
	ended_at   TEXT,                                  -- NULL while the gap is still open
	reason     TEXT NOT NULL
);
`,
	// 6: how sure the session of a process is. exact: the only session in that
	// directory active while the agent ran; ambiguous: several were, and the
	// one that became active first was taken. Children inherit their parent's.
	`
ALTER TABLE processes ADD COLUMN attribution TEXT;
`,
	// 7: evidence is immutable (docs/storage-design.md). The links between a
	// process and a session or prompt move out of processes into their own
	// table, so processes is only an index of exec and exit events and the
	// links can be dropped and recomputed. kernel_events and raw_log_records
	// reject UPDATE and DELETE; exits are appended to the kernel chain.
	`
CREATE TABLE process_attribution (
	exec_id     TEXT PRIMARY KEY,
	session_id  INTEGER NOT NULL REFERENCES sessions(id),
	prompt_id   INTEGER REFERENCES prompts(id),
	attribution TEXT                                  -- exact | ambiguous
);
CREATE INDEX process_attribution_session ON process_attribution(session_id);
INSERT INTO process_attribution (exec_id, session_id, prompt_id, attribution)
	SELECT exec_id, session_id, prompt_id, attribution FROM processes WHERE session_id IS NOT NULL;

CREATE TABLE processes_new (
	exec_id        TEXT PRIMARY KEY,
	collector      TEXT NOT NULL,
	pid            INTEGER NOT NULL,
	parent_exec_id TEXT,
	binary         TEXT NOT NULL,
	argv           TEXT,
	cwd            TEXT,
	uid            INTEGER,
	started_at     TEXT NOT NULL,
	exited_at      TEXT,
	exit_code      INTEGER
);
INSERT INTO processes_new (exec_id, collector, pid, parent_exec_id, binary, argv, cwd, uid, started_at, exited_at, exit_code)
	SELECT exec_id, collector, pid, parent_exec_id, binary, argv, cwd, uid, started_at, exited_at, exit_code FROM processes;
DROP TABLE processes;
ALTER TABLE processes_new RENAME TO processes;
CREATE INDEX processes_parent ON processes(parent_exec_id);
CREATE INDEX processes_started ON processes(started_at);

CREATE TRIGGER raw_log_records_no_update BEFORE UPDATE ON raw_log_records
	BEGIN SELECT RAISE(ABORT, 'raw_log_records is append-only'); END;
CREATE TRIGGER raw_log_records_no_delete BEFORE DELETE ON raw_log_records
	BEGIN SELECT RAISE(ABORT, 'raw_log_records is append-only'); END;
CREATE TRIGGER kernel_events_no_update BEFORE UPDATE ON kernel_events
	BEGIN SELECT RAISE(ABORT, 'kernel_events is append-only'); END;
CREATE TRIGGER kernel_events_no_delete BEFORE DELETE ON kernel_events
	BEGIN SELECT RAISE(ABORT, 'kernel_events is append-only'); END;
`,
	// 8: merging the log's commands with kernel execs (docs/tetragon-integration.md
	// "Merging the log's commands with kernel execs"). call_command is the whole
	// Bash command, kept on the first part of its tool call; result_ts is when the
	// call's result was logged; call_links says which wrapper shell ran a call and
	// whether the merge is done with it. At most one action per kernel exec.
	`
ALTER TABLE actions ADD COLUMN call_command TEXT;
ALTER TABLE actions ADD COLUMN result_ts TEXT;
CREATE TABLE call_links (
	tool_use_id   TEXT PRIMARY KEY,
	shell_exec_id TEXT,                                -- NULL until a shell is matched
	settled       INTEGER NOT NULL DEFAULT 0           -- 1 = no later kernel event can change it
);
CREATE UNIQUE INDEX actions_exec ON actions(exec_id) WHERE exec_id IS NOT NULL;
`,
	// 9: background commands belong to the agent process, not to a prompt.
	// root_exec_id is the agent process a process descends from; background is
	// the group key of a known background command ('' = checked, it is not one,
	// NULL = not checked yet). Both derive from the processes and can be rebuilt.
	`
ALTER TABLE process_attribution ADD COLUMN root_exec_id TEXT;
ALTER TABLE process_attribution ADD COLUMN background TEXT;
ALTER TABLE process_attribution ADD COLUMN background_rules INTEGER; -- the rules version that checked it
WITH RECURSIVE tree(exec_id, root) AS (
	SELECT a.exec_id, a.exec_id FROM process_attribution a JOIN processes p ON p.exec_id = a.exec_id
	WHERE NOT EXISTS (SELECT 1 FROM process_attribution b WHERE b.exec_id = p.parent_exec_id)
	UNION ALL
	SELECT p.exec_id, t.root FROM tree t
	JOIN processes p ON p.parent_exec_id = t.exec_id
	JOIN process_attribution a ON a.exec_id = p.exec_id
)
UPDATE process_attribution SET root_exec_id = (SELECT root FROM tree WHERE tree.exec_id = process_attribution.exec_id);
CREATE INDEX process_attribution_root ON process_attribution(root_exec_id, background);
`,
	// 10: the version of the call matching that settled a call. A newer
	// matcher looks again at calls an older one gave up on. Derived, rebuildable.
	`
ALTER TABLE call_links ADD COLUMN matcher INTEGER;
CREATE INDEX processes_pid ON processes(pid, parent_exec_id);
`,
	// 11: a logged file action (Read, Edit, Write) confirmed by a kernel event of
	// the agent process rather than by an exec. One event confirms one action.
	`
ALTER TABLE actions ADD COLUMN kernel_event_id INTEGER REFERENCES kernel_events(id);
CREATE UNIQUE INDEX actions_kernel_event ON actions(kernel_event_id) WHERE kernel_event_id IS NOT NULL;
CREATE INDEX call_links_shell ON call_links(shell_exec_id);
`,
	// 12: the capture level in force, one row each time sentientd starts or the
	// level changes (docs/capture-verbosity.md). Append-only, so "never recorded
	// at that level" can be told from "the kernel missed it".
	`
CREATE TABLE capture_levels (
	id     INTEGER PRIMARY KEY,
	ts     TEXT NOT NULL,
	level  TEXT NOT NULL,                             -- essential | extended | complete
	source TEXT NOT NULL                              -- flag | before-setting
);
CREATE TRIGGER capture_levels_no_update BEFORE UPDATE ON capture_levels
	BEGIN SELECT RAISE(ABORT, 'capture_levels is append-only'); END;
CREATE TRIGGER capture_levels_no_delete BEFORE DELETE ON capture_levels
	BEGIN SELECT RAISE(ABORT, 'capture_levels is append-only'); END;
`,
	// 13: when sentientd last saw a collector's kernel being watched, one row per
	// collector (docs/heartbeat.md). Monitoring state, not evidence: it is
	// updated in place, and at the next start the time between it and now is
	// recorded as a gap.
	`
CREATE TABLE heartbeat (
	collector TEXT PRIMARY KEY,
	seen_at   TEXT NOT NULL,
	clean     INTEGER NOT NULL DEFAULT 0                -- 1 once sentientd stopped on purpose
);
`,
	// 14: the alert-rule engine (docs/alert-rule-engine.md). An alert now knows its
	// session and prompt (a kernel fact has no action), how many facts it
	// groups, and the title and why it was raised with: an alert is a record,
	// so its words are stored rendered. alert_history is append-only: one row
	// each time an alert is raised, changes severity or stops matching.
	// alert_matches holds the other rules that matched the same act.
	// prompt_counts are the per-prompt tallies the count rules will use.
	// rule_cursor is how far the engine has read each source of facts.
	`
ALTER TABLE alerts ADD COLUMN session_id INTEGER REFERENCES sessions(id);
ALTER TABLE alerts ADD COLUMN prompt_id INTEGER REFERENCES prompts(id);
ALTER TABLE alerts ADD COLUMN kernel_event_id INTEGER REFERENCES kernel_events(id);
ALTER TABLE alerts ADD COLUMN last_event_id INTEGER;
ALTER TABLE alerts ADD COLUMN group_key TEXT;
ALTER TABLE alerts ADD COLUMN count INTEGER NOT NULL DEFAULT 1;
ALTER TABLE alerts ADD COLUMN fields TEXT;
ALTER TABLE alerts ADD COLUMN title TEXT;
ALTER TABLE alerts ADD COLUMN why TEXT;
ALTER TABLE alerts ADD COLUMN rules_version INTEGER;
CREATE UNIQUE INDEX alerts_group ON alerts(COALESCE(session_id, 0), COALESCE(prompt_id, 0), rule, group_key) WHERE group_key IS NOT NULL;
-- "the prompt in effect at this time" is asked for every kernel event the engine reads
CREATE INDEX prompts_session_started ON prompts(session_id, started_at, seq);

CREATE TABLE alert_matches (
	alert_id INTEGER NOT NULL REFERENCES alerts(id),
	rule     TEXT NOT NULL,
	severity TEXT NOT NULL,
	PRIMARY KEY (alert_id, rule)
);

CREATE TABLE alert_history (
	id            INTEGER PRIMARY KEY,
	alert_id      INTEGER NOT NULL REFERENCES alerts(id),
	ts            TEXT NOT NULL,
	rules_version INTEGER NOT NULL,
	rule          TEXT NOT NULL,
	severity      TEXT NOT NULL,
	reason        TEXT NOT NULL                           -- raised | severity changed | no longer matched
);
CREATE INDEX alert_history_alert ON alert_history(alert_id);
CREATE TRIGGER alert_history_no_update BEFORE UPDATE ON alert_history
	BEGIN SELECT RAISE(ABORT, 'alert_history is append-only'); END;
CREATE TRIGGER alert_history_no_delete BEFORE DELETE ON alert_history
	BEGIN SELECT RAISE(ABORT, 'alert_history is append-only'); END;

CREATE TABLE prompt_counts (
	prompt_id     INTEGER NOT NULL REFERENCES prompts(id),
	key           TEXT NOT NULL,                          -- delete, ...
	n             INTEGER NOT NULL,
	last_event_id INTEGER NOT NULL,
	PRIMARY KEY (prompt_id, key)
);

CREATE TABLE rule_cursor (
	source        TEXT PRIMARY KEY,                       -- kernel
	last_id       INTEGER NOT NULL,
	rules_version INTEGER NOT NULL
);
`,
	// 15: more runs of one logged command. A line the agent wrote once can run
	// many times (inside a loop or a shell function) and the kernel sees one
	// process per run, but a logged command pairs with one process. The other
	// runs are recorded here, against the action they repeat, so they are
	// explained and not left over as unreported commands.
	`
CREATE TABLE part_runs (
	exec_id   TEXT PRIMARY KEY REFERENCES processes(exec_id),
	action_id INTEGER NOT NULL REFERENCES actions(id)
);
CREATE INDEX part_runs_action ON part_runs(action_id);
`,
	// 16: time the agent says it spent working on a prompt. A prompt's start to
	// its last record includes every wait for the person (a question left
	// open over a weekend reads as 65 hours), so the agent's own count is
	// kept apart. NULL: the agent did not say. Filled from the log by
	// BackfillActive for prompts ingested before this column existed.
	`
ALTER TABLE prompts ADD COLUMN active_ms INTEGER;
`,
	// 17: the result of the last full hash-chain check (docs/integrity-check.md),
	// so Health can say "verified 20 minutes ago, before the restart" instead of
	// "not checked yet" for the minutes the first check of a run takes. One row,
	// rewritten in place after each full check: monitoring state, not evidence,
	// so it is outside both chains and has no triggers.
	`
CREATE TABLE integrity_state (
	id                  INTEGER PRIMARY KEY CHECK (id = 1),
	checked_at          TEXT NOT NULL,
	full_at             TEXT NOT NULL,
	records             INTEGER NOT NULL,
	bad_record_id       INTEGER NOT NULL DEFAULT 0,
	kernel_records      INTEGER NOT NULL DEFAULT 0,
	bad_kernel_event_id INTEGER NOT NULL DEFAULT 0
);
`,
	// 18: meta, sentient's own small facts about itself that should outlive a
	// restart (the sizes the Health page shows, for a start). Key and value, one
	// row per key, rewritten in place: monitoring state, not evidence, so it is
	// outside both chains and has no triggers. Keys are namespaced ("storage.").
	`
CREATE TABLE meta (
	key        TEXT PRIMARY KEY,
	value      TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`,
	// 19: the integrity result moves into meta (keys "integrity.*") and its own
	// table goes. A one-time copy of the row, if there is one.
	`
INSERT INTO meta (key, value, updated_at)
SELECT 'integrity.checked_at', checked_at, checked_at FROM integrity_state
UNION ALL SELECT 'integrity.full_at', full_at, checked_at FROM integrity_state
UNION ALL SELECT 'integrity.records', CAST(records AS TEXT), checked_at FROM integrity_state
UNION ALL SELECT 'integrity.bad_record_id', CAST(bad_record_id AS TEXT), checked_at FROM integrity_state
UNION ALL SELECT 'integrity.kernel_records', CAST(kernel_records AS TEXT), checked_at FROM integrity_state
UNION ALL SELECT 'integrity.bad_kernel_event_id', CAST(bad_kernel_event_id AS TEXT), checked_at FROM integrity_state;
DROP TABLE integrity_state;
`,
}

// SchemaVersion is the version the code expects.
func SchemaVersion() int { return len(migrations) }

// Migrate brings the schema up to date, one transaction per migration.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		return fmt.Errorf("create schema_version: %w", err)
	}
	cur, err := s.Version(ctx)
	if err != nil {
		return err
	}
	s.MigratedFrom = cur
	if cur > len(migrations) {
		return fmt.Errorf("database schema version %d is newer than this sentientd (%d)", cur, len(migrations))
	}
	for v := cur; v < len(migrations); v++ {
		if err := s.apply(ctx, v+1, migrations[v]); err != nil {
			return fmt.Errorf("migration %d: %w", v+1, err)
		}
	}
	return nil
}

func (s *Store) apply(ctx context.Context, version int, ddl string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, ddl); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM schema_version`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_version (version) VALUES (?)`, version); err != nil {
		return err
	}
	return tx.Commit()
}

// Version returns the current schema version (0 for a new database).
func (s *Store) Version(ctx context.Context) (int, error) {
	var v int
	err := s.DB.QueryRowContext(ctx, `SELECT version FROM schema_version`).Scan(&v)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read schema_version: %w", err)
	}
	return v, nil
}
