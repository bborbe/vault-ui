---
status: draft
---

## Summary

- The board's read operations still read vault files inside its own process.
- This spec moves `Show`, `GoalShow` and `TopicShow` onto the vault-api client.
- It was split out of `factory-op-layer-through-vault-api.md`, which now covers the write path only.
- Two findings from that split are the whole reason this is separate: read cost, and a field the endpoints do not carry.

## Problem

`pkg/factory` builds `Show`, `GoalShow` and `TopicShow` from vault-cli's `ops.New*Operation`. Those read vault files through vault-cli's storage package inside vault-ui's process. vault-api already serves the list endpoints, but its client has no reader wired into `CreateOpSet`.

## Goal

The three Show operations are constructed from a vault-ui implementation over `vaultapi.Client`, returning the shapes `pkg/mutations` and `pkg/factory/cleanup.go` consume.

## Non-goals

- The write path — `specs/factory-op-layer-through-vault-api.md`.
- The nine daily-note operations, `Answer`, and `pkg/vaultapi` itself.
- Adding any vault-api endpoint.

## Open questions (settled below)

1. **`claude_session_started` is not obtainable from the named endpoints.** `pkg/mutations/topics.go:141` and `pkg/factory/cleanup.go:320` read `Fields["claude_session_started"]`, but `vaultapi.Topic` has no such field and `Client.Page` returns the body only. An empty marker routes an in-flight launch down the resume branch. Options: add a frontmatter read to the client, or accept the gap with the session-lifecycle cost named.
2. **Read cost.** `Show` is called from ~10 sites in `pkg/mutations/tasks.go`; over `Client.ListTasks` each becomes a full-list HTTP round-trip where today it is a local `FindTaskByName`. Settle whether that is acceptable or whether a by-name read endpoint is required.
3. **Not-found mapping.** `clearFailure` classifies `storage.ErrNotFound`; `vaultapi.Client` returns `vaultapi.NotFoundError`. The adapter must preserve the 404 path.

## Settled open questions

These three verdicts supersede the questions above. Each is settled against the code as it stands at `b0fdd2e`.

1. **`claude_session_started` is obtainable — no new endpoint.** `Client.Page` returns the raw page file: `Page.Content` (`pkg/vaultapi/client.go:91`) carries the file bytes verbatim, because vault-api's `LinkIndex.Page` → `readPageFile` returns `string(raw)`. The adapter parses the frontmatter out of `Page.Content` and sets both `Fields["claude_session_started"]` and `Fields["claude_session_id"]`. The question's premise — "`Client.Page` returns the body only" — was wrong. An empty marker is a defect, not a permitted state: it routes an in-flight launch down the resume branch.
2. **Serve `Show` from the `vaultapi.Source` cache, with a by-name `Client.Page` fallback.** Every consumer of the 13 `Show.Execute` call sites reads only `Name`, `Status`, `Phase`, `Assignee` and `ClaudeSessionID` — all present in the cached `vaultapi.Task` (`pkg/vaultapi/client.go:138-153`) — so a cache hit costs zero HTTP round-trips, no worse than today's local `FindTaskByName`. The cache is not complete: `aborted` is not in the polled set (`pkg/vaultapi/source.go:552`) and completed rows older than the 8-hour lookback (`pkg/vaultapi/source.go:86`) age out, so a miss falls back to a by-name `Client.Page`. No by-name list endpoint is required.
3. **A missing row classifies as `pageerr.ErrNotFound`.** `clearFailure` (`pkg/mutations/tasks.go:33`) and `showByName` (`pkg/mutations/mutations.go`) both classify vault-ui's own `pageerr.ErrNotFound`, not vault-cli's `storage.ErrNotFound` — PR #382 replaced that sentinel. `pageerr.Translate` maps **only** `storage.ErrNotFound` and wraps every other error as `read page` (`pkg/pageerr/pageerr.go`), so a `vaultapi.NotFoundError` passed through it would reach the routes as a **500**: the adapter maps `vaultapi.NotFoundError` to `pageerr.ErrNotFound` itself. That mapping is part of this change.

## Acceptance Criteria

- [ ] `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'` returns **0 lines** on the PR head. Evidence: the command's stdout. Baseline at `b0fdd2e`: 3 lines — `pkg/factory/factory.go:92`, `pkg/factory/show_adapter.go:41,46`.
- [ ] A `vaultapi.Client` double drives `Show` and the returned `TaskDetail` carries `Name`, `Status`, `Phase`, `Assignee` and `ClaudeSessionID`, each asserted against its own distinct, non-zero fixture value.
- [ ] The same double drives `GoalShow` and `TopicShow`; their `EntityShowResult` carries `Name`, `Vault`, `Fields["claude_session_id"]` and `Fields["claude_session_started"]` — the last parsed out of the page frontmatter, so an adapter that hardcodes it empty fails.
- [ ] A row the client reports missing classifies as `pageerr.ErrNotFound`, so `clearFailure` still answers 404; `showByName` returns `found=false, nil` on the same input.
- [ ] `make test`, `make precommit` and `make e2e` exit 0, summaries quoted in the PR body. `make e2e` is the repo's pre-merge gate (`docs/release-process.md`) and runs outside both `precommit` and CI.

## Do-Nothing Option

Reads keep happening in-process; the parent goal's SC1 stays open.
