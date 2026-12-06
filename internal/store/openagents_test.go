package store

import (
	"context"
	"testing"
)

func TestOpenAgentsAreRootsWithNoExit(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	tx, _ := st.Begin(ctx)
	defer tx.Rollback()
	sid, _ := tx.UpsertSession(ctx, Session{Agent: "claude", AgentSessionID: "s", TS: "2026-10-17T09:00:00.000000000Z"})
	pid, _ := tx.AddPrompt(ctx, sid, "p", "2026-10-17T09:00:00.000000000Z")
	for _, p := range []Process{
		{ExecID: "gone", Collector: "tetragon", PID: 10, Binary: "/opt/claude", StartedAt: "2026-10-17T08:00:00.000000000Z"},
		{ExecID: "gone-sh", Collector: "tetragon", PID: 11, ParentExecID: "gone", Binary: "/bin/bash", StartedAt: "2026-10-17T08:30:00.000000000Z"},
		{ExecID: "gone-ls", Collector: "tetragon", PID: 12, ParentExecID: "gone-sh", Binary: "/bin/ls", StartedAt: "2026-10-17T08:45:00.000000000Z"},
		{ExecID: "quiet", Collector: "tetragon", PID: 20, Binary: "/opt/claude", StartedAt: "2026-10-17T07:00:00.000000000Z"},
		{ExecID: "done", Collector: "tetragon", PID: 30, Binary: "/opt/claude", StartedAt: "2026-10-17T06:00:00.000000000Z"},
	} {
		if err := tx.AddProcess(ctx, p); err != nil {
			t.Fatal(err)
		}
		if err := tx.AttributeProcess(ctx, p.ExecID, sid, pid); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.ExitProcess(ctx, "done", "2026-10-17T06:10:00.000000000Z", 0); err != nil {
		t.Fatal(err)
	}

	open, err := tx.OpenAgents(ctx)
	if err != nil || len(open) != 2 { // not "done" (it exited), not the shell or ls (not agents)
		t.Fatalf("OpenAgents = %+v, %v", open, err)
	}
	by := map[string]OpenAgent{}
	for _, a := range open {
		by[a.ExecID] = a
	}
	if by["gone"].LastSeen != "2026-10-17T08:45:00.000000000Z" || by["gone"].PID != 10 {
		t.Errorf("an agent's last sign of life is the start of the last command it ran: %+v", by["gone"])
	}
	if by["quiet"].LastSeen != by["quiet"].StartedAt {
		t.Errorf("an agent that ran nothing was last seen when it started: %+v", by["quiet"])
	}

	// ending it records the time, leaves a process that already has an exit alone, and invents no event
	if err := tx.EndProcess(ctx, "gone", "2026-10-17T08:45:00.000000000Z"); err != nil {
		t.Fatal(err)
	}
	if err := tx.EndProcess(ctx, "done", "2030-01-01T00:00:00.000000000Z"); err != nil {
		t.Fatal(err)
	}
	var ended, doneEnded string
	tx.tx.QueryRowContext(ctx, `SELECT exited_at FROM processes WHERE exec_id = 'gone'`).Scan(&ended)
	tx.tx.QueryRowContext(ctx, `SELECT exited_at FROM processes WHERE exec_id = 'done'`).Scan(&doneEnded)
	if ended != "2026-10-17T08:45:00.000000000Z" || doneEnded != "2026-10-17T06:10:00.000000000Z" {
		t.Errorf("gone ended %q, done ended %q", ended, doneEnded)
	}
	var events int
	tx.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM kernel_events WHERE exec_id = 'gone'`).Scan(&events)
	if events != 0 {
		t.Errorf("%d kernel events invented for a process whose exit was not seen", events)
	}
	if open, _ := tx.OpenAgents(ctx); len(open) != 1 || open[0].ExecID != "quiet" {
		t.Errorf("after ending one: %+v", open)
	}
}

func TestOpenAgentsReportStoreErrors(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	tx, _ := st.Begin(ctx)
	defer tx.Rollback()
	tx.tx.ExecContext(ctx, `DROP TABLE process_attribution`)
	if _, err := tx.OpenAgents(ctx); err == nil {
		t.Error("OpenAgents")
	}
	tx.tx.ExecContext(ctx, `DROP TABLE processes`)
	if err := tx.EndProcess(ctx, "x", "t"); err == nil {
		t.Error("EndProcess")
	}
}
