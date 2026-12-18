package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// IntegrityState is the result of the last full hash-chain check, kept so the
// next start can show it while its own first check runs. It is monitoring
// state, not evidence: one row, rewritten in place (docs/integrity-check.md).
type IntegrityState struct {
	CheckedAt        string // dbtime form
	FullAt           string
	Records          int64 // agent log records the check covered
	BadRecordID      int64 // first bad agent log record; 0 = intact
	KernelRecords    int64
	BadKernelEventID int64 // first bad kernel event; 0 = intact
}

// IntegrityState returns the saved result; ok is false when there is none (no
// full check has finished yet).
func (s *Store) IntegrityState(ctx context.Context) (st IntegrityState, ok bool, err error) {
	err = s.DB.QueryRowContext(ctx, `
SELECT checked_at, full_at, records, bad_record_id, kernel_records, bad_kernel_event_id FROM integrity_state WHERE id = 1`).
		Scan(&st.CheckedAt, &st.FullAt, &st.Records, &st.BadRecordID, &st.KernelRecords, &st.BadKernelEventID)
	if errors.Is(err, sql.ErrNoRows) {
		return IntegrityState{}, false, nil
	}
	if err != nil {
		return IntegrityState{}, false, fmt.Errorf("read integrity state: %w", err)
	}
	return st, true, nil
}

// SetIntegrityState saves the result of a check, replacing the previous one.
func (s *Store) SetIntegrityState(ctx context.Context, st IntegrityState) error {
	_, err := s.DB.ExecContext(ctx, `
INSERT INTO integrity_state (id, checked_at, full_at, records, bad_record_id, kernel_records, bad_kernel_event_id)
VALUES (1, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET checked_at = excluded.checked_at, full_at = excluded.full_at, records = excluded.records,
	bad_record_id = excluded.bad_record_id, kernel_records = excluded.kernel_records, bad_kernel_event_id = excluded.bad_kernel_event_id`,
		st.CheckedAt, st.FullAt, st.Records, st.BadRecordID, st.KernelRecords, st.BadKernelEventID)
	if err != nil {
		return fmt.Errorf("write integrity state: %w", err)
	}
	return nil
}
