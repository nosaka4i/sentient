package claudecode

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nosaka4i/sentient/pro/internal/store"
)

// backfillActive credits prompts ingested before prompts.active_ms existed
// with the working time the agent reported, from the records already stored.
// It runs while no prompt has any, so a start after it has finished does
// nothing; records not yet ingested are credited as they are read.
func (in *Ingester) backfillActive(ctx context.Context) error {
	var done bool
	if err := in.st.Read.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM prompts WHERE active_ms IS NOT NULL)`).Scan(&done); err != nil {
		return fmt.Errorf("active time: %w", err)
	}
	if done {
		return nil
	}
	type turn struct {
		session int64
		ts      string
		ms      int64
	}
	var turns []turn
	rows, err := in.st.Read.QueryContext(ctx, `SELECT session_id, ts, record FROM raw_log_records WHERE type = 'system' AND session_id IS NOT NULL AND ts IS NOT NULL ORDER BY id`)
	if err != nil {
		return fmt.Errorf("active time: %w", err)
	}
	for rows.Next() {
		var (
			sid int64
			ts  string
			raw any
		)
		if err := rows.Scan(&sid, &ts, &raw); err != nil {
			rows.Close()
			return fmt.Errorf("active time: %w", err)
		}
		text, err := store.DecodeRecord(raw)
		if err != nil {
			continue
		}
		var rec record
		if json.Unmarshal([]byte(text), &rec) != nil {
			continue
		}
		if ms, ok := rec.turnMillis(); ok {
			turns = append(turns, turn{sid, ts, ms})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("active time: %w", err)
	}
	rows.Close()
	if len(turns) == 0 {
		return nil
	}
	tx, err := in.st.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range turns {
		if err := tx.AddActive(ctx, t.session, t.ts, t.ms); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	in.log.Info("worked out how long the agent spent on earlier prompts", "turns", len(turns))
	return nil
}
