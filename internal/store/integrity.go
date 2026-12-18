package store

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// IntegrityState is the result of the last full hash-chain check, kept so the
// next start can show it while its own first check runs. It is monitoring
// state, not evidence: it lives in meta under "integrity." and is rewritten in
// place (docs/integrity-check.md).
type IntegrityState struct {
	CheckedAt        string // dbtime form
	FullAt           string
	Records          int64 // agent log records the check covered
	BadRecordID      int64 // first bad agent log record; 0 = intact
	KernelRecords    int64
	BadKernelEventID int64 // first bad kernel event; 0 = intact
}

const integrityPrefix = "integrity."

// IntegrityState returns the saved result; ok is false when there is none (no
// full check has finished yet).
func (s *Store) IntegrityState(ctx context.Context) (st IntegrityState, ok bool, err error) {
	kv, err := s.MetaPrefix(ctx, integrityPrefix)
	if err != nil {
		return IntegrityState{}, false, fmt.Errorf("read integrity state: %w", err)
	}
	if kv[integrityPrefix+"checked_at"] == "" {
		return IntegrityState{}, false, nil
	}
	st.CheckedAt, st.FullAt = kv[integrityPrefix+"checked_at"], kv[integrityPrefix+"full_at"]
	for key, into := range map[string]*int64{
		"records": &st.Records, "bad_record_id": &st.BadRecordID,
		"kernel_records": &st.KernelRecords, "bad_kernel_event_id": &st.BadKernelEventID,
	} {
		if *into, err = strconv.ParseInt(kv[integrityPrefix+key], 10, 64); err != nil {
			return IntegrityState{}, false, fmt.Errorf("read integrity state: %s: %w", key, err)
		}
	}
	return st, true, nil
}

// SetIntegrityState saves the result of a check, replacing the previous one.
func (s *Store) SetIntegrityState(ctx context.Context, st IntegrityState) error {
	i := func(n int64) string { return strconv.FormatInt(n, 10) }
	err := s.SetMeta(ctx, map[string]string{
		integrityPrefix + "checked_at":          st.CheckedAt,
		integrityPrefix + "full_at":             st.FullAt,
		integrityPrefix + "records":             i(st.Records),
		integrityPrefix + "bad_record_id":       i(st.BadRecordID),
		integrityPrefix + "kernel_records":      i(st.KernelRecords),
		integrityPrefix + "bad_kernel_event_id": i(st.BadKernelEventID),
	}, time.Now())
	if err != nil {
		return fmt.Errorf("write integrity state: %w", err)
	}
	return nil
}
