# Kernel capture without pinning the policy to the agent's binary

**Status: built (2026-12-06), not yet confirmed on a live Tetragon:** `internal/collector/tetragon/policy`
(`sentient.yaml.tmpl`, `RenderWith`, `Check`) and `sen policy`. Replaces the exact-path policy and the
stopgap `sen policy --any-version`, which is removed. The new file must be loaded as a runtime policy under another
name first, because Tetragon refuses a policy it dislikes and a refused policy stops the service. Backlog item `41e4d6a`.

Decided while building, not by the owner, and easy to change: file opens are reported under the home
directories, `/tmp`, `/etc/shadow`, `/etc/sudoers`, `/etc/ssh/` (the places `rules.yaml` cares about);
`/proc` opens are no longer reported (the old policy kept `/proc/<pid>/environ` and `mem`).

## Context

Claude Code updates every few days. The Tetragon policy sentient generates limits every
hook to the agent's binaries with `matchBinaries` + `followChildren`, as exact file paths
(Tetragon 1.7.1 cannot follow children from a prefix match). Each update adds a new
`.../claude/versions/<n>` file that the policy does not list, so every hook matches nothing.
Nothing reports an error.

It happened on 2026-12-06: the installed policy (written 2026-11-02) listed versions
2.1.307 to 2.1.316, the agent was 2.1.330, and no file, network or write event had arrived
since 2026-11-10. Only exec and exit, which are not filtered by binary, kept coming. The
owner's requirement, stated firmly: **no step may be needed when any agent ships a new
version** (Claude, Codex or another).

## The mechanism

Drop `matchBinaries` from the hooks. The kernel reports file opens, creates, deletes,
renames, connections and kills for every process (in practice, with path filters that cut
the volume, see below). Deciding which processes belong to an agent moves to user space,
where it is already done:

- `internal/collector/tetragon/normalize.go` `Normalizer.see` keeps a process only if its
  binary is an agent (`isAgent`, which matches the prefixes from `policy.AgentPrefixes`,
  including the whole `.../claude/versions/` folder) or its parent was kept.
- `Handle` drops a kprobe event whose process was not kept (`!n.kept[id]`).

So user space needs no change for Claude: it already recognises any version by prefix. The
policy becomes static. It is written once, and an agent update touches nothing.

A side effect that helps: with no `followChildren` there is no rule that only processes
started after the policy loaded get followed. The children of an agent that was already
running when Tetragon restarted are covered too (today `sen policy --check` warns that
their files and connections are not recorded).

## Measured

A runtime policy on `security_file_open` for regular files under the home directory, minus
the caches (Go build, pip, npm, nvm, Go modules), with no binary filter, gave 176 events in
60 s (about 3 a second) and 229 in 60 s while a build was running (about 4 a second). The
agent's tree alone averaged about 8 a second on the build-heavy day 2026-10-29, with bursts
of 220 a second.

A second run on 2026-12-06 loaded every hook sentient uses, with no binary filter at all (a
runtime policy; file opens still limited to the home directory), and captured everything for 60 s:
1,131 events (about 19 a second), and Tetragon logged no lost events in that window. By hook:

| Hook | Events in 60 s |
|---|---|
| `sys_tgkill` | 954 (84%) |
| `security_file_open` | 129 |
| `sys_kill` | 20 |
| `security_path_chmod` | 4 |
| `security_path_mknod` | 3 |
| `security_path_mkdir`, `security_path_rmdir` | 2 each |
| `tcp_connect`, unlink, rename | 0 |

The tgkill events are the Go runtime preempting its own threads (SIGURG): 774 came from
sentientd itself and 176 from Tetragon. Every Go program (a `go build`, `go test`) does the
same, so this noise already reaches sentient through the agent's tree today. It can be cut in
the kernel by leaving out signal 23 on both kill hooks, which would remove about 84% of this
sample. Not measured: a heavy build or a busy network host (this was a normal minute; the
file-open test with a build running gave 229 in 60 s).

## Decision on the JSON export (owner, 2026-12-07)

The export may be on or off. The file is root-only (mode 600) and rotated (10 MB x 5), and it holds nothing the
gRPC socket does not already offer live; it only adds retention. `sen policy --check` reports the state and no
longer flags it. Open question 6 above and its "turn the export off" step are superseded. The reason to turn it
on is catching up the seconds sentientd is down (not built); see backlog `e1d1cfa`.

## Decision on automation (owner, 2026-12-07)

Rejected: sentientd loading or rewriting Tetragon policies itself when a new agent version appears. Sentient
reads from Tetragon and does not change its configuration. Rerunning `sen policy` and restarting Tetragon per
release is also out (Claude releases every other day or so). Option 2 stays; its exposure (every process's
file, network and kill events reach Tetragon's gRPC stream, and its JSON export when on) is reduced, not
removed: see backlog `280e624`. Network events carry the destination IP and port, not URLs.

## Why not the alternatives

- **Keep the exact-path policy and warn when it is stale.** The warning exists
  (`sen policy --check`); it only makes the chore visible. Rejected: the requirement is no chore.
- **A second policy that matches the versions folder by prefix** (the shipped stopgap).
  Tested on the Linux box: it records the agent's own file events for any version. But
  Tetragon cannot follow children from a prefix, so the files its commands touch still need
  the exact-path policy and a rerun after every update, and it only knows Claude. Also,
  one policy holding a prefix match in every hook was refused by Tetragon 1.7.1
  (`string_prefix_map_8: key too big for map`), which is why that policy holds only five hooks.
  To be removed when this lands.
- **sentientd loads an updated policy into Tetragon itself when a new version appears.**
  No volume cost, but sentientd would change Tetragon's configuration, against the rule that
  sentient only prints steps; it was not chosen. A runtime-loaded policy also does not
  follow the children of processes that already exist.
- **A regex on the binary.** `matchBinaries` has none (In, NotIn, Prefix, NotPrefix,
  Postfix, NotPostfix). The regex filters (`binary_regex`, `ancestor_binary_regex`) run on the
  event stream after the kernel, so they cannot make a hook fire.

## Open questions

1. **Scope of the file-open hook.** The measurement covered `/home/ubuntu/` only. Agents also
   touch `/tmp` (their shell snapshots) and system paths. Options: no path scope with the
   existing noise exclusions, or an allow list (home, `/tmp`, `/etc`, `/var`). Wider scope
   raises the volume.
2. **The other hooks are unmeasured.** Creates, deletes, renames, chmod, `tcp_connect` and
   the two kill syscalls would report for every process on the machine. Connects and kills may be
   frequent on a busy host. Measure all hooks together before choosing.
3. **Feedback.** sentientd's own database writes and reads produce file events. The
   Normalizer drops them (sentientd is not an agent), but they still cross the gRPC stream;
   they could be excluded in the kernel by path if they are a large share.
4. **Buffer loss.** A burst (a large build) can overflow Tetragon's ring buffer, and events
   are lost without a sign. Related to `e1d1cfa` (detect events lost inside Tetragon).
5. **Other agents.** The kernel side is agent-blind after this. Recognising another agent
   (Codex, an npm-installed Claude that runs as `node`) is the user-space list in
   `policy.AgentPrefixes`, or recognition from the agent's log; see
   [multi-agent-support.md](multi-agent-support.md).
6. **Privacy.** sentientd (root) would receive file opens of every user and process on the
   machine and discard what is not an agent's. Nothing but the agent tree is stored *by
   sentient*. **Tetragon's own JSON export is a second copy that sentient does not control.**
   On the dev box it is on (`/etc/tetragon/tetragon.conf.d/export-filename` =
   `/var/log/tetragon/tetragon.log`, rotated and compressed, root-only, about 8 MB now). It
   already holds the exec and exit of every process; with no binary filter it would hold the
   file opens, writes and connections of every process too. The doc for this change must tell
   the user to turn the export off (empty `export-filename`; sentient reads gRPC, not the
   file; see [tetragon-integration.md](tetragon-integration.md)). It is a Tetragon setting
   that sentient prints a step for and never changes, and `sen policy --check` could warn
   when the export is on.
7. **Existing installs: no migration (decided by the owner, 2026-12-06: nobody else uses
   sentient yet).** `sen policy --check` has no line for the old pinned policy or the
   `sentient-any-version.yaml` stopgap. The owner's own box replaces them by hand: install the
   static policy and delete the second file.

## Related

`41e4d6a` (this), `e1d1cfa` (lost events), `eb58603` (tool-run detection, the same fragility
in user space), [capture-verbosity.md](capture-verbosity.md) (the noise list).
