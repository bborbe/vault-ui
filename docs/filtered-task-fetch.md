# Filtered task fetch — request set, baselines and lazy views

This is the durable record for spec 042 ([[042-filtered-task-fetch]]): what the
board's full vault-api load requests, the measured size of each query, and the
rules that keep every status view correct now that the load no longer holds the
whole corpus.

## The full load's two task queries

Each full load (`Source.poll`, `pkg/vaultapi/source.go`) issues exactly two
`GET /api/v1/tasks` requests and no unfiltered one:

1. **Default-status union**

   ```
   GET /api/v1/tasks?status=todo&status=next&status=in_progress&status=hold&status=backlog&fields=<pollTaskFields>
   ```

2. **Recent completions within the Done window**

   ```
   GET /api/v1/tasks?status=completed&updated_since=<now-8h RFC3339>&fields=<pollTaskFields>
   ```

`Source.completedLookback` (8 h) is the window, mirroring `board.LookbackHours`.
The two item slices are merged and deduped by vault + id, with the newer
`updated_at` winning so a task reopened between the two non-atomic queries is
not rendered as completed. `pkg/vaultapi/source_filter_internal_test.go` pins
the request set with a recording client and `pkg/vaultapi/client_internal_test.go`
pins the wire shape (path and repeated `status` parameters).

The load logs each request URL at Info (`vault-api poll tasks: GET ...`), so the
filters and each load are observable from the operator's log.

If either query fails the load returns before swapping the cache: the previous
load's rows for **both** queries keep serving and `Unavailable()` reports true.
A half-swapped set is never published.

## Baselines

Measured 2026-12-02 against the live vault-api:

| view | rows | bytes |
|---|---:|---:|
| total corpus (unfiltered) | 56,552 | 35,175,349 |
| default-status union + completed within 8 h | — | 2,427,001 |
| `todo` | 0 | — |
| `next` | 2,268 | — |
| `in_progress` | 941 | — |
| `hold` | 173 | — |
| `backlog` | 397 | — |
| `aborted` | 7,421 | 4,373,982 |
| completed within 8 h | 306 | — |

The default poll therefore transfers under 5 MB, while `aborted` alone would be
4.37 MB — which is why it is not polled.

## Field projection (`fields=`)

Both poll queries and the `aborted` on-demand query now carry vault-api's
`fields=` projection (`pollTaskFields` in `pkg/vaultapi/source.go`) — the exact
25 JSON field names vault-ui's rendering path reads, comma-joined with no
spaces:

```
id,title,path,status,phase,assignee,goals,flag,vault,updated_at,blocked_by,claude_session_id,due_date,planned_date,defer_date,completed_date,priority,jira,mode,role,open_questions,stopped,stop_date,flag_set_by,flag_set_at
```

This requires a vault-api release that serves `fields=` (v0.69.0+); an older
server answers `400 unknown_filter`. `fields=` is a projection, never a filter:
the row set is untouched, and an unknown field name answers `400 unknown_field`
while an empty `fields=` answers `400 invalid_filter`.

Per-caller field mapping:

- `pkg/vaultapi/listop.go` `TaskListItem`: `title`, `status`, `assignee`,
  `priority`, `vault`, `defer_date`, `planned_date`, `due_date`,
  `claude_session_id`, `phase`, `updated_at`, `completed_date`, `goals`, `flag`,
  `flag_set_by`, `flag_set_at`, `stopped`, `stop_date`, `blocked_by`.
- `pkg/board/tasks.go` `taskPageFieldsFromSource`: `title`, `open_questions`,
  `jira`, `mode`, `role`.
- `pkg/board/tasks.go` `taskStatuses`: `title`, `status`;
  `pkg/board/topics.go` `sourceTaskNames`: `title`.
- `pkg/vaultapi/source.go` `TaskVolatile`: `title`, `updated_at`,
  `claude_session_id`; the pending overlay also reads `flag`, `assignee`,
  `phase`, `status`.
- `pkg/vaultapi/storage.go` `taskStorage`: `title`, `id`, `path` (its vault is
  the constructor field, not the row).
- `pkg/vaultapiread/task.go` `taskShow`: `title`, `status`, `phase`,
  `assignee`, `claude_session_id`, `vault`.
- `pkg/vaultapi/source.go` `hashVaults` hashes the whole `Task` (the page hash
  masks `updated_at` and `claude_session_id`; the session hash carries `title`,
  `updated_at`, `claude_session_id`).
- `pkg/factory/cleanup.go` `cleanupVaultOps.ListTasks` requests only
  `title,status,assignee,claude_session_id` — exactly the fields `cleanup.Item`
  is built from.

`task_type`, `stage` and `cluster` are on vault-api's `TaskItem` and on
vault-ui's `Task` struct but nothing in vault-ui reads them, so they are
deliberately excluded. `pkg/vaultapi/client.go` sets no default `fields`; each
call site owns its set.

Measured 2026-12-14: the open-status query was **3,775,028 B** across 4,616 rows
unprojected, and **3,007,195 B** projected — about a fifth smaller. A
`fields=id,title` probe of the same query returned 588,310 B, showing the
projection overhead is the remaining rendered fields rather than request
framing.

Event-stream consistency: `Source.ApplyRowChange` unmarshals a full vault-api
`TaskItem`; a projected polled row has zero `task_type`/`stage`/`cluster` while
a full event row carries them, which would make `taskPageChanged`'s
`reflect.DeepEqual` report a page change on every session-only update. The event
row is therefore normalized to the same projection (the three fields cleared)
before it is cached and compared, so a session-only event still takes the cheap
session refresh.

## Lazy `aborted`

`aborted` is excluded from the default poll and fetched per request when the
operator selects it (`Source.TasksForStatus`). The request is
`GET /api/v1/tasks?status=aborted&vault=<vault>&fields=<pollTaskFields>` and its
rows are derived and appended to the snapshot for that response only; the load
cache is untouched. Because the fetch is per request, a full load cannot empty
the Aborted view, and the rows are still present across any number of loads.

## Absent-blocker rule

A blocker that is absent from the polled set is treated as **resolved**: the
row's `Blockers` is empty and `Blocked` is false. Every open status is in the
default poll, so an absent blocker is terminal — it completed before the 8 h
window, or it no longer exists. This avoids a per-blocker lookup without
rendering a stale badge.

## Assignee endpoint

The assignee dropdown no longer walks the (now smaller) task snapshot, because a
name that appears only on a completed or aborted row would vanish. It reads
vault-api's `GET /api/v1/assignees?vault=<vault>` (`{"named": [...],
"has_unassigned": bool}`), narrowed to the selected vaults and unioned with the
pending-write overlay so an optimistic assignee write shows before the next load.

## See also

- [[Task-list rebuild cost]] — the board-side rebuild budget this fetch feeds.
- `docs/optimistic-writes.md` — the overlay the list path applies.
