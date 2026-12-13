# Release process

vault-ui releases through the maintainer fleet: `.maintainer.yaml` sets `release.autoRelease: true`, so once a PR merges to `master` with a non-empty `## Unreleased` section, the `github-releaser-agent` rewrites the heading, commits `release vX.Y.Z`, tags and pushes. The tag and the Release object are the bot's; attaching the signed assets is one local step (below).

## Attaching the signed assets — a local step

The Darwin binary is signed with the `bborbe local codesign` certificate from this Mac's login keychain, so that a `brew upgrade --cask` installs bytes whose designated requirement is still `identifier "de.bborbe.vault-ui" and certificate leaf = H"…"` — the thing TCC matches — instead of a `cdhash` that changes with every build. This repo is public, so the signing key is never a GitHub secret and there is no CI release job: `.github/workflows/release.yml` is deleted.

After the bot has published the tag and the Release, on the Mac that holds the key and on the tagged commit:

```bash
make release         # goreleaser release --clean: signs, uploads assets, pushes the cask
make release-check   # goreleaser release --snapshot --clean: builds and signs, publishes nothing
```

`scripts/release.sh` refuses before any build starts when the identity is absent from the login keychain or when `HEAD` is not tagged, so a release can never publish unsigned bytes. It takes both `GITHUB_TOKEN` and `HOMEBREW_TAP_TOKEN` from `gh auth token` — no second credential is stored. Signing happens in `scripts/sign-darwin.sh`, wired as a GoReleaser build hook, so the archive, `checksums.txt` and the cask `sha256` all describe the signed bytes.

The cask's postflight still strips `com.apple.quarantine`: the binary is signed but not notarized (no paid Apple Developer Program membership), so a quarantined copy would otherwise be blocked by Gatekeeper. Re-signing the installed Caskroom copy after install remains forbidden — the signature must come from the artifact.

## Verifying a release

`make release` reports success as soon as goreleaser exits, which is not the same as the release being complete. Check three things, in this order:

```bash
gh release view <tag> -R bborbe/vault-ui --json assets --jq '.assets[].name'
grep -m1 'version "' /opt/homebrew/Library/Taps/bborbe/homebrew-tap/Casks/vault-ui.rb
brew update && brew list --cask --versions vault-ui
```

1. **The assets are attached.** The tag must carry `checksums.txt` and all four archives (`vault-ui_{darwin,linux}_{amd64,arm64}.tar.gz`). A tag with no assets is the normal state between the bot's cut and `make release` — it means the local run has not happened yet, not that it failed.
2. **The tap cask moved.** `make release` pushes `Casks/vault-ui.rb` to `bborbe/homebrew-tap`; the push prints `remote: Bypassed rule violations … Changes must be made through a pull request.` because the tap's `master` carries a `pull_request` ruleset and the bot bypasses it — that is the established path, not a failure. Confirm the cask's `version` matches the tag.
3. **`brew update` before `brew upgrade --cask`.** The tap clone `brew` reads is `/opt/homebrew/Library/Taps/bborbe/homebrew-tap`, and it only advances on `brew update`; without it `brew upgrade --cask vault-ui` reports "already up to date" and installs nothing, which reads as a failed release.

Then confirm the installed binary is the signed one:

```bash
codesign -d -r- "$(brew --prefix)/bin/vault-ui"
# designated => identifier "de.bborbe.vault-ui" and certificate leaf = H"…"
```

A `cdhash` there means an unsigned release was installed — check that the tag you released contains the signing change, not just that it is newer.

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
