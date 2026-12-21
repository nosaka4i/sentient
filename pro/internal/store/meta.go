package store

import (
	"context"
	"fmt"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/dbtime"
)

// Meta is sentient's own small facts about itself that outlive a restart: the
// sizes Health shows, last-run times, counters. Keys are namespaced
// ("storage.kernel_event_bytes"). It is monitoring state, not evidence: rewritten
// in place, outside both hash chains. Evidence never goes here.

// MetaPrefix returns every key that starts with prefix, with its value (an empty
// map when there are none).
func (s *Store) MetaPrefix(ctx context.Context, prefix string) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT key, value FROM meta WHERE substr(key, 1, ?) = ?`, len(prefix), prefix)
	if err != nil {
		return nil, fmt.Errorf("read meta: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("read meta: %w", err)
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetMeta saves the given keys together, replacing what each held.
func (s *Store) SetMeta(ctx context.Context, kv map[string]string, now time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("write meta: %w", err)
	}
	defer tx.Rollback()
	at := dbtime.Format(now)
	for k, v := range kv {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO meta (key, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, k, v, at); err != nil {
			return fmt.Errorf("write meta %q: %w", k, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("write meta: %w", err)
	}
	return nil
}
