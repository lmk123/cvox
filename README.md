# cvox

Voice notifications for [Claude Code](https://claude.com/product/claude-code) **and the [Claude Desktop](https://claude.ai/download) app**. Get spoken alerts or desktop notifications when Claude needs permission or finishes a task — so you can step away from the screen.

**Upgrading from v2?** The v3 rewrite is a Go binary with no runtime dependencies. Run `cvox remove --global` to uninstall the old Node version, then follow the install steps below.

## Features

- Works with **both** the Claude Code CLI and the Claude Desktop app — one setup covers both
- Cross-platform TTS: macOS (`say`), Linux (`espeak`), Windows (SAPI via PowerShell)
- Cross-platform desktop notifications: macOS (`osascript`), Linux (`notify-send`), Windows (PowerShell NotifyIcon)
- Zero-question setup: `cvox init` writes a ready-to-use `.cvox.json` with the message language detected from your OS and voice alerts on; re-running it keeps whatever you already set
- Two hook events: permission prompt and task completion
- Three-layer config merging: defaults → `~/.cvox.json` → project `.cvox.json`
- Idempotent installation — safe to run multiple times
- `{project}` placeholder in messages, auto-detected from directory name
- **No runtime dependencies** — single Go binary (~3 MB)

## Quick Start

```bash
# Install via Homebrew (macOS)
brew install lmk123/tap/cvox

# Or via npm (requires Node.js 18+)
npm install -g cvox

# Or install the binary directly (macOS/Linux/Windows)
curl -fsSL https://raw.githubusercontent.com/lmk123/cvox/main/install.sh | sh

# Or download a binary from the Releases page:
# https://github.com/lmk123/cvox/releases

# Set up for your project (run inside the project directory)
cvox init

# Or enable it for every project at once
cvox init --global
```

cvox always installs its hooks into the **global** `~/.claude/settings.json`, so a
single `cvox init` covers every project and every git worktree on your machine.
Whether a given project actually speaks is controlled by a `.cvox.json` file:

- `cvox init` writes `.cvox.json` to the **project root** → only this project
  speaks. Because `.cvox.json` is committed to git, it travels with every git
  worktree of the project, so notifications keep working there too.
- `cvox init --global` writes `.cvox.json` to your **home directory** → every
  project speaks.

`cvox init` asks no questions. A new `.cvox.json` gets the directory name as
`project`, a `language` (the one your `~/.cvox.json` already uses, if any;
otherwise detected from your OS: macOS/Windows UI language, else
`LC_ALL`/`LC_MESSAGES`/`LANG`; `en` if unsupported), and voice alerts on
(`tts.enabled: true`, `desktop.enabled: false`). If the file already exists,
every field you set is kept and only missing ones are filled in — except that a
project `.cvox.json` keeps leaving out the language and notification-method
fields your `~/.cvox.json` sets, so it goes on inheriting them (a missing
`project` is always filled with the directory name). Edit the file to change
the language, the messages, or the notification method.

A project with no `.cvox.json` (neither in its root nor in your home dir) stays
silent — voice and desktop notifications both default to off.

## Uninstall

```bash
# Silence the current project (deletes its .cvox.json; hooks stay installed)
cvox remove

# Fully uninstall: remove the global hooks and ~/.cvox.json
cvox remove --global
```

## Configuration

Create a `.cvox.json` in your project root or home directory (`~/.cvox.json`) to customize behavior:

```json
{
  "project": "my app",
  "language": "en",
  "hooks": {
    "notification": {
      "enabled": true,
      "message": "Claude Code needs permission, from {project}"
    },
    "stop": {
      "enabled": true,
      "message": "Claude Code task completed, from {project}"
    }
  },
  "tts": {
    "enabled": true
  },
  "desktop": {
    "enabled": false
  },
  "debug": false
}
```

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `project` | string | directory name | Project name used in `{project}` placeholder |
| `language` | string | `"en"` | Language of the built-in messages: `en`, `zh-cn`, `ja`, `ko`. Locale-style values such as `zh_CN` or `ja-JP` also work; unsupported values fall back to `en` |
| `hooks.notification.enabled` | boolean | `true` | Enable alert on permission prompts |
| `hooks.notification.message` | string | built-in message for `language` | Custom message for permission prompt (overrides `language`) |
| `hooks.stop.enabled` | boolean | `true` | Enable alert on task completion |
| `hooks.stop.message` | string | built-in message for `language` | Custom message for task completion (overrides `language`) |
| `tts.enabled` | boolean | `false` | Enable/disable TTS voice globally |
| `desktop.enabled` | boolean | `false` | Enable/disable desktop notifications globally |
| `debug` | boolean | `false` | When true, `cvox notify` appends each received hook event (event name, tool name, cwd) to `<project>/.cvox.log` for troubleshooting |

Config files are merged with deep merge — you only need to specify the fields you want to override; delete a field from a `.cvox.json` to fall back to the parent layer (defaults → `~/.cvox.json`); re-running `cvox init` won't add `language`, `tts.enabled` or `desktop.enabled` back as long as `~/.cvox.json` sets it. Both `tts.enabled` and `desktop.enabled` default to `false`, so a project only speaks once a `.cvox.json` turns one of them on (which `cvox init` does for you).

Messages come from `language` unless you set `hooks.*.message` yourself: a custom message set in any layer wins over `language`. For example, `"language": "zh-cn"` makes the task-completion alert say `Claude Code 任务完成，来自 {project}`. `.cvox.json` files written by older versions of `cvox init` contain the full built-in messages instead of `language`; re-running `cvox init` replaces them with the matching `language` (custom messages are left alone, and so is a built-in message whose alert has a custom message in `~/.cvox.json`, so that alert doesn't change). Until then, such built-in messages in `~/.cvox.json` don't override a project's `language`. If an existing `.cvox.json` isn't valid JSON, `cvox init` stops with an error instead of overwriting it (an empty file, or one holding just `null`, is treated as missing).

`debug` is hand-authored only (`cvox init` never writes it). Turn it on when you need to see which hook fires for a given prompt: every received event is appended to `<project>/.cvox.log`, and events silenced by a built-in mute rule end with `muted=<reason>` (`tool`, `background_tasks`, `child_session` or `session_pending`). Add `.cvox.log` to your `.gitignore` so the log isn't accidentally committed.

## How It Works

1. `cvox init` injects hooks into the global `~/.claude/settings.json` shared by both the Claude Code CLI and the Claude Desktop app. Installing once covers every project and every git worktree.
2. When either surface triggers a hook event (permission prompt or stop), it pipes a JSON payload via stdin to `cvox notify`.
3. `cvox notify` reads the event, loads your config (defaults → `~/.cvox.json` → project `.cvox.json`), and calls the platform TTS engine and/or desktop notification. With no config file present, voice and desktop both default to off, so the project stays silent.

### When cvox stays quiet

cvox only alerts when Claude is actually waiting on you, so a few events are muted out of the box (not configurable):

- **Auto-approved tools** — Claude Desktop's Preview/Browser tools fire a permission hook but never show a dialog (except `preview_start`), so they don't trigger a permission alert.
- **Background subagent still running** — when a turn ends while a background subagent is still running, the session will wake itself up when it finishes, so no completion alert is played. Background shell commands don't count, since a dev server or watcher can keep running for the whole session.
- **Claude Desktop child sessions** — sessions started by another session don't alert when a turn ends unless you sent that turn's message yourself, or typed a message while the turn was running. Turns kicked off by the parent session or by a background-task notification stay quiet; slash commands you type there still alert.
- **Waiting on a session it just started** — when a turn you didn't start (for example, a parent session woken by a child session's report) ends by starting another local Claude Desktop session in the same project that will wake it when done, no completion alert is played, since the session will pick up again on its own. This keeps a chain of sessions (such as one review round after another) quiet until the last turn, which starts nothing and alerts. Turns you started yourself, or where you typed a message mid-turn, still alert.

Subagents launched with the Agent tool never fire the stop hook, so they never alert. Whenever cvox can't tell for sure (for example, the session transcript can't be read), it alerts as usual.

### Why the hooks live in the global settings file

Earlier versions wrote hooks to the project's `.claude/settings.local.json`. That file is git-ignored, and `git worktree` only checks out tracked files — so new worktrees lost the hook and went silent. Installing the hook globally (machine-level) avoids this entirely, while the committed `.cvox.json` travels with each worktree to decide whether that project speaks.

> **Upgrading?** Just run `cvox init` once to install the global hooks — all your existing projects (which already have a committed `.cvox.json`) start working immediately, worktrees included. If an old project's main checkout double-speaks, it still has a legacy hook in its `settings.local.json`; re-running `cvox init` in that project removes it.

## License

MIT
