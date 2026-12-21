package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestIntegrityStateIsOneRowRewrittenInPlace(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, ok, err := st.IntegrityState(ctx); ok || err != nil {
		t.Fatalf("before any check: ok = %v, err = %v", ok, err)
	}
	first := IntegrityState{CheckedAt: "2026-12-18T03:00:00.000000000Z", FullAt: "2026-12-18T03:00:00.000000000Z", Records: 200000, KernelRecords: 1200000}
	if err := st.SetIntegrityState(ctx, first); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := st.IntegrityState(ctx); !ok || err != nil || got != first {
		t.Fatalf("round trip = %+v, %v, %v", got, ok, err)
	}

	second := IntegrityState{CheckedAt: "2026-12-18T04:00:00.000000000Z", FullAt: "2026-12-18T03:30:00.000000000Z", Records: 5, BadRecordID: 2, KernelRecords: 6, BadKernelEventID: 3}
	if err := st.SetIntegrityState(ctx, second); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := st.IntegrityState(ctx); got != second {
		t.Errorf("rewrite = %+v, want %+v", got, second)
	}
	var n int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM meta WHERE key LIKE 'integrity.%'`).Scan(&n); err != nil || n != 6 {
		t.Errorf("rows = %d, %v; want 6, one per field", n, err)
	}

	// a value that is not a number is an error, not a zero
	st.DB.Exec(`UPDATE meta SET value = 'x' WHERE key = 'integrity.records'`)
	if _, ok, err := st.IntegrityState(ctx); ok || err == nil {
		t.Errorf("garbage count: ok = %v, err = %v", ok, err)
	}
}

// Migration 19 moves the row of the old integrity_state table into meta and drops it.
func TestMigration19MovesTheIntegrityResultIntoMeta(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// the database as version 18 left it: the old table, with a result in it
	st.DB.Exec(`DELETE FROM meta`)
	if _, err := st.DB.ExecContext(ctx, migrations[16]); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO integrity_state VALUES (1, '2026-12-18T04:00:00.000000000Z', '2026-12-18T03:30:00.000000000Z', 5, 2, 6, 3)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, migrations[18]); err != nil {
		t.Fatalf("migration 19: %v", err)
	}
	want := IntegrityState{CheckedAt: "2026-12-18T04:00:00.000000000Z", FullAt: "2026-12-18T03:30:00.000000000Z", Records: 5, BadRecordID: 2, KernelRecords: 6, BadKernelEventID: 3}
	if got, ok, err := st.IntegrityState(ctx); !ok || err != nil || got != want {
		t.Errorf("after: %+v, %v, %v", got, ok, err)
	}
	if err := st.DB.QueryRow(`SELECT 1 FROM integrity_state`).Scan(new(int)); err == nil {
		t.Error("integrity_state still exists")
	}

	// with no result saved there is nothing to copy
	st.DB.Exec(`DELETE FROM meta`)
	st.DB.Exec(migrations[16])
	if _, err := st.DB.ExecContext(ctx, migrations[18]); err != nil {
		t.Fatalf("migration 19 on an empty table: %v", err)
	}
	if _, ok, _ := st.IntegrityState(ctx); ok {
		t.Error("a result appeared from nothing")
	}
}
