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
   GET /api/v1/tasks?status=todo&status=next&status=in_progress&status=hold&status=backlog
   ```

2. **Recent completions within the Done window**

   ```
   GET /api/v1/tasks?status=completed&updated_since=<now-8h RFC3339>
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

## Lazy `aborted`

`aborted` is excluded from the default poll and fetched per request when the
operator selects it (`Source.TasksForStatus`). The request is
`GET /api/v1/tasks?status=aborted&vault=<vault>` and its rows are derived and
appended to the snapshot for that response only; the load cache is untouched.
Because the fetch is per request, a full load cannot empty the Aborted view, and
the rows are still present across any number of loads.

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
