# sentient app: first run

**Status: proposed, not yet built.** The flow from install (Mac App Store) to the first screen of results. Context: [lite.md](lite.md). The app is sandboxed, runs as the user, needs no root.

## goal

Within a minute of opening the app the user sees what their agent did, in plain words, with no technical setup. The only thing we ask of them is one click per agent folder.

## principle

Less clicking, as simple as possible (see lite.md). Detect what we can; ask only what the sandbox forces us to ask; only ask about agents the app supports today.

## launch version (Claude Code only): two clicks

1. One screen: "See what Claude did on your Mac" with one button. The button opens the file panel already in the right folder.
2. "Grant access" in the panel. The main screen fills from existing history.

Zero clicks if Apple approves the home-relative read-only entitlement for `~/.claude`; request it at submission. A single broad grant on the home folder would be one click for every agent, now and later, but it is a blunter dialog; revisit after launch.

## the flow once more agents are supported

1. **Welcome.** One screen in plain words: what sentient does ("shows what your AI agents did on this Mac") and that everything stays on the Mac (local only, no telemetry).
2. **Find agents.**
   * Desktop agents (Claude Desktop and others): the app asks macOS (Launch Services, by bundle ID) whether each is installed. No permission is needed, nothing is read. Installed ones are pre-ticked.
   * Command-line agents (Claude Code, Codex): they have no app bundle, so the sandboxed app cannot detect them (it cannot see `~/.claude` before it has a grant). The checklist asks "Do you use Claude Code? Codex?".
3. **Grant access, one agent at a time.** Each ticked agent opens a standard file panel already pointed at that agent's log folder, with the button "Grant access". The app saves the grant (security-scoped bookmark); later launches are silent. The screen explains in plain words why ("sentient reads Claude Code's activity record").
4. **First results.** As soon as one agent is connected the main screen fills from the history already in its logs ("Yesterday Claude created 12 files..."), so the user sees value before finishing the rest.
5. **Add agents later.** A settings list shows connected agents; "Add an agent" repeats steps 2-3. When a new desktop agent appears the app can offer to connect it.

## edge cases

* Folder picked has no logs, or is the wrong folder: say so plainly, offer to try again or skip.
* Grant no longer valid (folder moved, bookmark stale): ask again with the same screen; never fail silently.
* User skips everything: the main screen is an empty state that explains how to connect an agent.
* An agent is installed but has never been used: connected, shows "nothing yet".

## why not one broad grant on the home folder

One grant on the home folder would let the app scan for every agent itself, but a non-coding user would hand over their whole home folder under a blunt system dialog, and App Review may look harder. The checklist plus one picker per agent is more steps but easier to trust.

## open questions

* confirm the sandbox allows the Launch Services lookup (early spike)
* bundle IDs of desktop agents (read them on a Mac with `osascript -e 'id of app "<name>"'`). Known: Claude Desktop = `com.anthropic.claudefordesktop` (read on the user's Mac 2026-12-20); ChatGPT desktop = `com.openai.chat` (read 2026-12-21, so it is installed there). Still to read: others as they come into scope.
* does a bundled helper (if any) get access to folders the app was granted? (moot if the app is pure Swift)
* can the app ask Apple for the home-relative read-only entitlement for each agent folder so the picker step disappears? Build the picker flow first; it is the one we can rely on.
