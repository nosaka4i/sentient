package claudecode

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// two prompts; the agent reports how long it worked on each turn
const activeLog = `{"type":"user","sessionId":"s","timestamp":"2026-10-17T09:00:00Z","origin":{"kind":"human"},"message":{"role":"user","content":"first"}}
{"type":"system","subtype":"turn_duration","durationMs":90000,"sessionId":"s","timestamp":"2026-10-17T09:02:00Z"}
{"type":"system","subtype":"turn_duration","durationMs":30000,"sessionId":"s","timestamp":"2026-10-17T09:03:00Z"}
{"type":"system","subtype":"informational","sessionId":"s","timestamp":"2026-10-17T09:03:01Z"}
{"type":"user","sessionId":"s","timestamp":"2026-10-20T09:00:00Z","origin":{"kind":"human"},"message":{"role":"user","content":"second, days later"}}
`

func writeActiveLog(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "-p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "s.jsonl"), []byte(activeLog), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func activeMs(t *testing.T, in *Ingester, seq int) (ms int64, set bool) {
	t.Helper()
	var v *int64
	if err := in.st.DB.QueryRow(`SELECT active_ms FROM prompts WHERE seq = ?`, seq).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v == nil {
		return 0, false
	}
	return *v, true
}

func TestTurnDurationsAreCreditedToThePromptThatWasRunning(t *testing.T) {
	ctx := context.Background()
	in := New(openStore(t), Config{Homes: []string{writeActiveLog(t)}})
	if err := in.ScanOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if ms, ok := activeMs(t, in, 1); !ok || ms != 120000 {
		t.Errorf("first prompt active = %d %v, want 120000 (two turns)", ms, ok)
	}
	if _, ok := activeMs(t, in, 2); ok {
		t.Error("a prompt with no turn_duration should stay unreported, not 0")
	}
}

func TestTurnMillisIgnoresOtherRecords(t *testing.T) {
	for name, r := range map[string]record{
		"user":      {Type: "user", DurationMs: 5},
		"other sys": {Type: "system", Subtype: "informational", DurationMs: 5},
		"zero":      {Type: "system", Subtype: "turn_duration"},
	} {
		if _, ok := r.turnMillis(); ok {
			t.Errorf("%s counted", name)
		}
	}
	r := record{Type: "system", Subtype: "turn_duration", DurationMs: 5}
	if ms, ok := r.turnMillis(); !ok || ms != 5 {
		t.Errorf("turn_duration = %d %v", ms, ok)
	}
}

// Prompts stored before the column existed are filled from the stored records,
// once; and not again.
func TestEarlierPromptsAreBackfilledOnce(t *testing.T) {
	ctx := context.Background()
	in := New(openStore(t), Config{Homes: []string{writeActiveLog(t)}})
	if err := in.ScanOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := in.st.DB.Exec(`UPDATE prompts SET active_ms = NULL`); err != nil { // as the migration left them
		t.Fatal(err)
	}
	if err := in.backfillActive(ctx); err != nil {
		t.Fatal(err)
	}
	if ms, ok := activeMs(t, in, 1); !ok || ms != 120000 {
		t.Fatalf("backfilled = %d %v, want 120000", ms, ok)
	}
	if err := in.backfillActive(ctx); err != nil { // already done: must not add again
		t.Fatal(err)
	}
	if ms, _ := activeMs(t, in, 1); ms != 120000 {
		t.Errorf("backfill ran twice: %d", ms)
	}
}

func TestBackfillWithNothingToDo(t *testing.T) {
	in := New(openStore(t), Config{})
	if err := in.backfillActive(context.Background()); err != nil {
		t.Error(err)
	}
}
