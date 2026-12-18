# Filling the gap when sentientd restarts (catch-up from Tetragon's JSON export)

**Status: proposed, not yet built.** Backlog `e1d1cfa` area; related `38e8dec` (heartbeat), `280e624` (what Tetragon holds).

## Context

When sentientd is down, Tetragon keeps running and the agent keeps working. sentientd records the downtime
as a gap ([heartbeat.md](heartbeat.md)) but the kernel events of those seconds are never stored, so the agent's
actions then show as not compared. Dev restarts alone produced 34 such gaps. Tetragon's gRPC `GetEvents`
(1.7.1) takes only allow and deny lists, aggregation and field filters: no "since", no replay.

The one thing Tetragon keeps after sending is the JSON export file (`export-filename`; on by default in the
release install; root-only, mode 600; rotated at 10 MB, 5 backups, compressed). Decision 2026-12-07: the export
may be on ([capture-without-pinning.md](capture-without-pinning.md)).

## What the file holds (checked 2026-12-07 on Tetragon 1.7.1)

One JSON object per line, the same message the gRPC stream carries: `{"process_kprobe": {...}, "node_name": ..., "time": "2026-12-07T01:46:54.32Z"}`,
with `process`, `parent`, `function_name`, `args` (`path_arg`, `file_arg`, ...) and `policy_name`. Process
`exec_id`s are the same base64 strings. So each line can be read with `protojson` into the gRPC response type
and handed to the existing Normalizer unchanged. (Sample: `.claudetmp/export-sample.json`.)

## The mechanism

1. **Marker (owner's idea, 2026-12-12).** One row, overwritten in place like the heartbeat, holds the time of
   the last Tetragon event sentientd handled. It is written in the same transaction as the events it covers, so
   after a crash it is never ahead of or behind what was stored (no duplicates, no 30 s margin). The time, not a
   file offset, is stored: a rotation renames and compresses the file. When the queue is empty the marker also
   advances to the last event handled whether kept or dropped, so a quiet agent does not leave it far behind.
   At startup the window is marker to now. (This replaces "gap start minus a margin".)
2. **Read.** Open the current export file, plus the newest rotated file(s) when the window starts before the
   current file's first event. sentientd runs as root and can read them. Lines older than the window are skipped.
3. **Feed.** Each event goes through the same Normalizer as live events, so only the agent's tree is kept and
   everything else is dropped before storage. Exec and exit events inside the window rebuild the process tree.
4. **Order.** Catch-up finishes before the live stream starts, so events are stored in order. A second read of
   the file after the stream connects covers the milliseconds between. Duplicates are dropped by the kernel
   event source key (`kernelSource` in `internal/store/kernel.go`; to confirm it rejects repeats).
5. **The gap.** If the file's first event is at or before the window start, the gap is marked filled and the
   Health tile and "not compared" marks stop counting it. Otherwise only the covered part is removed.
   Monitoring tables (`monitor_gaps`) are mutable; the evidence tables stay append-only.

## What it cannot fix

- Export off: nothing to read. `sen policy --check` already reports the setting; Health should say restart
  gaps cannot be filled while it is off.
- Tetragon itself down: nothing recorded those events.
- Loss inside Tetragon: the file misses the same events (see [canary.md](canary.md)).
- A long outage: the file rotates away. 5 files of 10 MB cover roughly 10 to 15 minutes at the rates measured.
- The Mac: Endpoint Security keeps no history that sentient knows of. Windows not looked at.

## Open questions

- Does `protojson` read every line (unknown fields, the `time` format)? Use `DiscardUnknown`.
- Duplicate handling: confirm the store rejects a repeated source key, or add one.
- Rotated files are gzip; Tetragon also renames its own log on rotation, which appears as a
  `security_path_rename` event by the tetragon process (dropped by the Normalizer, not an agent).
- Time of the first line of a file, to decide whether the window is covered, without reading all of it.
- Should the catch-up also run when only the collector reconnected (Tetragon restart does not fill; the
  stream's own gap), or only at sentientd start? Start only, to begin with.
