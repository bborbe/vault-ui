---
status: draft
---

# Scenario 003: flagged cards show claude-wrapper's state marker

Validates that the board joins claude-wrapper's flagged-states verdict to each flagged row and renders the matching marker, that running, excluded and unflagged cards render no marker, and that the marker falls back to **state unknown** when the wrapper is down or a family has not ticked.

⚠️ **Run by `make e2e`.** The Playwright suite in `e2e/` drives this scenario against a throwaway vault, stubbing claude-wrapper's `flagged-states` endpoint so no real wrapper is contacted. The browser never calls the wrapper directly — the read stays server-side — so the suite proves the full Go-to-JSON-to-React path. The sections below are the suite's specification; where the suite asserts less than a line here claims, that line is the gap to close, not a description of what runs.

## Setup

- [ ] `make build` run, and the board started against a vault containing flagged tasks in each wrapper state — one broken, one waiting, one waiting-on-operator, one running, one excluded, and one unflagged — so every marker and every absence has a card to render
- [ ] claude-wrapper reachable and its `flagged-states` endpoint answering for the vault — the suite substitutes a stub for this and points `CLAUDE_WRAPPER_URL` at it
- [ ] Browser console open — a render-time exception in the marker path reports itself as a connection problem, so the console is the only place the difference is visible

## Action

- [ ] Load the board with no query parameters
- [ ] Make the `flagged-states` endpoint answer `503`, and reload the board
- [ ] Make the endpoint answer `200` for a family with `ticked: false`, and reload the board

## Expected

- [ ] Each flagged card renders its matching marker: **broken** on the broken card, **waiting** on the waiting card, **waiting on you** on the waiting-on-operator card
- [ ] A running card renders **no** marker, an excluded card renders **no** marker, and an unflagged card renders **no** marker even though the wrapper classifies it — the card's own flag gates the marker
- [ ] When the endpoint answers `503`, every flagged card reads **state unknown** and none reads a classified state
- [ ] When the family has not ticked, every flagged card reads **state unknown** — an unticked family's rows are never trusted
- [ ] An unflagged card still renders no marker in both fallback cases

## Cleanup

Stop the server. The suite resets the stub to its healthy defaults after each spec and removes its temp directory; no wrapper state is written.
