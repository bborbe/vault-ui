# Run vault-ui as a macOS launchd service

Use this setup when you want `vault-ui` running continuously so the Kanban UI is always reachable at `http://127.0.0.1:8000` without manually running `make run` in a terminal.

## Why use a launchd service?

- automatic startup after login
- automatic restart if the process exits
- one warm process with all vault watchers running
- shared between any browser tab, Raycast, or shortcut

## Prerequisites

- Go toolchain (`go` on `PATH`) to build the binary
- `vault-cli` on `PATH` — typically `~/Documents/workspaces/go/bin/vault-cli`
- A populated `config.yaml` (XDG location preferred: `~/.config/vault-ui/config.yaml`; legacy repo-root fallback: `cp config.yaml.example config.yaml`)
- Repo cloned at `~/Documents/workspaces/vault-ui`

Verify:

```bash
command -v go
command -v vault-cli
ls ~/.config/vault-ui/config.yaml
```

## 1. Build the binary

```bash
cd ~/Documents/workspaces/vault-ui
make build     # writes ~/Documents/workspaces/go/bin/vault-ui
```

## 2. Create the launch agent

Create the log directory first. launchd does not create the parent directory of
`StandardOutPath`, and `~/Library/Logs` does not exist on a fresh macOS account:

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
        <string>/Users/YOUR_USER/Documents/workspaces/go/bin/vault-ui</string>
    </array>
    <key>EnvironmentVariables</key>
    <dict>
        <key>HOME</key>
        <string>/Users/YOUR_USER</string>
        <key>PATH</key>
        <string>/Users/YOUR_USER/Documents/workspaces/go/bin:/opt/homebrew/bin:/usr/local/bin:/Users/YOUR_USER/.local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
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

- ⚠️ **This example points launchd at the build output. The operator's installed plist runs `~/.local/bin/vault-ui` instead** — see § 5 for why (a rebuild changes the code-signing identity, and `~/Documents` is TCC-protected) and for the install step that copies the release there.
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

The plist runs the **built binary** at `~/.local/bin/vault-ui`, not the repo checkout — the frontend is embedded in the binary at build time. `make build` writes `~/Documents/workspaces/go/bin/vault-ui`; the launchd job runs a copy at `~/.local/bin/vault-ui` (see the TCC note in the vault's vault-ui Development Instructions for why). A `git pull` alone leaves the live board on the old code.

⚠️ **Never write that build output with a bare `go build`, and never build into it from a feature worktree.** `frontend/dist` is git-ignored except `.gitkeep`, so a fresh worktree's dist is empty by design. `go build -o ~/Documents/workspaces/go/bin/vault-ui .` there embeds nothing, and the board then returns `{"detail":"Not Found"}` for `/` and every HTML route while `/api/*` keeps answering 200 — the API probes look healthy and the outage reads as a routing bug. `make build` is the only writer of the build output (it runs `types`, then `npm ci && npm run build`, then the Go build); dev builds go to a temp path, and the `assets/index-` probe under "Verify before you swap" is what catches a frontend-less build.

Unlike the other `bborbe` Go tools (`vault-cli`, `dark-factory`, …), which are `make install` → `go install` CLIs with no service attached, vault-ui is a long-running launchd service: there is a process to replace, so an upgrade has two steps, not one.

**Build from the released tag, not from whatever the checkout is on.** `make build` builds the working tree, so on a dirty or stale checkout it ships something that was never released:

```bash
cd ~/Documents/workspaces/vault-ui
git fetch --tags
mkdir -p /tmp/vault-ui-build-X.Y.Z
git archive vX.Y.Z | tar -x -C /tmp/vault-ui-build-X.Y.Z
cd /tmp/vault-ui-build-X.Y.Z && make types frontend
GOPRIVATE=github.com/bborbe/vault-markdown go build -buildvcs=false \
  -ldflags "-X main.version=vX.Y.Z" -o /tmp/vault-ui-X.Y.Z .
```

The `-ldflags "-X main.version=vX.Y.Z"` is not optional. `git archive` extracts a tree with **no `.git`**, so `git describe` cannot resolve the tag and an unstamped build reports `devel` — the exact "is this the release?" question this flow exists to answer. `make build` computes `VERSION` for you, but only from a clean checkout sitting exactly on a tag; an archive has neither.

The build directory and the output binary are deliberately different paths: `tar -x -C` needs the directory to exist first, and a binary written into the tree it was built from is easy to mistake for a source file later.

`GOPRIVATE` is not decoration — the Makefile exports it for `github.com/bborbe/vault-markdown`, because `proxy.golang.org` and `sum.golang.org` still serve cached "not found" results for that module. A bare `go build` without it fails to resolve the dependency; `make build` would set it, but `make build` also writes to the live launchd path, which is the step being avoided here.

Building into a temp path also keeps the build off the live service: `make build` builds the working tree, so on a checkout that is not exactly at a release tag it produces a `devel` binary — not the release this flow is installing. The archive build is the released bytes.

**Verify before you swap.** First read the version off the artifact — this is the check the old flow could not do. Then run it on spare ports and probe it. `:9090` is the default admin port (`defaultAdminListen`, `pkg/factory/api.go`), so it has to be overridden as well or the run dies `bind: address already in use`:

```bash
/tmp/vault-ui-X.Y.Z --version                                  # expect vX.Y.Z
cd /tmp/vault-ui-build-X.Y.Z
VAULT_UI_LISTEN=127.0.0.1:18030 VAULT_UI_ADMIN_LISTEN=127.0.0.1:18031 \
  /tmp/vault-ui-X.Y.Z &
sleep 2
curl -s http://127.0.0.1:18030/ | grep -c 'assets/index-'   # expect >= 1
kill %1
```

The `&` is load-bearing: the binary serves in the foreground, so without it the probes never run. `kill %1` stops the throwaway instance — leave it running and the next upgrade's spare-port probe fails `bind: address already in use`.

**Then install and restart:**

```bash
cp ~/.local/bin/vault-ui /tmp/vault-ui-prev                  # rollback copy
mv /tmp/vault-ui-X.Y.Z ~/.local/bin/vault-ui
launchctl kickstart -k gui/$(id -u)/com.github.bborbe.vault-ui
```

`mv`, not `cp`: the destination is the executable the running service was started from, and `cp` truncates it in place, which macOS refuses with `Text file busy`. A rename swaps the directory entry, so the running process keeps its old inode and the next start picks up the new binary.

`cp` the previous binary out **first**: `mv` unlinks the old directory entry, so without the copy a rollback has nothing to rename back. To roll back, `mv /tmp/vault-ui-prev ~/.local/bin/vault-ui` and kickstart again.

**Verify the live board:**

```bash
ls -l ~/.local/bin/vault-ui                                   # mtime must be after the build
~/.local/bin/vault-ui --version                               # expect vX.Y.Z, never devel
curl -s http://127.0.0.1:8000/ | grep -c 'assets/index-'      # expect >= 1
curl -s http://127.0.0.1:8000/api/events | head -2            # expect "event: board"
```

`--version` is the identity check: it reads the tag the running binary was built from, so a release that landed on disk while the board kept serving the old build is visible in one line. The `assets/index-` probe stays as the embedded-frontend check.

No hard refresh is needed. Vite content-hashes the bundle filename (`assets/index-<hash>.js`), so a new deploy is a new URL and a stale tab fetches it. The old `app.js?v=…` token this page used to grep does not exist after the React cutover — a probe that still greps it returns nothing and reads as a failed upgrade.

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

- binary path wrong in the plist (`ls -l ~/Documents/workspaces/go/bin/vault-ui` should exist and be executable)
- `vault-cli` not in the `PATH` env var → `exec: "vault-cli": executable file not found`
- Port 8000 already in use → `lsof -i :8000`
- `config.yaml` missing or malformed

### Every page returns `{"detail":"Not Found"}` while `/api/*` works

The embedded frontend is missing: the binary was built without the frontend build — a bare `go build`, or a build from a worktree whose `frontend/dist` held only `.gitkeep`. Confirm:

```bash
strings -a ~/Documents/workspaces/go/bin/vault-ui | grep -c 'assets/index-'   # 0 = frontend not embedded
```

Fix: run `make build` from the main checkout, then restart the service. Rebuilding alone is not enough — the running process keeps the binary image it started with until it is restarted.

### `too many open files`

The watcher holds one file descriptor per watched page. Across every Obsidian
vault that is tens of thousands of descriptors, so a low per-process limit fails
the watch for whole directories and those vaults silently stop updating. The
binary raises its own soft limit at startup (`pkg/fdlimit`); check the actual
limit and the current descriptor count:

```bash
launchctl procinfo $(pgrep -f 'go/bin/vault-ui') | grep -i maxfiles
lsof -p $(pgrep -f 'go/bin/vault-ui') | wc -l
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
