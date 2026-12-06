package store

import (
	"context"
	"fmt"
)

// OpenAgent is an agent process the store has no exit for.
type OpenAgent struct {
	ExecID    string
	PID       int64
	StartedAt string
	// LastSeen is the latest start among the processes it ran (its commands),
	// or its own start when it ran none: the last time anything showed it alive.
	LastSeen string
}

// OpenAgents lists the agent processes (the roots of attributed processes) with
// no exit recorded: either still running, or gone while nothing was watching.
func (t *Tx) OpenAgents(ctx context.Context) ([]OpenAgent, error) {
	rows, err := t.tx.QueryContext(ctx, `
SELECT p.exec_id, p.pid, p.started_at,
       COALESCE((SELECT MAX(c.started_at) FROM process_attribution a JOIN processes c ON c.exec_id = a.exec_id
                 WHERE a.root_exec_id = p.exec_id), p.started_at)
FROM processes p
WHERE p.exited_at IS NULL AND p.exec_id IN (SELECT root_exec_id FROM process_attribution WHERE root_exec_id IS NOT NULL)`)
	if err != nil {
		return nil, fmt.Errorf("open agents: %w", err)
	}
	defer rows.Close()
	var out []OpenAgent
	for rows.Next() {
		var a OpenAgent
		if err := rows.Scan(&a.ExecID, &a.PID, &a.StartedAt, &a.LastSeen); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// EndProcess records that a process ended at `at`, when the kernel's exit event
// for it was never seen (so there is no exit code, and no event is invented).
// A process that already has an exit is left as it is.
func (t *Tx) EndProcess(ctx context.Context, execID, at string) error {
	if _, err := t.tx.ExecContext(ctx, `UPDATE processes SET exited_at = ? WHERE exec_id = ? AND exited_at IS NULL`, at, execID); err != nil {
		return fmt.Errorf("end process: %w", err)
	}
	return nil
}
