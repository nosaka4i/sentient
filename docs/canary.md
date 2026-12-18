# Capture check (the canary)

**Status: built (2026-12-07), not yet seen on a live Tetragon:** `internal/collector/tetragon/canary.go`,
`Status.SetSilent`, the Health warning "Kernel capture not working", flag `sentientd --canary-every`.
Backlog item `e1d1cfa` (lost events), the failure it guards against is `41e4d6a` (stale policy).

## Context

On 2026-12-06 the installed Tetragon policy was four weeks stale. Tetragon stayed connected, exec and exit
events kept arriving, and no file, network or write event had been recorded since 2026-11-10. Nothing
said so. Events lost inside Tetragon (ring buffer overflow in a burst) are equally silent.

## The mechanism

Every minute (`--canary-every`), sentientd opens a file of its own in `/tmp` (`.sentient-canary-<pid>-<n>`,
removed right after) and waits up to 10 s for Tetragon's `security_file_open` event for that exact path.
`Collector.stream` hands every event to `Canary.Observe` before the Normalizer drops anything, so sentientd's
own event is seen even though sentientd is not an agent.

- Event arrives: capture works. An open canary gap is closed and the warning clears.
- No event: a gap is opened from the last good probe, reason "Tetragon is not reporting file opens ...", and
  `Status.SetSilent` makes the Health page show a critical "Kernel capture not working".
- The first probe runs 5 s after the collector starts, so a stale policy shows within seconds of a restart.
- No probe while the collector is not connected (that outage has its own gap), and none when the file
  cannot be written (says nothing about Tetragon; logged once).

It depends on the policy reporting opens under `/tmp` (`sharedPlaces` in the policy package).

## What it does not do

It says capture is alive, not that nothing was lost. A short burst that drops a few events while the probe's
own event gets through is not seen. Counting those needs Tetragon's metrics endpoint (off today); to be
checked against 1.7.1 and added as a second piece under `e1d1cfa`.

## Why not the alternatives

- **Tetragon logs:** the least reliable signal; the 2026-12-06 journal search showed nothing either way.
- **Metrics only:** exact for loss, but blind to a missing policy unless every hook's count is known, and
  needs a Tetragon setting.
- **Probing at 10 s:** six times the noise for little gain; a minute bounds the blind spot well.
