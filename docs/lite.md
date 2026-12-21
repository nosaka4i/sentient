# lite

sentient was originally targeted for coding agents and probably higher end users that have coding background like myself, it could also be used by
security engineers for enterprises, that was the initial target, this doesn't change, but it's a higher end product.

we need something in front of users asap with minimal install that can quickly show results or allow users to test drive sentient, goal is the
same, show what your agents are doing, not just coding agents, all types of agents.

## requirements

* support mac first
* can be installed from the mac store or equivalent app store
* should be a native app
* nice ui
* open source
* local only
* no telemetry
* does not require endpoint security or tetragon, purely based on agent logs
* persists data that can be quickly queried
* persisted data can be managed, ie purged, archived, etc
* should be for non-coding users, but code aware users should be able to use it
* should show what files were accessed, which apps, which network requests
* support multiple agents, initially claude, but also chatgpt, gemini, grok ai, muse, open source models
* simple interfcea, unlike sentient pro (let's call teh current version this?), what was prompted, what was done, ie users shoulds not see the actual commands like grep, ls, etc, assume user has no clue what these are, but the results should be shown, eg this prompt created 3 files, sent an email to xyz, opened the calendar app, and deleted 1 file, simplify things down to easy to understand actions
* if users want more details or the exact commands, sentient lite or whatever we call it, can provide those details, kind of like a hidden view for savier users
* i think it could have some suggestions like "needs attention" or "warnings"
* i have a use case where a user just gives full access to openai codex to his macbook, he said the laptop is basically for codex, so he doesn't care about access restrictions, it's full, unhindered access.  he sets and forgets, so he provides details, codex works things out, and then he comes back a couple hours later to see the results and run tests
* you can obviously look at the agent's provided logs, but it's text based, probably more detailed than necessary for regular, non-coding users
* so what benefit does sentient lite provide, basically the ability to see what's going on in a simple and elegant manner

## further thoughts

* sentient pro still satisfies a niche need, but there is also a lighter weight market that could use this.  this is the one where we hope there's massive adoption, easy to install, easy to understand, shows immediate value, less dependencies, usable asap.  for the heavyweight, enterprise users, there's an upsell motion.
* could each agent do the same within their native app, sure, but i'm assuming that people use multiple agents, let's have a central pane for all these agents, i don't think chatgpt will track claude
* naming, i don't know if lite is the right naming, or maybe just call it sentient, and the other version pro or enterprise?

## decisions so far

* **first and foremost focus:** show, in the simplest possible terms, what occurred as a result of the user's prompting. Everything else (details view, warnings, retention) serves that and stays out of its way.

* **fully native, no hybrid:** SwiftUI / AppKit everywhere, with no embedded JavaScript pages and no embedded browser (no WKWebView), not even for onboarding, help, settings or charts (use Swift Charts). If we go native we go full native. No Go helper either. HTML mockups in `.mocks/` are only pictures of the window.
* **UI philosophy: less clicking, as simple as possible for the user.** Applies everywhere: detect instead of asking, ask only what we cannot detect, fewest screens and clicks to value.
* **naming:** the light product is **sentient**; the current Go product (kernel capture, root, Tetragon / Endpoint Security) is **sentient pro** (a single user who wants kernel-level collation). **sentient enterprise** is reserved for a later product that collates across many users for a large company; its features differ from pro. "lite" is a working name only.
* **separate products, not a mode.** sentient is pure Swift and does not reuse the Go code. Parsers are written twice; that is accepted.
* **migration:** a later import mechanism moves sentient data into sentient pro. For that, sentient stores each record as the original log line plus source file, position and a SHA-256 of the line.
* **no integrity chain at launch.** The source is the agent's own log, so a chain would only prove that our copy matches what we read. The real value of keeping our own copy is that agents delete old logs (Claude Code does after a retention period).
* **Mac App Store is a launch requirement** (sandboxed). No root, no daemon: the app runs as the user. Reading `~/.claude` / `~/.codex` needs the user to grant each folder once through a file panel (security-scoped bookmark); the first-run screen explains it in plain words and fills with existing history right after.
* **wording:** no "according to the agent's log" caveat in the UI; non-technical users would not understand it. Internally, sentient shows what the agent reported and sentient pro shows what actually happened; that difference belongs in the product comparison, not on screen.

* **boundary: the actions an agent takes on the user's behalf, wherever they land** (files, commands, local apps, and connectors such as email and calendar). Revised from "touches the local machine": sending an email or editing a calendar event through a connector is an agent action the user cares about even though it happens off the Mac. We see it if the agent's local log records the tool call (Claude Code logs MCP calls, including remote connectors, in its session log). Local MCP servers are included. **We are strictly in the agent business:** agents are in scope whether they are CLI, IDE or desktop apps (Claude Desktop is an agent); general apps that are not agents but happen to run local tools are out of scope. Out of scope: the provider's own processing in the cloud; a cloud chat with no tools has nothing to show, so ChatGPT / Gemini exports are not needed. Visibility depends on the agent leaving a local log; Claude Code logs MCP tool calls in its session log; to verify for Claude Desktop: MCP logs under `~/Library/Logs/Claude`, and whether anything records its other local actions. Each agent's log folder is a separate grant in the sandbox.
* **plain-language layer is a mapping, no language model.** Tool calls (Write, Edit, Bash, WebFetch, MCP calls...) map to a small set of plain verbs. Common shell commands (`rm`, `mv`, `git`, `curl`...) are mapped; anything else is "ran a command" with the exact text in the details view. Keeps it local-only with no telemetry.
* **storage: SQLite via GRDB, not SwiftData.** The workload is append-heavy with time/prompt/aggregate queries and search, which SwiftData (object-graph, limited predicates, no raw SQL or aggregates) handles poorly. GRDB gives raw SQL, FTS5, migrations, WAL and live observation for the UI, and keeps a later import into sentient pro simple.
* **agents, in order:** Claude Code first, then Claude Desktop, then Codex. Each leaves a local log. ChatGPT desktop stays an open question (below); the ChatGPT, Gemini and Grok cloud chats have no local log and are out of scope. Log reading is built so a new agent is one new parser.

## things we might want (brainstorm, no priority yet)

* what each prompt caused: made / changed / removed / ran something / reached the internet / used another app
* a summary of what happened since the user last looked ("while you were away")
* a timeline across all agents in one place
* which agent did it (Claude Code, Claude Desktop, Codex), and which project or folder
* filter by agent, project, kind of action, date
* search past prompts and results
* things outside the working folder, shown more prominently (deleted or sent from elsewhere on the Mac)
* needs attention / warnings (deletes outside the project, sends, large changes, repeated failures)
* failed or blocked attempts
* files: open or reveal in Finder, see what changed in a text file
* the exact commands and details behind any action (hidden view for savvy users)
* network: where it connected to
* MCP and other tools an agent used
* which agents are connected, and add or remove an agent
* live view of an agent working right now (vs only after the fact)
* notifications when something needs attention (menu bar badge)
* menu bar presence
* export or share a session, a report for a day
* retention and clear data (deferred, see backlog 26cc138)
* settings: launch at login, which folders are connected
* empty states and first-run (see app-first-run.md)

## views (from the user, to flesh out)

* **sidebar:** Summary, Agents, Connectors.
* **agent view:** per agent (who)
* **connectors view (what it touched):** per connector the agents used (Gmail, Calendar, Slack, files, local MCP servers...), across all agents, with the same prompt cards filtered to that connector and its counts on top. Named "Connectors" (plain word; "MCP" means nothing to a non-coding user; "agent connector" is the longer fallback). Relies on the log naming the connector (Claude Code: `mcp__<server>__<tool>`); to verify for Claude Desktop.
* **no separate timeline view** (decided): the prompt list in Summary is the timeline, newest first. History, filters and search are a period picker (24 hours / 7 days / all) plus a filter and search field in the Summary toolbar.
* **summary view (what):** the dashboard. Aggregates across all agents and answers one question: what things happened in the last 24 hours? (period may be adjustable later)

## dashboard headline counts (draft)

Plain nouns with counts, shown only if they happened. Starting set: **emails sent, files created, files deleted.** Also wanted (user): **files read, files updated, network requests, apps called** (apps called = `open -a`, `osascript` "tell application ..."; needs real Mac logs to test). Detail from Claude Code logs on the dev box (21 sessions): read/created/updated are structured and clean (Read/Grep/Glob; Write result says "created" vs "updated"; Edit); deleted only via Bash `rm` (about 1% of Bash commands), parsed from command text, approximate; network = WebFetch/WebSearch structured plus Bash curl/wget approximate; no email tool in Claude Code (only via a connector), so that tile is mostly 0 there. Limit: the log has the command the agent typed, not what ran (a script's inner commands are invisible); the kernel view in sentient pro has no such gap. Candidates: files changed, calendar events made or changed, messages sent (Slack etc.), web requests, commands run. Ranking of what is "biggest" is by consequence, in tiers (needs attention / notable / routine), from a rule table: affects other people (email, invites, messages) > removed > outside the working folder > left the machine > sensitive places > hard to undo > volume > failures > new behavior. Connector tools are mapped by known names, then guessed from verbs in the tool name (send, delete, create...), falling back to "used <connector>".

## open

* ChatGPT desktop app for Mac ("Work with Apps": reads and edits text in IDEs, terminals, Notes via Accessibility). In scope by the boundary, but no local log found; its history appears to live in the user's account, and any local store may be encrypted. It needs a local log-like file to be viable; to check on a Mac before planning around it.
* "while you were away" digest as the main view, timeline secondary?
* purge / archive: **deferred, a later feature.** Idea when it comes: user picks how long to keep history (30 days / 1 year / forever), applied automatically, plus "clear everything".
