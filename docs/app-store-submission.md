# Sentient for Mac: App Store submission

**Status: checklist and paste-ready text for the first submission (2027-01-01); nothing here is built code.**

Decision (2027-01-01): no fake "sample data" mode inside the app. Sentient shows only what the agents' logs prove, so a reviewer with no logs is given review notes plus a screen recording of the app with real data. A sample mode is the fallback only if App Review rejects the app for showing nothing (guideline 2.1, app completeness).

## App Store Connect fields

| Field | Value |
| --- | --- |
| Name | Sentient |
| Bundle ID | `ai.nosaka.Sentient` |
| Primary category | Developer Tools (matches `LSApplicationCategoryType` in the project) |
| Support URL | `https://nosaka.ai/sentient/mac/` |
| Marketing URL | `https://nosaka.ai/sentient/` |
| Privacy Policy URL | `https://nosaka.ai/privacy` |
| Contact for App Review | support@nosaka.ai |
| App Privacy | Data Not Collected |
| Export compliance | No non-exempt encryption (set in the project: `ITSAppUsesNonExemptEncryption` = NO; the app only hashes) |
| Version / build | 0.5.0 / 1 (every later upload needs a higher build number) |
| Sign-in required | No (no accounts) |

## Review notes (paste into "Notes" for App Review)

> Sentient shows, in plain language, what AI coding agents (Claude Code and Codex) did on the user's Mac. It reads the log files those agents already write on the Mac. It has no accounts, makes no network connections, and nothing leaves the Mac.
>
> **Why the app may look empty on your Mac:** it displays activity from other software (Claude Code or Codex). A Mac without those tools has no logs, so the app shows an empty state. We have attached a screen recording of the app with real data so you can see every screen: [LINK TO RECORDING].
>
> **How folder access works:** on the first screen, press **Allow** next to an agent. A standard macOS open panel appears, already pointed at that agent's folder (`~/.claude` or `~/.codex`). Press **Allow** in the panel. Sentient keeps only a security-scoped bookmark to that folder and reads the session log files (`.jsonl`) read-only. It does not read credentials, authentication tokens or anything else, and it never modifies the folder.
>
> **User control:** in Settings, **Don't allow** stops Sentient reading an agent's folder, and **Delete data** erases everything Sentient saved from that agent. Deleting the app also removes its data.
>
> Privacy policy: https://nosaka.ai/privacy. Support: support@nosaka.ai.

## Screen recording (attach or link in the notes)

30 to 60 seconds, real data, no voice needed:
1. First launch: the setup page with both agents.
2. Press Allow for Claude Code, choose the folder, and show the card change to "Allowed".
3. Open the agent's Activity page: the "Needs attention" alerts, the tiles and the feed.
4. Open one alert and one Prompts row to show the detail panel.
5. Back in Settings: Don't allow, then Delete data with its confirmation, then Allow again.

Check before recording that no private prompts, file paths or commands are visible, because Apple keeps the recording.

## Screenshots

Mac sizes Apple accepts: 1280x800, 1440x900, 2560x1600, 2880x1800 (16:10). Take 3 to 5:
1. Activity page with alerts and tiles (the website shot works as a starting point).
2. A Prompts page with a prompt open.
3. Sessions page.
4. Settings with Claude Code and Codex allowed.

## Open

- Tell App Review in the notes if Codex is not installed on their machine: the Claude Code path alone shows everything.
- If the app is rejected for showing nothing, add the sample-data mode (design in the session of 2027-01-01: in-memory store fed through the real parsers, clearly labelled, never touching the real database).
