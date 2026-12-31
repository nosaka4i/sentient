# sentient app: requirements

**Status:** requirements agreed, not yet built; the spikes and the smaller questions at the end are still open and none blocks the design doc. Distilled from the brainstorm in [lite.md](lite.md) (decisions and open questions live there), the first-run flow in [app-first-run.md](app-first-run.md) and the layout in [monorepo.md](monorepo.md). Mockup: `.mocks/app-main-01.html` (colors still to change). The design doc comes after this; no code before it. Open questions are at the end.

## Context

sentient pro (this repo's Go product) shows what coding agents did and, with a kernel collector, what actually ran. It is a heavy install: root, Tetragon or Apple Endpoint Security, a daemon. We want something in front of everyone, fast: install from the Mac App Store, open it, and see in plain words what your AI agents did on your Mac as a result of your prompts. The product is called **sentient**; the Go product is **sentient pro**. They are separate products with separate code; a later import moves data from one to the other.

## Goals

- A non-technical user installs the app, connects an agent with at most two clicks, and sees what the agent did, in plain words, within a minute.
- The first and foremost focus: show, in the simplest possible terms, what occurred as a result of the user's prompting. Everything else serves that and stays out of its way.
- Savvy users can open a hidden details view with the exact commands, paths and results.
- Everything stays on the Mac: no account, no network use, no telemetry.

## Not goals

- Kernel or Endpoint Security capture, root, a daemon, Tetragon. (That is sentient pro.)
- Proving the agent's account is true. The app shows what the agent's own log says it did; it says so in product copy, not on screen.
- Cloud-only chats with no tools (ChatGPT, Gemini and Grok web or phone chats): nothing to show. No import of provider exports.
- General apps that are not agents but run local tools.
- Windows and Linux (later, as separate apps).
- Purge and archive of stored history (deferred; backlog `26cc138`).
- Notifications and a menu bar presence (ideas only, not in the first version).
- An LLM anywhere in the app.

## Requirements

### Platform and distribution

1. **A native Mac app in SwiftUI / AppKit.** No embedded browser, no JavaScript pages, no web views anywhere (onboarding, help, settings, charts included; use Swift Charts). No Go helper. If we go native we go full native.
2. **Distributed through the Mac App Store** (sandboxed). It runs as the user: no root, no daemon, no admin password.
3. **Open source, and buildable from source** by anyone with Xcode (clone, open, build). No signing team ID, provisioning profile or personal bundle ID is committed; signing settings live in a local, gitignored file.
4. **Local only.** No telemetry, no analytics, no account, and no network access (the app declares none).
5. **Lives in the monorepo** at `apps/sentient/` (see monorepo.md).
5a. **Per user, never across users.** Each macOS user runs their own copy with their own data and sees only their own agents' activity, never another user's. The sandbox enforces this; there is no cross-user view in the app. A view across users or machines belongs to sentient enterprise, which would collect what each Mac pushes.

### Connecting agents (first run)

6. **At most two clicks from first launch to results** for Claude Code: one screen with one button that opens a file panel already in the agent's log folder, then "Grant access". Zero clicks if Apple grants a read-only exception for the folder (to be requested at submission; not relied on).
7. **Detect what we can; ask only what the sandbox forces us to ask.** Installed desktop agents are found by asking macOS (Launch Services, by bundle ID). Command-line agents cannot be detected from inside the sandbox, so they are asked about, and only when the app supports them.
8. **The grant is remembered** (security-scoped bookmark). A stale grant asks again with the same screen and never fails silently.
9. **The first results appear as soon as one agent is connected,** from the history already in its logs.
10a. **A Settings button** (in the sidebar or toolbar) opens settings where the user can add or remove agents (repeating the connect step), manage connectors, and set things like launch at login. To be shown in the next mock. What "add a connector" means is open (see the questions): the app does not install or configure connectors for an agent. **Help and About** are standard Mac items: the About window from the app menu (name, version, what it does, open source and license, "everything stays on your Mac") and a Help menu entry that opens native help pages (how to connect an agent, what the tiles mean, what "worth a look" means). Native views only, no web help.
10. **Edge cases are handled in plain words:** wrong or empty folder, a skipped setup (an empty state that explains how to connect an agent), an agent that is installed but unused.

### Reading agent logs

11. **Agents, in order:** Claude Code first, then Claude Desktop, then Codex. Adding an agent is one new parser; nothing else in the app changes.
12. **Incremental and restart-safe.** The app remembers its position per log file, reads only what was appended, and survives being closed for days. It follows live logs while open (file watching). Seen on the user's Mac (2026-12-21, 19 real session files in 3 projects): a single session file can be 36 MB (another 5 MB), so a file is read in a stream and never loaded whole; subagent logs sit in `<session-id>/subagents/agent-*.jsonl` and belong to the parent session; the project folder name is a lossy encoding of the path (slashes and dots become dashes), so the project and folder come from the `cwd` in the records, not from the folder name.
13. **Keep our own copy.** Each record is stored as the original log line plus its source file, position, a SHA-256 of the line and the time the app first read it (capture time, the best provenance a log-only app can give an import), so history survives the agent deleting its logs and so a later import into sentient pro is possible. No integrity chain in the first version.
14. **Unknown records are counted, not dropped,** so a new agent version that adds record types is noticed.
15. **The boundary is the agent's actions on the user's behalf, wherever they land:** files, commands, local apps, local MCP servers, and remote connectors (email, calendar, chat). We see them if the agent's own log records the tool call. The provider's cloud processing is out.
16. **Durations.** Each prompt shows how long it took (for Claude Code, from its `turn_duration` records; otherwise from timestamps).

### What is shown

17. **A plain-language layer, a mapping and no model.** Tool calls (Write, Edit, Read, Bash, WebFetch, connector calls...) map to a small set of plain verbs. Common shell commands (`rm`, `mv`, `git`, `curl`, `open -a`, `osascript`) are mapped; connectors are a **fixed, curated set** that grows over time (decided: better support than guessing at any connector). Each supported connector has its own table of tools to plain verbs, and it is added to the Connectors list automatically the first time it appears in an agent's log. Anything not supported is not guessed at: it is "ran a command" or "used <connector>", with the exact text one click away. The same applies to agents (a fixed supported set, see 11). First supported set to decide (candidates: GitHub, Gmail, Google Calendar, Slack, Notion, Google Drive, Filesystem).
18a. **Agent first (decided 2026-12-26, supersedes the flat sidebar in 18 and the per-agent grouping in 19a; needs a new mock before building).** The sidebar lists the agents; each agent expands to its own Activity, Prompts, Sessions and Connectors, and Settings stays at the bottom. Why: agents are separate worlds (different projects, connectors and history; two agents on one repo or one calendar would be chaos), so a merged all-agents timeline is not sensible and there is no "Everything" view. Consequences: the grouping headers and agent chips inside screens go away, the agent's icon appears once next to its name in the sidebar, and every screen is scoped to one agent. With one agent the sidebar shows just that agent and its four items. Mock `app-main-16`. **Clicking:** the agent's name opens its Activity and expands its list if collapsed (only Activity is highlighted, not the agent row); clicking the name of an already expanded agent leaves the list as it is; only the disclosure arrow collapses or expands without navigating. Agents are ordered by most recent activity. **Defaults:** first launch opens the most recently active agent, expanded, on Activity; later launches reopen what was last viewed, with that agent expanded and the others collapsed. Never everything collapsed.
18. **Five places in the sidebar: Activity, Prompts, Sessions, Connectors, Settings (decided 2026-12-25, supersedes Summary / Agents / Connectors; see 19a).** No separate timeline. The Summary and Prompts | Sessions bullets below are the earlier design and are kept only until the doc is tidied; the feed in 19a replaces them.
    * **Summary:** the dashboard across all agents, answering "what happened in the last 24 hours" (the period is a placeholder, with a picker for 24 hours / 7 days / all and a "since I last looked" option). Top: things worth a look. Then a fixed row of tiles, zeros shown but muted. Then the Prompts list, newest first, one card per prompt with the user's words, date and time, duration, the agent and project, and plain-language chips.
    * **Prompts and Sessions:** the list under the tiles has a toggle, Prompts | Sessions, with the same period, filter and search. A session is the agent's own session (every log record carries a session id). A session row shows the agent and project, start and end, duration, number of prompts, and chips for the session's total outcomes; clicking it opens its prompts. Long runs are one session row, not one giant prompt card.
    * **Agents:** one page per agent: its recent prompts and what they caused, connection status, projects.
    * **Connectors:** per connector the agents used (Gmail, Calendar, Slack, files, local MCP servers...), across agents, with the same prompt cards filtered to it and its counts on top. Lists connectors seen in the logs, not a registry of configured ones.
19. **Tiles dropped (decided 2026-12-24):** counts such as "files read" are a monitoring idea and mean nothing to a non-technical user, and an all-zero grid is dull. In their place the Summary opens with a **short plain-language summary** of what took place (built from templates over the stored actions, no model), for example "Created `abc.txt`, updated `xyz.doc`, removed 2 files." Things worth a look (removed, left the machine, failed) come first; routine reads are folded or left out. Each prompt shows its own one-line summary, and one click shows the **prompt-to-action mapping**: the full list of what that prompt caused, with exact paths or commands. A day with nothing shows one calm sentence. The earlier tile set (read/created/updated/deleted, network, email, apps, calendar) is retired; the same data feeds the sentences. Needs a new mock (busy day and empty day) before the app changes. **Phase 1 (decided 2026-12-24):** just two things on the Summary: a **Recent activity** summary at the top, and the **prompt list below it** with each prompt's mapping to the actions it caused. The "worth a look" rules, volume thresholds ("created 600 files"), folder grouping and the verdict line are later phases.
20. **Things worth a look, by consequence, in tiers** (needs attention / notable / routine), from a rule table: affects other people (email, invites, messages) > removed > outside the working folder > left the machine > sensitive places > hard to undo > volume > failures > new behavior. Routine work collapses into counts.
21. **A hidden details view** per prompt, one click from any card or chip: exact commands, file paths, connector arguments, results, durations.
22. **Search and filter in the toolbar,** window-wide: prompt text, file names and paths, connector names, commands; filter by agent, project, kind of action, date.
23. **Files:** reveal in Finder from a file chip.

19a. **The activity feed (decided 2026-12-25, mock `app-main-13`).** The Activity screen is a bank-app-style feed of what the agents did, newest first, replacing the summary-plus-prompt-list layout. Words are kept to a minimum; icons carry meaning.
    * **Window:** the title bar reads "Sentient · Agent activity · v0.1.0"; a period picker (Since I last looked, Last hour, Last 24 hours, Last 7 days, Last 30 days, All time) and search sit at its right. The sidebar is labelled icons, all at the same level: Activity, Prompts, Sessions, Connectors, and Settings at the bottom. Icons are SF Symbols.
    * **Grouped by agent (mocks 14 and 15, approved 2026-12-25):** with "All" selected and more than one agent, the feed has a plain header per agent (icon, name, count), most recently active agent first, and rows carry no agent icon. With one agent, or one agent's chip selected, there are no headers and no agent icon. No tiles, boxes or divider lines in the list; spacing separates rows and sections.
    * **Prompts:** newest first; each shows the user's words (two lines), project and duration, small icon-and-count pills for what it caused (reads left out, refused actions as a neutral count), and date over time. Clicking one opens a side panel: "You asked" as a quote, "What it did" as icon rows with times, and "Also read N files". This is the trace-back from a prompt to its actions ("created 600 files").
    * **Sessions:** one row per agent session: agent icon, project, number of prompts and duration, the same pills, date and start–end time. Clicking one opens the Prompts screen filtered to that session, with a clearable "Session" label.
    * **Header:** a short headline ("9 today"), a small bar graph of when in the period things happened, and a row of **agent chips** (All, then one icon per agent with activity) that filter the feed. Agent icons are the installed app's own icon read at runtime; command-line agents get a terminal glyph.
    * **Rows:** an icon for the kind of action, a verb plus detail ("Created invoice-march.pdf", "Event created · Meeting with Sam", "Visited · hkma.gov.hk"), a subtitle (folder, or the real address for web visits, or recipient and connector), the agent icon, and the **date over the time** on every row. No day headings.
    * **Failures are not warnings.** An action the system refused is a neutral, faded row with the warning triangle icon and the attempted action in plain words ("Remove notes.tmp", "Rename hello.txt to hi.txt"; no "Tried to"), and the reason in the side panel. Amber warnings are reserved for things the user must act on, such as the app losing access to the log folder or an agent's logs becoming unreadable.
    * **Side panel:** clicking a row shows its date, time and agent, the prompt that caused it as a quote, the other actions from the same prompt as icon rows, the path, the exact command, and **Show in Finder** (reveal, never open; disabled for removed files).
    * **Phase 1 scope (decided 2026-12-25):** Claude Code only. The chip row therefore shows one agent. Claude Desktop and Codex need their own parsers and sample logs first. Connectors and Settings are empty placeholders. Row details for connector calls (recipient, event title) are limited to what Claude Code's logs contain.

### Storage

24. **SQLite through GRDB.** Raw SQL, full-text search (FTS5), migrations and live observation of changes for the UI. Not SwiftData.
25. **Queries stay fast with a large history** (hundreds of thousands of records): the Summary and a prompt's details open without a visible wait.

### Quality

26. **Tests.** The log reader, the action mapping, the tier rules and the store are unit-tested against real log samples (copied from `~/.claude`), including an unknown-record case and a log that ends mid-line.
27. **Copy is for a person with no technical background.** No file system jargon, no "MCP", no "tool call" on the main screens.

## Decided since the first draft

* **Settings, "add a connector" means add a connector to monitor** (decided). sentient never installs or configures a connector for an agent. Supported connectors are added to the list automatically when first seen in an agent's log (decided); Settings can turn one off.
* **Unsupported connectors (decided, including the "Other connectors" wording):** a connector we do not support yet still appears, under the heading **"Other connectors"** with the subtitle "basic details only" ("unsupported" reads as broken to a non-technical user), as "used <name>" with the exact details one click away. It does not feed the tiles. Hiding it would be dishonest in a product about showing what happened.
* **User and machine identity in the data model (decided):** so a later push to a central place needs no migration of every table, each record carries a user id and a machine id from the start (a couple of fields, hidden in the UI). How the ids are made (and kept stable, and private) is for the design.
* **The Prompts | Sessions toggle opens on Prompts** (decided). A prompt that runs for hours is still one card; the session row is the answer for the big picture.
## Open: needs a spike or a look on the Mac (not a decision)

* **Claude Desktop:** where it keeps a record of what it did (`~/Library/Logs/Claude` for MCP; anything for its other actions) and its connector naming. Checked on the user's Mac (2026-12-21): `~/Library/Logs/Claude` holds only app diagnostics (`mcp.log` is empty), and `~/Library/Application Support/Claude` has `local-agent-mode-sessions`, `claude-code-sessions`, `claude-code` and `vm_bundles` folders that look like the agent records, but the app was never really used on that Mac (network access to Claude is blocked there), so they are nearly empty and the format is unverified. Real logs would have to come from a machine where Claude Desktop works. Until then, develop and test against Claude Code logs only. Claude Code itself did run on that Mac (`~/.claude` exists with `projects/`, `history.jsonl` and `sessions/`, last used Nov 17), connected to a local model, so there are real, small Claude Code logs on the Mac to test the app against; a local-model session should log like any other Claude Code session, with a different model name.
* **ChatGPT desktop (`com.openai.chat`):** checked on the user's Mac (2026-12-21). Its local store is `~/Library/Application Support/com.openai.chat/conversations-v3-<account id>/`, 14 `.data` files, one per conversation, all written in the same seconds on Jul 15 (a sync of the cloud conversations, not live logging). A sample file has no recognizable header and its bytes look random (all 256 byte values in the first 4 KB): it is encrypted. Conversation text only, not actions. Conclusion: not viable, so ChatGPT desktop is out unless another readable local record turns up (the Logs, Containers and Group Containers folders were not listed).
* **Mac checks (decided 2026-12-21: no separate spike; they are verified in the first build of the real app, since a failure would change a method, not stop the project):** the sandbox allows the Launch Services lookup; security-scoped bookmarks and file watching behave on the real log folders; FTS5 is available in the system SQLite; whether Apple grants the read-only home-relative exception (only learned at submission).

## Open: can be settled during design or later, none blocks the design doc

* **The sentence templates:** the plain-language wording per action kind, how many items a summary names before folding ("and 9 more"), and which routine actions are left out of the day summary (requirement 19 replaced the tiles).
* **Sensitive places:** the default list, and whether the user can mark a folder as "tell me about anything here".
* **The first supported connector set** (candidates in requirement 17).
* **Colors and visual design** (the mock is a placeholder).
* **Release and versioning on the App Store,** and whether to also offer a notarized download later.

## Risks

* **Dependence on the agents' local log files.** The app reads files other products write. If an agent encrypts or moves its logs (ChatGPT desktop already encrypts its store), the app stops working for that agent. Claude Code's plain JSONL is what `--resume` and a whole tool ecosystem rely on, so encrypting it is unlikely soon; changed formats and new record types are far more likely, which is why unknown records are counted and shown (requirement 14). Mitigations: support several agents, not one; keep the original lines (requirement 13) so history survives a format change; sentient pro does not depend on agent logs (kernel capture). Escape hatch if an agent ever hides its logs: its official hooks or OpenTelemetry export, but those mean configuring the agent, which this product has decided never to do, so using them would reopen that decision.

## Related

* [lite.md](lite.md): brainstorm and decisions so far
* [app-first-run.md](app-first-run.md): the first-run flow
* [monorepo.md](monorepo.md): folder layout and module path
* Backlog `26cc138` (purge and archive), `c19a1e8` (import into sentient pro)
