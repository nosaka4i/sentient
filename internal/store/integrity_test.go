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
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM integrity_state`).Scan(&n); err != nil || n != 1 {
		t.Errorf("rows = %d, %v; want 1", n, err)
	}
}
