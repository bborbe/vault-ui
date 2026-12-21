# Release process

vault-ui releases through the maintainer fleet: `.maintainer.yaml` sets `release.autoRelease: true`, so once a PR merges to `master` with a non-empty `## Unreleased` section, the `github-releaser-agent` rewrites the heading, commits `release vX.Y.Z`, tags, pushes and publishes the GitHub Release. The tag and the Release object are the bot's; the assets and the cask are built by GitHub Actions.

## Building the assets — the GitHub Actions workflow

`.github/workflows/release.yml` fires on `release: published` — deliberately not on tag push, so a bare tag never reaches the tap. It sets up Go and Node 22 (the goreleaser `before` hook runs `make types frontend`), runs GoReleaser (`release --clean`), attaches `checksums.txt` and the archives to the already-published Release, and pushes the generated cask to `bborbe/homebrew-tap` using `HOMEBREW_TAP_TOKEN` (a fine-grained PAT scoped to the tap only). Nothing is signed in CI: the archives hold an ad-hoc binary.

Signing happens at launch. The launchd agent's start script looks for a code-signing identity named `bborbe local codesign` in the login keychain. When it exists, the script copies `bin/vault-ui` to a per-process temp file (`vault-ui.signed.tmp.$$`, `cp -X`), removes `com.apple.quarantine` from the copy explicitly, refuses to publish a copy that still carries it, signs the copy as `de.bborbe.vault-ui`, verifies the signature with `codesign --verify --strict`, moves it to `bin/vault-ui.signed` and runs it. When it does not, the script runs `bin/vault-ui` and creates no copy.

The copy exists because macOS keys a Full Disk Access grant on the resolved executable path plus the signature. `bin/vault-ui` is a symlink into the versioned Caskroom, so its grant is lost on every upgrade even when the signature is stable; `bin/vault-ui.signed` is a real file at a fixed path. A failed signing keeps the previous signed copy — the old version, with its grant — and logs `vault-ui launch: signing failed`. The cask's postflight strips `com.apple.quarantine` because the released binary is not notarized; that strip runs after extraction, so a launch inside the window copies a quarantined binary — macOS re-applies the attribute to any copy of a quarantined file, `cp -X` included — which is why the start script removes it from the copy and never publishes a quarantined one.

## Verifying a release

The merge and the bot's tag are not the same as the assets being attached: check the workflow run, then the assets, then the cask, then the installed binary:

```bash
gh run list --workflow=release.yml --branch master --limit 1
gh release view <tag> -R bborbe/vault-ui --json assets --jq '.assets[].name'
grep -m1 'version "' /opt/homebrew/Library/Taps/bborbe/homebrew-tap/Casks/vault-ui.rb
brew update && brew list --cask --versions vault-ui
```

1. **The workflow run is green.** `gh run list --workflow=release.yml --branch master --limit 1` shows success for the post-merge commit. A failed run is visible there before the release looks broken at install time.
2. **The assets are attached.** The tag must carry `checksums.txt` and all four archives (`vault-ui_{darwin,linux}_{amd64,arm64}.tar.gz`). A tag with no assets means the workflow run has not finished or failed — not that a local step is pending.
3. **The tap cask moved.** The workflow pushes `Casks/vault-ui.rb` to `bborbe/homebrew-tap`; the push prints `remote: Bypassed rule violations … Changes must be made through a pull request.` because the tap's `master` carries a `pull_request` ruleset and the bot bypasses it — that is the established path, not a failure. Confirm the cask's `version` matches the tag.
4. **`brew update` before `brew upgrade --cask`.** The tap clone `brew` reads is `/opt/homebrew/Library/Taps/bborbe/homebrew-tap`, and it only advances on `brew update`; without it `brew upgrade --cask vault-ui` reports "already up to date" and installs nothing, which reads as a failed release.

Then, on a Mac with the signing identity, confirm the agent runs the signed copy of the new version:

```bash
codesign -d -r- "$(brew --prefix)/bin/vault-ui.signed"
# designated => identifier "de.bborbe.vault-ui" and certificate leaf = H"…"
"$(brew --prefix)/bin/vault-ui.signed" --version
grep 'vault-ui launch' ~/Library/Logs/vault-ui.log
```

A missing file means the identity was not found (`security find-identity -v -p codesigning`); an old version means the last signing failed.

## The scenario gate

**Before a PR is merged — not before a release is cut — `make e2e` must be green.**

The gate's placement follows from the release driver. vault-cli can gate `make install` because a human runs that step; dark-factory can gate prompt completion because the auto-release hangs off it. Here nothing human sits between merge and tag, so the last point at which a human is in the loop is the PR. A gate placed any later is not a gate.

```bash
make e2e                         # the gate — must exit 0
make run                         # serve it on :8000 for a manual look
```

`make e2e` builds the binary, serves it on a free port against a throwaway vault, and drives the two scenarios — `scenarios/001-board-views-and-filters.md` and `scenarios/002-task-mutations.md` — in a real browser. **It runs alongside the live board.** The harness reserves a free admin port (`e2e/harness.go` § `freePort`) and passes it as `VAULT_UI_ADMIN_LISTEN`, which `pkg/factory/api.go` honours over the default `:9090`, so nothing has to be stopped first. (This page said the opposite until 2026-12-04, from a spec-021-era claim that the admin port had no knob; the knob exists.)

A scenario that fails stops the merge: fix the regression, re-run `make e2e`. Do not merge with the suite red and do not narrow it to the files the diff touched — the board is one page, and a change to a filter or a column renders through code the diff did not name.

### Why a browser and not `make test`

`make precommit` runs `format vet test`, and none of it renders the page. The failure class this gate exists for is a render-time one: a caught render error reaches `showToast` plus a console line and nothing else, and an uncaught one leaves the page showing its last render — the `#ws-status` indicator reports WebSocket state, never render state, so a broken page reads as stale or dead. Both read as clean to a unit test. This is the same rule the development guide states for any served UI asset — precommit-green is not the page renders.

The suite lives in `e2e/` and is deliberately outside `precommit` and outside CI: it needs Chromium, so it is a PR-time command, not a pre-commit hook. The browser-free half (`freePort`, the fixture seeder, the config writer) does run under `precommit`, so a broken harness fails fast instead of silently skipping.

## What a scenario must carry

- `status: active` in frontmatter, and `Setup` / `Action` / `Expected` / `Cleanup` sections
- An `Expected` list whose every item is observable from outside — a rendered element, an API status, a console line — never an internal state
- A `⚠️` note when the scenario's coverage has a known hole, so the next reader does not mistake a green walk for full coverage

## Change history

**2026-11-13** — The gate became executable. `make e2e` now runs both scenarios in a real browser against a throwaway vault, so the page is no longer exercised by hand; the caveat that said the repo had no browser harness is gone, and the mechanism sentence in § Why a browser was corrected to what `app.js` actually does.

**2026-11-12** — Created. The repo had `docs/dod.md` and no release guide, and no `scenarios/` at all, so nothing in the tree told anyone to exercise the served page before shipping it. The two scenarios added with this page are the first ones; the harness that would make them scripted is filed separately.
