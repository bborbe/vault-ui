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

## Open questions this spec must settle before approval

1. **`claude_session_started` is not obtainable from the named endpoints.** `pkg/mutations/topics.go:141` and `pkg/factory/cleanup.go:320` read `Fields["claude_session_started"]`, but `vaultapi.Topic` has no such field and `Client.Page` returns the body only. An empty marker routes an in-flight launch down the resume branch. Options: add a frontmatter read to the client, or accept the gap with the session-lifecycle cost named.
2. **Read cost.** `Show` is called from ~10 sites in `pkg/mutations/tasks.go`; over `Client.ListTasks` each becomes a full-list HTTP round-trip where today it is a local `FindTaskByName`. Settle whether that is acceptable or whether a by-name read endpoint is required.
3. **Not-found mapping.** `clearFailure` classifies `storage.ErrNotFound`; `vaultapi.Client` returns `vaultapi.NotFoundError`. The adapter must preserve the 404 path.

## Acceptance Criteria

- [ ] `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'` returns **0 lines**. Evidence: the command's stdout.
- [ ] A `vaultapi.Client` double drives `Show` and the returned `TaskDetail` carries `Name`, `Status`, `Phase`, `Assignee` and `ClaudeSessionID`.
- [ ] The same double drives `GoalShow` and `TopicShow`; their `EntityShowResult` carries `Name`, `Vault`, and every field the two named consumers read — including `claude_session_started`, per Open question 1.
- [ ] A row the client reports missing returns "not found, no error", so `clearFailure` still answers 404.
- [ ] `make test` and `make precommit` exit 0, summaries quoted in the PR body.

## Do-Nothing Option

Reads keep happening in-process; the parent goal's SC1 stays open.
