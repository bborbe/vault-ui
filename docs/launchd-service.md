# Run vault-ui as a macOS launchd service

Use this setup when you want `vault-ui` running continuously so the Kanban UI is always reachable at `http://127.0.0.1:8000` without manually running `make run` in a terminal.

## Why use a launchd service?

- automatic startup after login
- automatic restart if the process exits
- one warm process with all vault watchers running
- shared between any browser tab, Raycast, or shortcut

## Prerequisites

- Homebrew
- `vault-cli` on `PATH` — `brew install --cask bborbe/tap/vault-cli`
- A populated vault registry (`~/.vault-cli/config.yaml`), which `vault-cli` owns

Verify:

```bash
brew --version
command -v vault-cli
```

## 1. Install the cask

```bash
brew install --cask bborbe/tap/vault-ui
```

The cask installs the Go binary as `$(brew --prefix)/bin/vault-ui`, generates
`~/.config/vault-ui/config.yaml` from `vault-cli config list` when it is absent,
writes the launch agent, and starts it. `brew install` alone leaves you with a
running board on `http://127.0.0.1:8000`.

## 2. The launch agent

The cask's `postflight` writes `~/Library/LaunchAgents/com.github.bborbe.vault-ui.plist`
and bootstraps it. Its shape is fixed by the cask:

- `ProgramArguments` names the **stable** `$(brew --prefix)/bin/vault-ui` shim,
  never `Caskroom/vault-ui/<version>/vault-ui`. The agent is `KeepAlive`, so a
  version-pinned path would break the board on the first `brew upgrade`.
- `VAULT_UI_LISTEN=127.0.0.1:8000` pins the listener to loopback. Without it the
  binary binds `:8000`, which serves every vault page to the LAN.
- `PATH` must include the directory holding `vault-cli`, otherwise the watchers
  fail with `exec: "vault-cli": executable file not found`.

You only write this file by hand when you are setting the agent up without the
cask. Create the log directory first — launchd does not create the parent
directory of `StandardOutPath`, and `~/Library/Logs` does not exist on a fresh
macOS account:

```bash
mkdir -p ~/Library/Logs
```

Create `~/Library/LaunchAgents/com.github.bborbe.vault-ui.plist`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.github.bborbe.vault-ui</string>
    <key>ProgramArguments</key>
    <array>
        <string>/opt/homebrew/bin/vault-ui</string>
    </array>
    <key>EnvironmentVariables</key>
    <dict>
        <key>HOME</key>
        <string>/Users/YOUR_USER</string>
        <key>PATH</key>
        <string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
        <key>VAULT_UI_LISTEN</key>
        <string>127.0.0.1:8000</string>
        <key>GLOG_logtostderr</key>
        <string>1</string>
    </dict>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>StandardOutPath</key>
    <string>/Users/YOUR_USER/Library/Logs/vault-ui.log</string>
    <key>StandardErrorPath</key>
    <string>/Users/YOUR_USER/Library/Logs/vault-ui.log</string>
</dict>
</plist>
```

**Important:**

- ⚠️ **Point `ProgramArguments` at the stable `$(brew --prefix)/bin/vault-ui` shim, never at `Caskroom/vault-ui/<version>/vault-ui`.** The agent is `KeepAlive`, so a version-pinned path works until the next `brew upgrade` and then breaks the board. The cask's own `postflight` writes exactly this shape.
- launchd does **not** expand `~` — use absolute paths everywhere.
- **`VAULT_UI_LISTEN` pins the bind address.** The binary defaults to `:8000`, which listens on **every** interface and serves every vault page to the LAN. `host:`/`port:` in `config.yaml` do not set the API listener, so a plist without this key silently exposes the board. `127.0.0.1:8000` keeps it loopback-only.
- **`GLOG_logtostderr=1` puts the startup proof in the log file.** glog writes INFO to a `$TMPDIR/vault-ui.*.log.INFO.*` file by default, so the "board reads tasks from vault-api at …" line would never reach `StandardErrorPath`. This env var (honoured without `flag.Parse`) redirects glog to stderr, which launchd captures into `~/Library/Logs/vault-ui.log`.
- The `PATH` env var must include the directory holding `vault-cli`, otherwise the watchers fail with `exec: "vault-cli": executable file not found`.
- WezTerm does **not** need to be on the `PATH`. The board resolves the `wezterm` executable itself, from its macOS application bundle (`/Applications/WezTerm.app/Contents/MacOS`), when it launches the pane-resolution helper behind the card's `↗` jump control.
- `WEZTERM_UNIX_SOCKET` must **not** be set in the plist. launchd starts the service without it, and the board then picks the newest `~/.local/share/wezterm/gui-sock-<pid>` whose process is still alive — the GUI socket name carries the WezTerm process id and changes on every restart, so it cannot be pinned in the plist. Without this, `wezterm cli` falls back to `~/.local/share/wezterm/sock`, a separate mux server that holds almost none of the operator's panes, and the card's `↗` jump answers 409.

Load and start:

```bash
launchctl bootstrap gui/$UID ~/Library/LaunchAgents/com.github.bborbe.vault-ui.plist
```

## 3. Manage the service

Stop:

```bash
launchctl bootout gui/$UID/com.github.bborbe.vault-ui
```

Restart (required after editing the plist; a `config.yaml` vault change is picked up by `↻ Refresh` on the board, or automatically within 30 seconds, instead):

```bash
launchctl bootout gui/$UID/com.github.bborbe.vault-ui
launchctl bootstrap gui/$UID ~/Library/LaunchAgents/com.github.bborbe.vault-ui.plist
```

## 4. Verify

```bash
launchctl list | grep vault-ui                     # status column 0 = healthy
lsof -nP -iTCP:8000 -sTCP:LISTEN                   # expect 127.0.0.1:8000, not *:8000
curl -s -o /dev/null -w "%{http_code}\n" http://127.0.0.1:8000/   # expect 200
tail -f ~/Library/Logs/vault-ui.log
```

The `lsof` line is the check that catches a bind-address regression: a `*:8000` entry means `VAULT_UI_LISTEN` is missing from the plist and the board is reachable from the LAN.

## 5. Upgrade flow

The plist runs `$(brew --prefix)/bin/vault-ui` — the stable Homebrew shim, not a
`Caskroom/vault-ui/<version>/…` path — so an upgrade is one command:

```bash
brew upgrade --cask vault-ui
```

Homebrew swaps the binary behind the shim and re-runs the cask's `postflight`,
which bootouts, re-bootstraps and kickstarts the agent. The board comes back on
the new build with no manual step. `launchctl` needs no bootout first.

**Verify the live board after an upgrade:**

```bash
go version -m $(brew --prefix)/bin/vault-ui | grep '^	mod'   # expect the release tag, not (devel)
$(brew --prefix)/bin/vault-ui --version                       # expect vX.Y.Z
launchctl print gui/$(id -u)/com.github.bborbe.vault-ui | grep program
                                                              # expect /opt/homebrew/bin/vault-ui
curl -s http://127.0.0.1:8000/ | grep -c 'assets/index-'       # expect >= 1
curl -s http://127.0.0.1:8000/api/events | head -2             # expect "event: board"
```

`--version` is the identity check: it reads the tag the running binary was built
from, so a release that landed on disk while the board kept serving the old build
is visible in one line. The `assets/index-` probe is the embedded-frontend check.
The `launchctl print` line is what catches a plist regressed to a version-pinned
`Caskroom` path — that shape works until the next upgrade and then breaks the
`KeepAlive` agent.

No hard refresh is needed. Vite content-hashes the bundle filename (`assets/index-<hash>.js`), so a new deploy is a new URL and a stale tab fetches it. The old `app.js?v=…` token this page used to grep does not exist after the React cutover — a probe that still greps it returns nothing and reads as a failed upgrade.

### Rolling back

The previous version stays in the Caskroom until it is cleaned, so a rollback is
a reinstall of the older version:

```bash
brew reinstall --cask vault-ui@X.Y.Z    # only when an older cask version is still resolvable
```

There is no versioned cask channel today; a rollback otherwise means
`git checkout vX.Y.Z && make types frontend && go build -o $(brew --prefix)/bin/vault-ui .`
followed by a kickstart, then reverting to the cask on the next `brew upgrade`.

## 6. Logging

The binary logs through `glog`. Warnings and errors always land in
`~/Library/Logs/vault-ui.log` in the form `2026/11/09 16:31:01 WARN <message>`.
There is no `LOG_LEVEL` environment knob — that belonged to the retired Python
backend and is not read here.

Common startup warnings, both benign:

- `skipping unreadable page file="…" error="no frontmatter found"` — a note under a watched vault has no YAML frontmatter and is not a board page.
- `WARN watch failed dir="…" error="too many open files"` — the process ran out of file descriptors; see Troubleshooting.

## Troubleshooting

### `launchctl list` shows non-zero exit / service keeps restarting

Check `~/Library/Logs/vault-ui.log`. Common causes:

- binary path wrong in the plist (`ls -l $(brew --prefix)/bin/vault-ui` should exist and be executable)
- `vault-cli` not in the `PATH` env var → `exec: "vault-cli": executable file not found`
- Port 8000 already in use → `lsof -i :8000`
- `config.yaml` missing or malformed

### Every page returns `{"detail":"Not Found"}` while `/api/*` works

The embedded frontend is missing: the binary was built without the frontend build — a bare `go build`, or a build from a worktree whose `frontend/dist` held only `.gitkeep`. Confirm:

```bash
strings -a $(brew --prefix)/bin/vault-ui | grep -c 'assets/index-'   # 0 = frontend not embedded
```

Fix: `brew reinstall --cask vault-ui`. A released binary always embeds the frontend (the release workflow runs `make types frontend` before `goreleaser`), so a binary without it came from a local build, not the cask. Restarting alone is not enough — the running process keeps the binary image it started with.

### `too many open files`

The watcher holds one file descriptor per watched page. Across every Obsidian
vault that is tens of thousands of descriptors, so a low per-process limit fails
the watch for whole directories and those vaults silently stop updating. The
binary raises its own soft limit at startup (`pkg/fdlimit`); check the actual
limit and the current descriptor count:

```bash
launchctl procinfo $(pgrep -f 'bin/vault-ui') | grep -i maxfiles
lsof -p $(pgrep -f 'bin/vault-ui') | wc -l
```

If the count approaches the limit, the fix is a code change (directory-level
watching), not a plist tweak.

### Changed `config.yaml` but vaults didn't update

Click `↻ Refresh` on the board: it re-reads the config file and `vault-cli
config list`, reconciles the single vault watcher, and rebuilds the vault selector
(`POST /api/config/reload`) — no restart needed. The `claude_script` and vault
paths come from vault-cli, which is re-read per invocation, so those changes are
picked up the same way.

`↻ Refresh` is no longer the only trigger: the vault set is also re-read
automatically every 30 seconds, so a vault added, removed or renamed in
`config.yaml`/vault-cli shows up on its own within that window. The automatic
reload only restarts the watcher when the vault set actually changed, so live
updates keep flowing on every other tick. A vault name vault-cli no longer knows
is skipped with a warning in the log — the board, the assignee dropdown and the
goals view render the remaining vaults instead of returning HTTP 500.

A restart (section 3) is still the fallback when the reload fails — e.g. a
config that does not parse. The reload reads the new config before it tears
anything down, so a broken edit leaves the running service untouched and the
toast names the error.

### Port 8000 already in use

Change `VAULT_UI_LISTEN` in the plist to `127.0.0.1:8001` and restart the
service. `config.yaml`'s `port` does not move the API listener.

## Related

- `README.md` — overview and manual `make run` usage
- `config.yaml.example` — configuration reference
