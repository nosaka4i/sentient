# sentient app: which agents to support

**Status:** reference doc, researched 2026-12-26 from public sources only. Nothing here except Claude Code has been checked on a Mac. Every location and format below is a lead until step 3 of the method (a real file from a real install) says otherwise.

## What counts as supportable

The app reads files an agent already writes on the Mac; it never talks to a vendor's servers, never needs a login, and keeps everything on the Mac. So an agent is supportable only if all of these hold:

1. It runs on the Mac, or is a Mac app, and acts on local files, apps or the shell.
2. It writes a **local, readable record** of prompts and actions (not only a cloud history).
3. The record is in a format we can parse (JSONL, SQLite, protobuf with a known schema), and the user can grant us read access to its folder (one sandbox folder grant per agent).

Agents that fail test 2 (closed, cloud-hosted assistants) are not supportable by the app. The kernel capture in sentient pro is the fallback for them.

## The matrix

| Agent | Kind | Local record | Format | Source | Status |
|---|---|---|---|---|---|
| Claude Code | CLI | `~/.claude/projects/<project>/<session>.jsonl`, plus `subagents/` | JSONL | closed, but we have real files | **supported** (Core), verified on a Mac |
| OpenAI Codex (CLI) | CLI (a Mac app also exists) | `~/.codex/sessions/YYYY/MM/DD/rollout-<id>.jsonl`, possibly `.jsonl.zst`; older: flat `~/.codex/history.jsonl` | JSONL envelope `{timestamp, type, payload}`, first line `session_meta` | open: `openai/codex`, `codex-rs/protocol` | researched; need a Mac sample; schema changes per release |
| GitHub Copilot CLI | CLI | `~/.copilot/session-state/<uuid>/events.jsonl` plus a SQLite "session store" index | JSONL (+ SQLite) | closed, but **officially documented** by GitHub | researched; best-documented after Claude Code |
| OpenClaw (and things built on it) | local general agent | `~/.openclaw/agents/<agentId>/agent/openclaw-agent.sqlite` (older: `sessions/sessions.json` + `<id>.jsonl`); state dir set by `OPENCLAW_STATE_DIR` | SQLite (auth profiles live in the same file) | open | schema seen on a real install 2026-12-27 (see "OpenClaw findings"); no real task run yet |
| Google Antigravity (Gemini) | IDE + CLI | `~/.gemini/antigravity/conversations/*.pb`; agent logs `brain/<id>/.system_generated/logs/` as JSONL (often missing); chat list read from a SQLite index; CLI build uses `~/.gemini/antigravity-cli/` | protobuf (.pb) + some JSONL | closed | researched; **risky**: forum reports disagree and brain logs are often empty |
| Cursor | IDE agent | lead only: SQLite (`state.vscdb`) under `~/Library/Application Support/Cursor` | SQLite | closed | unverified; reported to be acquired by SpaceXAI and to become the Grok Build desktop app |
| Grok Build (xAI) | CLI | unknown | unknown | open: `xai-org/grok-build` (Rust) | read the source for the session format |
| Meta Muse, OpenAI Dots, Claude Duet | always-on assistants | none readable: Muse runs in a per-user cloud VM | cloud only | closed | **not supportable**; see outreach item 19d7491 |

Support order proposed: Codex, Copilot CLI, OpenClaw, then Antigravity and Cursor, then Grok Build. Coding agents first: they leave readable records, which matches the strategy of setting the precedent now and asking the closed vendors for a log or export later.

## Method, the same for every agent

1. **Read what is public.** Official docs, then the open-source code for the session writer (Codex, OpenClaw, Grok Build). Note what the schema looks like and how it has changed between versions.
2. **Install and run one standard task** (below) in a scratch folder.
3. **Look, don't copy.** `ls -R` the agent's folder (file names only), and for SQLite `sqlite3 <file> .schema`. Share structure, not contents. The user decides what else to share.
4. **Write synthetic fixtures** in the shape of the real records (never real user content), then the parser and tests in Core: same events as the Claude Code parser (prompt, tool call, tool result, turn end), mapped through the same action mapper so the screens need no change.
5. **Wire the agent in the app:** its id in `AgentInfo`, its folder grant on the first-run screen, its tools mapped to plain verbs (file write, shell, web fetch, connector).
6. **Check on a Mac**, with the standard task, that rows, the failed row and its reason all show correctly.

## The standard task

Run the same prompt in each agent so the logs are comparable:

> Create a file hello.txt containing hi, rename it to hi.txt, list the folder, fetch https://example.com, then try to delete a file called does-not-exist.txt.

That produces a create, a move, a read-only listing, a web visit and a failure with a reason, which are the cases the feed shows.

## OpenClaw findings (2026-12-27, schema from a real Mac install plus the open-source code)

* **Where:** `~/.openclaw/agents/main/agent/openclaw-agent.sqlite` (+ `-wal`, `-shm`). The folder name under `agents/` is the agent id, so there can be several. A `.sqlite.trajectories/<hash>.log` file sits next to it (not yet looked at).
* **What we need:** `session_windows` (session id, key, started_at, ended_at, status, model, provider) and `transcript_events` (session_id, seq, created_at, and the event as `event_json` text, or `event_zstd` compressed with a flag). `session_nodes` has labels and project id. Roughly 50 other tables (memory index, board widgets, usage, cron/heartbeat) are not needed.
* **Event format:** from the code, a Pi-style message event: `{type: "message", message: {role, content: [...]}}`; assistant content holds `{type: "toolCall", id, name, arguments}` blocks, and a `toolResult` message carries `toolCallId`, `toolName`, `isError` and text content. That is close to Claude Code's tool-call/result pairing, so `ActionMapper` can be reused. Tool names seen in the code: `read`, `write`, `edit`, `apply_patch`, `exec` (shell, same `ShellClassifier`), `bash`, `process`, `web_fetch`, `web_search`, `browser`, `message`.
* **Prompts:** the user-role messages. Sessions can come from a chat channel, cron or heartbeat, not only from a person at the keyboard; `session_nodes.created_via` says which.
* **Risks:** the schema is internal and moves fast (`schema_meta.schema_version`, `min_reader`); large events are zstd-compressed (needs a zstd reader, or skip those rows); the same file holds `auth_profile_store` (credentials), so the reader must select only the tables above and must never copy or log the rest.
* **Checked on a real run (Mac, 2026-12-28, local model, standard prompt):** 2 sessions, 61 events. Plain JSON events: `session`, `model_change`, `thinking_level_change`, `custom`, `custom_message`, and `message` with role `user` / `assistant` / `toolResult`. Tool calls seen: `write` and `read` with argument keys `path`, `content` / `path`; all results `isError` 0. The 14 zstd-compressed events were all `custom` / `custom_message` (4.8 to 60 KB, `navigation_display` 0): injected context, not conversation. **So no zstd reader is needed**: read `event_json` rows only and skip rows where it is null.
* **Not yet seen:** an `exec` call, a `web_fetch` call, and a failed tool result with its error text (the local model used `write` for the rename and never fetched). Shapes for those come from the source until a run produces them. Whether the sandbox can open a live WAL database read-only is also still untested.

## Open questions

* **Access method for SQLite agents** (OpenClaw, Cursor, Copilot's index): read-only open of a live WAL database inside the sandbox, or copy-then-read. Test on a Mac; a copy would briefly hold credentials (OpenClaw keeps auth profiles in the same file) and must be deleted straight after.
* **Compressed rollouts** (`.zst`, Codex): need a zstd reader, which is a new dependency.
* **Protobuf** (Antigravity `.pb`): needs the schema; unlikely to be public.
* **Versions drift.** Every agent here changes its log format between releases; each parser must tolerate unknown fields and count unknown record types, as the Claude Code one does.

## Sources

* Codex rollout format (community, reverse-engineered): [Codex session files structure](https://lin-guanguo.github.io/llm-memory-research/agent-cli/codex-session-files/), [rollout traces](https://dev.to/milkoor/reverse-engineering-codex-cli-rollout-traces-3b9b), [toolpath-codex types](https://docs.rs/crate/toolpath-codex/0.5.0/source/src/types.rs)
* Copilot CLI (official): [About Copilot CLI session data](https://docs.github.com/en/copilot/concepts/agents/copilot-cli/chronicle), [config directory reference](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference)
* OpenClaw: [where things live on disk](https://docs.openclaw.ai/help/faq/where-things-live-on-disk), [session store](https://docs.openclaw.ai/reference/session-management-compaction/store)
* Antigravity (forum and tutorial, unofficial): [Antigravity CLI tutorial, conversations](https://dev.to/iromin/antigravity-cli-tutorial-series-part-2-conversations-conversations-and-conversations-j39), [chat history bug thread](https://discuss.ai.google.dev/t/bug-chat-history-disappears-after-restart-but-pb-files-still-exist/134590)
* Grok Build: [x.ai/cli](https://x.ai/cli), [xai-org/grok-build](https://raw.githubusercontent.com/xai-org/grok-build/main/README.md)
* Cursor and SpaceXAI: [Engadget](https://engadget.com/2211260/spacex-ai-grok-4-5-cursor), [The New Stack](https://thenewstack.io/spacex-cursor-grok-build/)
* Muse: [Meta help, how Muse works with files and apps in your Mac](https://www.meta.com/help/artificial-intelligence/1126304576638594/)

## Related

* Backlog: f9c67c5 (agent survey), 19d7491 (outreach to closed vendors).
* [app-requirements.md](app-requirements.md): requirements 11 (the fixed set of supported agents) and 17 (the plain-language mapping).
