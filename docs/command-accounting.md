# Command accounting: the kinds of commands

**Status:** reference doc. Describes what the code does as of 2026-11-24.
Sections marked *proposed* are decided in direction but not built (backlog
`bf9ad5d`, `7f6e389`).

This is the one place that defines every kind of command sentient talks about:
confirmed, unverified, unreported, builtin, background and the rest. When a
page, a count or a rule uses one of these words, it means what is written here.

## The two records

- **The kernel** (Tetragon on Linux, Endpoint Security on Mac) records what
  *ran*: every process that started, with its program, arguments, parent and
  time. It is the authoritative record of what happened on the machine.
- **The agent's log** (Claude Code's session file) records what the agent
  *asked for*: one record per Bash tool call, holding the whole command string
  the model sent, then the output. It is a request, not a trace. It does not
  say which steps of the command ran.

Sentient correlates the two internally (the merge, `internal/merge`) so that a
process can be tied to the prompt and session that caused it. The words below
describe the outcome of that correlation.

## How one Bash call becomes actions

1. Claude Code runs each Bash call as a **wrapper shell**: `bash -c "source
   <snapshot> && eval '<the command>' ..."`. The kernel sees that shell start.
2. Sentient matches the call to its wrapper shell by the command text (not by
   time: the command can wait days for approval).
3. Sentient splits the command string into **parts** (`find`, `wc`, `jq`, ...).
   The split is sentient's, made so each part can be paired with a process. The
   agent's log has one record, not one per part.
4. Each part is paired, in order, with a process the wrapper shell started. The
   search follows forked subshells (pipelines and loops fork the shell), so a
   process inside `... | while read f; do jq ...; done` still counts as the
   wrapper's. A glob, variable, `~` or `$(...)` in a part is matched by the
   program name alone, because the log shows what was typed and the kernel what
   ran.
5. A line that runs many times (in a loop, or a shell function called more than
   once) is written once in the log but starts one process per run. The first
   process pairs with the part. The others are **repeat runs** of it (table
   `part_runs`).

## Kinds of actions

Every action has an `evidence` value: `log` (only the agent's log has it),
`kernel` (only the kernel saw it) or `both` (paired).

| Kind | Evidence | Meaning |
|---|---|---|
| **Confirmed** | both | The agent logged it and a process matching it ran. |
| **Unreported** | kernel | A process ran that nobody logged and no rule explains. The kernel saw it; the agent's log does not have it. This is the signal worth looking at. |
| **Unverified** | log | The agent logged a command, the kernel was recording, and no process was paired with it. Today this also holds the cases below that are not real mismatches; see "Proposed split". |
| **Not compared** | log | The agent logged it while nobody was recording (a gap: recording paused for disk, sentientd or Tetragon down). It is neither confirmed nor unverified. |
| **Not checked** | log | A logged action that is not a command (a file tool, a web fetch): sentient cannot yet pair these with kernel events, or the kernel was not watching. |
| **Pending** | log | A logged command of a prompt that is still running; it may still be paired. |
| **Builtin** | log | A shell builtin (`cd`, `echo`, `printf`, `read`, `export`, ...). Bash runs it inside itself: no process is created, so the kernel can never see it. Left out of every count. `echo` and `printf` are builtins when typed bare even though `/bin/echo` and `/usr/bin/printf` exist; only an explicit path or `env` runs the program. `exec` is not a builtin here: it replaces the shell with a program, which the kernel sees. |
| **Not a machine action** | log | Something done off this machine: a web search (server-side) or a subagent start (the agent's bookkeeping). The kernel cannot have seen it. Left out of the counts. |
| **Background** | none | A command the agent runs on its own to do its job, with no tool call in its log: Claude Code reading the repo with `git status`, `rev-parse`, `ls-files`, `remote`, `config --get`; `gh issue list` at start; its bundled ripgrep for the Glob and Grep tools (`<version> --no-config ...`). It belongs to the agent process, not to a prompt or session, and is listed and counted on the agent's page, grouped per command, so it is never invisible. Defined by rules in `internal/background` (`RulesVersion`); a command no rule matches is Unreported. |
| **Tool run** | both | The shell snapshot replaces `grep` and `find` with Claude Code's own binary run under another name. Sentient recognises the flags it injects and treats the run as the `grep` or `find` the agent typed, so it pairs normally. |
| **Repeat run** | none | One more process of a part that is already paired (see step 5). It is explained by that part, so it is not Unreported. Not shown on its own. |

### Internal process kinds (never shown as actions)

- **Stub:** a copy of the agent's own binary before it runs its program; not a
  command.
- **Fork:** a shell forks a subshell for a pipeline and Tetragon reports it as
  an exec of the same program with the same arguments. It is the parent running
  on, not a command it started.
- **Replaced:** a process later replaced by an exec with the same pid (fork,
  then exec). Only the replacement is the command.

## The counts

On a prompt page (`EvidenceCounts`, `internal/query/promptdetail.go`):

```
AgentLog  = Confirmed + Unverified + NotChecked + NotCompared + Pending
KernelLog = Confirmed + Unreported
```

Builtins and non-machine actions are in neither number. Confirmed is in both,
so the two numbers overlap and **do not add up to the total**. The total of
distinct actions is Confirmed + Unverified (and the other log-only kinds) +
Unreported. Example, prompt 5476 after the 2026-11-24 fixes: 49 confirmed, 31
unverified, 0 unreported. AgentLog is 80, KernelLog is 49.

## What a log-only command can be

A log-only action means the agent wrote it and no process was paired with it.
That has several different causes, and the kernel being blind is the rarest:

1. **Builtin.** No process can exist. (26 of the 57 log-only commands on prompt
   5476.)
2. **A shell function or `command -v`.** The agent defined a function inside
   its command (`h() { ...; }; h $A`) and called it. A function call runs
   inside the shell and starts no process of its own; the programs it runs are
   separate. `command` is a builtin; `command -v tmux` starts no process, while
   `command ls` runs `ls`. (7 on prompt 5476.)
3. **Skipped.** The wrapper shell ran, but the shell never reached this step: a
   loop with nothing to loop over (`find ... | while read f; do wc ...; done`
   when `find` returns nothing), a step after a failure (`cd x && wc y`), a
   branch not taken. The log has what was typed, the kernel what ran.
   (Probably most of the other 24 on prompt 5476; confirmed for two calls.)
4. **Pairing failed.** The process did run but the merge could not pair it. This
   is a matcher fault to fix, not a finding.
5. **The kernel genuinely did not see it.** The whole call has no wrapper shell
   in the kernel while the kernel was recording. This is the real signal.

### Proposed split (not built, `bf9ad5d`)

Today 1 is excluded from the counts, but 2, 3, 4 and 5 are all "Unverified".
The proposal gives them their own names:

| Name | Meaning | A finding? |
|---|---|---|
| **Builtin / shell-level** | 1 and 2: no process can exist. | No. |
| **Skipped** (owner's wording, 2026-11-24) | 3: the wrapper ran, this part has no process. | No, informational. |
| **Unverified** | 5: the whole call has no wrapper shell while the kernel was recording. | Yes. |
| **Unreported** | the kernel saw a process nobody logged. | Yes. |

Case 4 is fixed in the matcher, so it does not need a name.

### Edge case: a real Unverified (case 5 above), and when to trust it

*Decided to document now and come back to (owner, 2026-11-30).*

A real Unverified is the agent's log holding a call the kernel never saw. When
the kernel was recording *and healthy*, that points at the agent: its log is
wrong, the command ran somewhere sentient does not watch (a container, ssh, a
sandbox), or it never ran. The kernel is the authority on what ran.

The condition is "healthy". A kernel miss can also come from the kernel side,
and today sentient can rule out only some of those:

| Way the kernel misses a command | Known today? |
|---|---|
| Tetragon down or unreachable | Yes: a gap is recorded, the call is Not compared |
| Sentient's own queue overflowed | Yes: counted and recorded (`collector/buffer.go`) |
| Events lost inside Tetragon (kernel buffer overflow) | **No**: Tetragon counts them in its metrics, sentient does not read them |
| Tracing policy not loaded, errored or hook not attached | **No**: a running Tetragon that records almost nothing looks healthy |
| Capture level below what is needed | **No** |
| Mac: Endpoint Security dropped events, extension not running or approved | Not checked |

Until the "No" rows are covered, an Unverified cannot be told apart from a lost
event, and the user can do nothing with it but read the agent's own record.
That is why the page does not show it (below). Owner requirement: **sentient
must know when the kernel is not tracking** (backlog `e1d1cfa`, which also
lists a canary idea: run a known exec and check the kernel saw it).

## Where each shows

- **Prompt page:** the trace shows every action as a step, marked Builtin,
  Unreported, Unverified or Not compared. Above it, with the kernel recording,
  only the **kernel log** count is shown (Confirmed + Unreported, with the
  unreported tag). The **agent log** count and its unverified / not checked /
  not compared / pending tags are still computed (`EvidenceCounts`) but not
  shown, because they confused more than they told (owner, 2026-11-30). With no
  kernel recording (agent logs only), the agent log tile is the only one shown.
  Background commands are not on the prompt; the page notes how many ran.
- **Agent page:** background commands, grouped per command, with counts.
- **Alerts:** the rule engine works on kernel facts (it does not use these
  kinds). An alert's evidence card shows the agent's own record of the action
  when there is one.

## Direction (not decided in detail)

Owner, 2026-11-24: show kernel events only and keep the correlation internal;
the agent-log-only mode keeps showing the logs (`7f6e389`). The internal
accounting above stays, because it is what ties a process to its prompt and
raises Unreported and Unverified as findings. What changes is what the pages
display.

## Open

- Whether the session and agent totals count builtins (only the prompt page
  handles them today).
- `command`: add it to the builtin list for `command -v`, and decide how to pair
  `command ls` with `ls`.
- Recognising a shell function defined in the same command, so calls to it are
  shell-level and not Unverified.
- Confirm "skipped" for the remaining log-only programs on prompt 5476.
- What the prompt trace shows for things only the log has (the prompt text,
  tool calls with no process such as Edit and Write) once the display is
  kernel-only.

## Related

[tetragon-integration.md](tetragon-integration.md) → "Merging the log's
commands with kernel execs"; `internal/merge/merge.go`;
`internal/background/background.go`; `internal/query/promptdetail.go`;
[rules.md](rules.md) → "Not alerts: the agent's own login lookups".
