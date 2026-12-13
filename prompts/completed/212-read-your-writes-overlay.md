---
status: completed
created: "2026-12-13T15:17:27Z"
queued: "2026-12-13T15:17:27Z"
---

# Apply the pending-write overlay on the task-list read path

<summary>
- A read issued right after a board write returns the written flag, assignee, phase, status or session value, even while the task-list snapshot is still rebuilding.
- The board stops reverting a card to its pre-write state for a few seconds after the operator acts.
- The write is not undone by the server's own change notification, because the server's next read now agrees with it.
- A cached response is discarded when a write is recorded, so a warm body cache cannot serve pre-write bytes.
- Behaviour with no pending write is unchanged: every read renders exactly the rows it renders today.
</summary>

<objective>
Close the read-your-writes gap in the board's task-list read path, so a board write is never contradicted by the very next `GET /api/tasks` — even when that read is served from a warm snapshot that has not rebuilt yet.
</objective>

<context>
Read `README.md` and the design docs in `docs/` for project conventions (there is no `CLAUDE.md` in a worktree — it is gitignored).

The read path is: `GET /api/tasks` → `pkg/handler/api_tasks.go` `NewTasksHandler` → `board.ListTasksBody` → `taskBodyCache.Get` (keyed on `taskSnapshotSignals`) → on a miss, `board.ListTasks` → `taskSnapshotStore.List`, whose warm branch serves the rows it already holds and rebuilds behind the reader.

The pending-write overlay lives on `*vaultapi.Source` (`pkg/vaultapi/overlay.go`, `Overlay`). A successful board write records it via `Source.RecordPending`, and `Source.Revision` already folds `Overlay.Version` into the page revision so a write marks the snapshot dirty. But the overlay is applied only when a row is BUILT (`pkg/vaultapi/listop.go` `TaskListItem`), never when a warm snapshot SERVES held rows — that is the gap.

⚠️ Do not reuse `Overlay.Apply` on the read path. `Apply` is a CONSUMING read: when the value passed in already equals the pending value it drops the field and bumps the version (`pkg/vaultapi/overlay.go`, `Apply`). The snapshot's build path has already applied the overlay, so a second `Apply` on a built row would consume the entry on the first read of a rebuilt row; the next rebuild would then read the still-pre-write source with no entry and republish the pre-write row — the card reverts, which is exactly the bug this prompt closes. The read path needs a NON-consuming read.

Read these before writing:
- `pkg/board/tasks.go` — `ListTasks`, `taskSnapshotSignals`, `refreshTaskSnapshots`, `buildTaskRows`.
- `pkg/board/snapshot.go` — `taskSnapshotStore.List`, especially the warm-serve branch that returns `e.rows`.
- `pkg/board/taskbody.go` — `taskBodyCache.Get` and the `VaultSignal` vector it is keyed on.
- `pkg/vaultapi/source.go` — `RecordPending`, `Revision`.
- `pkg/vaultapi/overlay.go` — `Apply` (consuming), `Version`, `OverlayValues`, `PendingFields`, and the "Read-your-writes contract" doc comment.
- `pkg/board/snapshot_pending_internal_test.go` — the existing pending-write test exemplar; it builds over the real `vaultapi.NewListOperation`.
- `pkg/board/board_test.go` — `newHarness`, `h.build`, `fakeOps`/`fakeList`, and the `RecordPending` call near line 2093.
- `pkg/factory/api.go` — `opsProvider`, the production `Ops` wiring that applies the build-path overlay.
- `pkg/board/tasks_body_http_test.go` — the body-cache test exemplar.
- `docs/optimistic-writes.md`, `docs/page-index.md` (§ Task-list body cache), `docs/task-list-rebuild-cost.md` (§ Pending writes and the held rows).
</context>

<requirements>
1. In `pkg/vaultapi/overlay.go`, add a NON-consuming read beside `Apply`: `PendingValues(vault, kind, id string, values OverlayValues) OverlayValues` returns `values` with every still-pending field laid over it and never drops a field whose value already matches. It may still purge an expired entry, but it must do so exactly as `Version` does — bumping that vault's version — or not purge at all and leave it to `Version`, which every read path calls first via `Revision`; purging without the bump would leave a snapshot built while the entry was pending serving the written value until the source changed. Do not change `Apply`, `Record`, or `Version` — `Apply` stays the build path's consuming read.
2. In `pkg/vaultapi/source.go`, add `OverlayTaskItem(vaultName string, item ops.TaskListItem) ops.TaskListItem` beside `RecordPending`/`Revision`, returning the item with its pending fields laid over it via `PendingValues` (same `OverlayValues` fields the build path uses: `Flag`, `Assignee`, `Phase`, `Status`, `ClaudeSessionID`), keyed by `(vaultName, KindTask, item.Name)`. Do not mutate the caller's item.
3. Add `PendingVersion(vaultName string) uint64` on `*vaultapi.Source`, returning `s.pending.Version(vaultName)`.
4. In `pkg/board/tasks.go` `ListTasks`, apply `OverlayTaskItem` to each row's `row.item` before the status/phase/assignee/goal filters and the `visibleRow` call, so the filters and the rendered row both see the written value. Operate on the loop's `row` copy — never write into the snapshot's shared `rows` slice, which the store shares with every reader. Guard `b.source != nil` (the data-only test seam leaves it nil).
5. In `pkg/board/tasks.go` `taskSnapshotSignals`, append one `VaultSignal` per selected vault carrying `PendingVersion(vault.VaultName)`, under a distinct name that mirrors the existing `holdsSignalName` / `flaggedStatesSignalName` entries (`const pendingSignalName = "\x00pending-write"`, per-vault name `pendingSignalName + ":" + vault.Name`), guarded on `b.source != nil`. A recorded write must then move the signal vector so a held body is not served. Size the slice `2*len(selected)+2` so the per-vault pending entries and the two wrapper generations fit without a regrow.
6. Add a contract test in `pkg/board` that proves the overlay entry is not consumed by a read: call `OverlayTaskItem` twice on an item that already carries the pending value and assert `PendingVersion` does not move. Cover `PendingValues` directly in `pkg/vaultapi/overlay_internal_test.go` as well: record a write, read twice with the value already applied, assert the entry survives and `Version` is unchanged, and assert an expired entry is purged. Then drive a board whose `Ops` is backed by `vaultapi.NewListOperation(source, …)` (mirror `pkg/factory/api.go`'s `opsProvider`, not the `fakeOps` harness, so the build-path `TaskListItem` overlay actually runs): read once to publish the snapshot, record a pending write, read again, await the rebuild with `Eventually` on the served rows — `taskSnapshotStore.WaitForBuilds` is unexported and unreachable from `board_test`, and `docs/task-list-rebuild-cost.md` § Test seam documents `Eventually` as the external-test pattern — then read a third time, and assert the written value never reverts to the pre-write value. Also assert a query filtered on the written status returns the row, and a query filtered on the pre-write status drops it, proving the overlay runs before the filters. State the external test package (`board_test`) since `newHarness` lives there.
7. Add a Ginkgo spec in `pkg/board` proving the body-cache case: warm `ListTasksBody` for a query, hold the snapshot rebuild by blocking the board's `Ops` seam — a wrapper around `vaultapi.NewListOperation` whose `Execute` blocks on a channel — so the rebuild cannot publish (warm the snapshot first, then arm the block; do not add a new `board.Deps` field or an exported build hook for this), record a pending write, and decode the next `ListTasksBody`'s `Identity` JSON and assert the row's written field carries the new value — the held body was invalidated by the overlay version, not by a published rebuild. Model it on `pkg/board/tasks_body_http_test.go`.
8. Add a `## Unreleased` bullet to `CHANGELOG.md` describing the fix.
9. Reconcile the documentation this change makes false: append a dated follow-up to `docs/task-list-rebuild-cost.md` § "Pending writes and the held rows" superseding its claim that the triggering refetch still shows the old value; rewrite the `Overlay` type's "Read-your-writes contract" doc comment in `pkg/vaultapi/overlay.go` (~lines 90-103) rather than appending to it: delete the "Those held rows are pre-write, so the triggering refetch still shows the old value" claim and state the new contract — the triggering refetch overlays the held rows, so the five overlaid fields are read-your-writes immediately, while the publish wake-up still covers row identity and the clock-derived fields the overlay does not carry; and correct `docs/page-index.md` § Task-list body cache: its "What it is keyed by" and "When it is discarded" bullets say the body is keyed on the published-rows signals alone, which this change makes false — the vector now also carries each selected vault's pending-write version, so a recorded write drops the held body before any rebuild publishes; also note there that the decoded JSON differs in the pending-write window.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
- Do not change `Apply`, `Record`, or `Version` semantics; this is a read-path fix plus one new non-consuming read.
- Do not add a new timer, a new cache, or a rebuild trigger. The read path must not block on a rebuild.
- Do not touch `pkg/vaultapi/listop.go`'s build-time overlay, and do not change `frontend/` — the client's 30 s overlay stays as the bridge.
- Keep `ListTasks`'s row identity and filter behaviour; only the overlaid field values change.
- Follow the package's existing Go conventions: `errors.Wrapf` from `github.com/bborbe/errors`, Ginkgo/Gomega, no `fmt.Errorf`.
</constraints>

<verification>
`go` lives at `/usr/local/go/bin` in this container and is not always on `PATH`; run the command below with `export PATH=/usr/local/go/bin:$PATH` first.

export PATH=/usr/local/go/bin:$PATH && make precommit — must pass (`format vet test test-frontend`).
</verification>
