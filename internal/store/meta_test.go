package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestMetaKeepsOneRowPerKeyAndReadsByPrefix(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if got, err := st.MetaPrefix(ctx, "storage."); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v, %v", got, err)
	}
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	if err := st.SetMeta(ctx, map[string]string{"storage.kernel_event_bytes": "659", "storage.agent_log_bytes": "341", "other.x": "1"}, at); err != nil {
		t.Fatal(err)
	}
	got, err := st.MetaPrefix(ctx, "storage.")
	if err != nil || len(got) != 2 || got["storage.kernel_event_bytes"] != "659" || got["storage.agent_log_bytes"] != "341" {
		t.Fatalf("by prefix: %v, %v", got, err)
	}

	// a second save replaces the value and keeps one row per key
	if err := st.SetMeta(ctx, map[string]string{"storage.kernel_event_bytes": "700"}, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, _ = st.MetaPrefix(ctx, "storage.")
	if got["storage.kernel_event_bytes"] != "700" || got["storage.agent_log_bytes"] != "341" {
		t.Errorf("rewrite: %v", got)
	}
	var n int
	var upd string
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM meta`).Scan(&n); err != nil || n != 3 {
		t.Errorf("rows = %d, %v; want 3", n, err)
	}
	if err := st.DB.QueryRow(`SELECT updated_at FROM meta WHERE key = 'storage.kernel_event_bytes'`).Scan(&upd); err != nil || upd != "2026-12-18T10:00:00.000000000Z" {
		t.Errorf("updated_at = %q, %v", upd, err)
	}
}
