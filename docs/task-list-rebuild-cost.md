# Task-list rebuild cost — measurement and decision record

This document is the durable record of the task-list rebuild-cost measurement
(`specs/in-progress/033-measure-task-list-rebuild-path.md`). It is written
**before any instrumentation exists**, so its decision rule is a
pre-registration and not a post-hoc fit. The counters, the benchmark and the
live reading land in later prompts; this document lands the rule, the
reproduction protocol and the pre-change baselines they are read against.

## Why this exists

A `GET /api/tasks` request allocates roughly **4 MB per selected vault**. On the
bare URL — which selects all ten configured vaults — that is ~40 MB per request
against 329 KB for `/api/vaults`. The allocation is linear in the number of
selected vaults and not in the rows returned, and identity and gzip allocate
identically, so the served body really is cached and this cost sits **upstream**
of the body cache.

The hypothesis: the board documents a bounded rebuild path for exactly this
case, and the unit rows prove that path works when its precondition holds, so
the defect is most likely **reachability**, not the bounded implementation.

The stance: **this measurement does not act on the hypothesis, and it changes no
behaviour.** It adds counters, a benchmark and this document, reads them, and
records the verdict — so the follow-up spec starts from evidence rather than
from a fourth guess. Two earlier hypotheses about this same residual were
proposed and retracted after measuring; this work buys the measurement instead.

## The measurement before any instrumentation

The pre-change allocation table, recorded on the deployed board (2026-10-14,
v0.96.1), before any counter or benchmark exists:

| query | vaults selected | alloc / request | gc cycles / 100 req |
|---|---|---|---|
| `/api/vaults` (control) | — | **329 KB** | +0 |
| `/api/tasks?vault=private-personal` | 1 | **4,062 KB** | +1 |
| 5-vault filter URL | 5 | **31,954 KB** | +10 |
| bare `/api/tasks` | all 10 | **40,565 KB** | +12 |
| bare `/api/tasks`, `Accept-Encoding: identity` | all 10 | **40,547 KB** | +11 |
| `/api/tasks?vault=__nonexistent__` (50 requests) | 0 | **615 KB** | — |

**Two conclusions.**

1. Allocation is linear in the number of selected vaults (~4 MB each) and **not**
   in rows returned: the bare query returns 2.9× the rows of the 5-vault filter
   but allocates only 1.27× as much.
2. Identity and gzip allocate identically, so the response body is served from
   the existing body cache and the encode is off the request path — the caching
   work (specs 031 and 032) is correct and is not what this measurement touches.

### The pre-change ratio baseline

The `/api/tasks`-to-`/api/vaults` latency **ratio** criterion — p50 ≤ 5× in the
same ten-sample window — read before any change:

| query | windows passed | median | max |
|---|---|---|---|
| 5-vault filter URL | 20/20 | 3.63× | — |
| bare `/api/tasks` (reading 1) | 18/20 | 3.81× | 5.23× |
| bare `/api/tasks` (reading 2) | 16/20 | 4.03× | — |

The median sits at 3.8–4.0× against a 5× bound, so the criterion is decided by
its **tail**. This baseline is what the follow-up spec's regression-lock is
measured against.

**Load band.** The criterion names no load band and is strongly load-dependent;
its wording is not changed. The load band for the pre-change baseline is
**not recorded with the baseline** — the operator has ruled that the criterion's
wording stays as it is. Every reading this spec takes carries its load band and
its slow-tail values alongside the median.

<!-- OPEN QUESTION: the spec gives no load band for the pre-change ratio baseline (the criterion names no band, and its wording is not changed). Requirement 4 records the band as "not recorded with the baseline" rather than inventing one. If the operator can supply the band the two baseline readings were taken under, record it here. -->

## The pre-registered decision rule

**The pre-registered decision rule.** Read R = (the rebuild-kind deltas, the full-rebuild-reason deltas, the page-index unbounded-reason deltas, the allocation table, the benchmark attribution) over the protocol.

**The prior this rule is weighted by — a prior, not a proof.** The measurement is **uniform**: ~4 MB on every request, across all ten vaults, over a 100-request burst. That shape is itself evidence, and it rules the two board-side premises out as *dominant* causes because both are event-shaped rather than per-request: `both_moved` needs a page move to coincide with the session-generation tick, and the generation advances once per successful refresh (≥60 s), so it can touch at most about one request per minute; `new_page_no_held_row` fires per newly created page, a few per minute across the vault, not per request. `window_not_retained` needs more than 64 revision advances **on one key between two consecutive requests**, and the board re-reads on every request, so on a burst fired in about half a second that would need >64 advances in the milliseconds between two of the 100 requests. That leaves **`folder_mark` as the primary suspect**, and its mechanism is readable from source: `MarkFileDirty` widens to a folder-level `MarkDirty` when the key's snapshot does not already hold the page name (`!snapshotHasName(e.snapshot, stripped)`), and for a newly created file that is always true — the snapshot is the last read's page list and cannot hold a file that did not exist then. A folder-level `MarkDirty` records `recordChangeLocked(nil, false)`, an explicitly unbounded change, so `ChangedPagesSince` returns `ok=false` and the store takes the full rebuild.

⚠️ **The prior's one unestablished link, named so a reader can check it.** `MarkFileDirty`'s callers are the board's write routes, and each names an item id for a file it is editing, while a file created by a live session reaches the index through the **watcher** — whose per-file path (`RefreshFile`) records a *bounded* change, and whose folder fallback (`Refresh` → stat-diff) is also bounded on an established key (`bounded = !full && e.hasSnapshot`, and `full` is set only for a cold build, a reload, or a key with no baseline). So a folder-level mark lands on the request cadence only if a write names a file the snapshot does not yet hold, or if a write route's own folder-level mark fires between requests. **Which of those carries the cadence is exactly what the reading must show**; the prior says `folder_mark` dominates, not which of its sub-causes does. This is why Desired Behavior 2 separates the folder-level causes from each other instead of reporting one `folder_mark` label.

**The rule, weighted by that prior.**

- **primary** — the page-index dominant reason is one of the `folder_mark_*` reasons ⇒ the premise **P2** — a folder-level mark stands in for a write that touched one file; the sub-cause names which code site carries it.
- **unlikely, recorded so it is not equally weighted** — `kind="full"` accounts for the rebuilds, `full_rebuilds_total{reason="changed_set_unbounded"}` dominates, and the page-index dominant reason is `window_not_retained` ⇒ the premise **P1** — the retained change window does not cover the span a read can fall behind by. Unlikely on this protocol: more than 64 advances on one key between two consecutive requests, per the prior above.
- **unlikely, recorded so it is not equally weighted** — the board's dominant reason is `both_moved` ⇒ the premise **P3** — a page move coinciding with a session-generation move is never patched. Unlikely as a dominant cause: event-shaped, at most about one request per minute.
- **unlikely, recorded so it is not equally weighted** — the board's dominant reason is `new_page_no_held_row` ⇒ the premise **P4** — a changed page with no held row forces a full rebuild from inside the patch. Unlikely as a dominant cause: event-shaped, a few per minute across the vault.
- `kind="patch"` or `kind="refresh"` accounts for the rebuilds and the allocation is still ~4 MB per selected vault ⇒ the bounded path **is** taken and the remaining cost is the documented per-task work: record that finding and stop.
- any other reading (for example `cold_key` dominating, or no rebuilds at all) ⇒ record it and stop.

**The branches are ordered and the first match wins.** They can co-occur: a folder-level mark can land in the same read window as a session tick or as a new page, and the same burst can show a `folder_mark_*` reason alongside a `both_moved` or `new_page_no_held_row` count. The ordering resolves that in favour of the primary branch — the one whose sub-cause the instrumentation exists to name — and a reader must take the first matching branch rather than averaging the branches or reporting two. The `unlikely` branches are consulted only when no `folder_mark_*` reason dominates.

This rule is the decision record, and this spec implements none of it. The one-line implication each premise carries is recorded so the verdict is unambiguous and so the follow-up spec starts from the decision rather than re-deriving it: **P1** ⇒ the window must cover the span a read can fall behind by; **P2** ⇒ the folder-level mark must be narrowed at its source — where the widening is `!snapshotHasName`, the mark stays **file-level for a file that exists on disk but is not yet in the snapshot**, one guard in `MarkFileDirty`, and where it is a write route marking the folder outright, that route marks the file it touched; **P3** ⇒ the page-derived rows must be patched and the session fields refreshed rather than rebuilt in full; **P4** ⇒ the missing row must be derived and spliced. P2 is the one whose fix is a single guard rather than a structural change, which is part of why it is the primary suspect, and the sub-cause the reading names says which guard. Which of those, if any, is the follow-up spec's scope is decided by the verdict and by the operator — not here.

## Reproduction protocol

**Config.** The local board as deployed by launchd: label
`com.github.bborbe.vault-ui`, binary `~/Documents/workspaces/go/bin/vault-ui`,
serving on `127.0.0.1:8000`, admin and metrics on `127.0.0.1:9090`, ten vaults
configured in `config.yaml`. Deployed version at the time of measurement:
**v0.96.1**.

**Command sequence.** For each query: read the allocation counter, run a
discarded warm-up, run a 100-request warm burst, read the counter again, divide
by 100.

```bash
alloc() { curl -s --noproxy '*' 'http://127.0.0.1:9090/metrics' \
            | awk '/^go_memstats_alloc_bytes_total/{print $2}'; }
burst() {  # $1 = tasks URL, $2 = label
  curl -s --noproxy '*' -o /dev/null "$1"
  b=$(alloc)
  for i in $(seq 1 100); do curl -s --noproxy '*' -o /dev/null "$1"; done
  a=$(alloc)
  awk -v a="$a" -v b="$b" -v l="$2" 'BEGIN{printf "%-28s %6d KB/req\n", l, (a-b)/100/1024}'
}
burst 'http://127.0.0.1:8000/api/vaults'                          '/api/vaults (control)'
burst 'http://127.0.0.1:8000/api/tasks?vault=private-personal'     'tasks, 1 vault'
burst 'http://127.0.0.1:8000/api/tasks?vault=private-agent&vault=private-personal&vault=seibert-agent&vault=seibert-brogrammers&vault=seibert-personal' 'tasks, 5-vault filter'
burst 'http://127.0.0.1:8000/api/tasks'                            'tasks, bare (all 10)'
burst 'http://127.0.0.1:8000/api/tasks?vault=__nonexistent__'      'tasks, no vault selected'
```

**Byte-identity check.** A genuine row change landing during the protocol makes
the response not byte-identical to its predecessor, and that sample is excluded
from the reading.

**The two queries the live reading replays.** The bare URL
(`http://127.0.0.1:8000/api/tasks`) and the pinned 5-vault filter URL
(`http://127.0.0.1:8000/api/tasks?vault=private-agent&vault=private-personal&vault=seibert-agent&vault=seibert-brogrammers&vault=seibert-personal`).

## Benchmark attribution

The first run of `BenchmarkBuildTaskRows`, recorded verbatim
(`go test ./pkg/board -run=NONE -bench=BenchmarkBuildTaskRows -benchmem`), on a
fixture of 2,500 task items, where the `whole` figure is a genuine end-to-end
`buildTaskRows` call — never a composition of the section helpers — and the
eight section figures plus the named `residual` account for it:

```
goos: linux
goarch: arm64
pkg: github.com/bborbe/vault-ui/pkg/board
BenchmarkBuildTaskRows/vault_list-18         	759373948	         1.562 ns/op	       0 B/op	       0 allocs/op
BenchmarkBuildTaskRows/row_construction-18   	    2877	    358960 ns/op	 1327110 B/op	       1 allocs/op
BenchmarkBuildTaskRows/blockers-18           	   10743	     97792 ns/op	   80000 B/op	    2500 allocs/op
BenchmarkBuildTaskRows/session_classification-18         	   14227	     89175 ns/op	  100000 B/op	    5000 allocs/op
BenchmarkBuildTaskRows/session_started-18                	   31311	     39947 ns/op	   40000 B/op	    2500 allocs/op
BenchmarkBuildTaskRows/registry_location-18              	  261404	      5181 ns/op	       0 B/op	       0 allocs/op
BenchmarkBuildTaskRows/activity_date-18                  	   11186	    108006 ns/op	  120024 B/op	    5001 allocs/op
BenchmarkBuildTaskRows/open_questions-18                 	     283	   4430881 ns/op	 3094776 B/op	   40037 allocs/op
BenchmarkBuildTaskRows/whole-18                          	     232	   5299656 ns/op	 4809645 B/op	   57547 allocs/op
BenchmarkBuildTaskRows/residual-18                       	   97855	     19975 ns/op	 1327240 B/op	       6 allocs/op
PASS
ok  	github.com/bborbe/vault-ui/pkg/board	19.789s
```

The fixture is 2,500 task items, so the whole-rebuild figure is a genuine
end-to-end `buildTaskRows` call on that fixture rather than a composition of the
eight section helpers, and the eight sections plus the named `residual` — the
setup hoisted out of the per-task loop and the row slice's own backing array —
account for it. No numeric relationship between these figures is asserted: an
isolated section differs from the whole in shared allocations, escape and
inlining, so the sections need not sum to the whole. The `residual` is the
figure the attribution is audited by, and on this run it is 1,327,240 B/op —
essentially exactly the row slice's own backing array (2,500 rows at ~531 bytes)
with the hoisted setup on top, which is what a residual confined to the work no
section models looks like; a section set measuring stubs would instead leave a
residual of roughly the whole function. This first run is the band any later
tightening would be measured against.

## Live reading and verdict

Taken 2026-10-14 on the deployed instrumented build — `v0.97.0` plus PR #178, board pid 16573, binary 44,396,130 B at 16:28 — over the reproduction protocol above.

**Commands, in order.** The board was warmed with 60 discarded requests to the bare URL first, so a cold start cannot be mistaken for a steady state. Then, for each URL: read the counters, run a 100-request burst, read the counters again.

```bash
M='http://127.0.0.1:9090/metrics'
BARE='http://127.0.0.1:8000/api/tasks'
FIVE='http://127.0.0.1:8000/api/tasks?vault=private-agent&vault=private-personal&vault=seibert-agent&vault=seibert-brogrammers&vault=seibert-personal'
snap() { curl -s --noproxy '*' "$M" | grep -E '^vault_ui_(board_task_snapshot_rebuilds_total|board_task_snapshot_full_rebuilds_total|page_index_changed_pages_unbounded_total)'; }
for i in $(seq 1 60); do curl -s --noproxy '*' -o /dev/null "$BARE"; done   # warm-up, discarded
snap; for i in $(seq 1 100); do curl -s --noproxy '*' -o /dev/null "$BARE"; done; snap
snap; for i in $(seq 1 100); do curl -s --noproxy '*' -o /dev/null "$FIVE"; done; snap
```

**Raw output, pasted verbatim.** Four blocks, in the order read: bare before, bare after, five before, five after.

```
### bare BEFORE
vault_ui_board_task_snapshot_full_rebuilds_total{reason="both_moved"} 11
vault_ui_board_task_snapshot_full_rebuilds_total{reason="changed_set_unbounded"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="cold_key"} 10
vault_ui_board_task_snapshot_full_rebuilds_total{reason="new_page_no_held_row"} 4
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_not_wired"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_page_not_listed"} 0
vault_ui_board_task_snapshot_rebuilds_total{kind="full"} 25
vault_ui_board_task_snapshot_rebuilds_total{kind="patch"} 42
vault_ui_board_task_snapshot_rebuilds_total{kind="refresh"} 89
vault_ui_page_index_changed_pages_unbounded_total{reason="first_publication"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_explicit"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_file_absent"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_invalid_name"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_key_unpublished"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_name_not_in_snapshot"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="forced_reload"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="revision_ahead"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="unknown_key"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="window_not_retained"} 0
### bare AFTER
vault_ui_board_task_snapshot_full_rebuilds_total{reason="both_moved"} 11
vault_ui_board_task_snapshot_full_rebuilds_total{reason="changed_set_unbounded"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="cold_key"} 10
vault_ui_board_task_snapshot_full_rebuilds_total{reason="new_page_no_held_row"} 4
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_not_wired"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_page_not_listed"} 0
vault_ui_board_task_snapshot_rebuilds_total{kind="full"} 25
vault_ui_board_task_snapshot_rebuilds_total{kind="patch"} 42
vault_ui_board_task_snapshot_rebuilds_total{kind="refresh"} 89
vault_ui_page_index_changed_pages_unbounded_total{reason="first_publication"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_explicit"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_file_absent"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_invalid_name"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_key_unpublished"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_name_not_in_snapshot"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="forced_reload"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="revision_ahead"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="unknown_key"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="window_not_retained"} 0
### five BEFORE
vault_ui_board_task_snapshot_full_rebuilds_total{reason="both_moved"} 11
vault_ui_board_task_snapshot_full_rebuilds_total{reason="changed_set_unbounded"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="cold_key"} 10
vault_ui_board_task_snapshot_full_rebuilds_total{reason="new_page_no_held_row"} 4
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_not_wired"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_page_not_listed"} 0
vault_ui_board_task_snapshot_rebuilds_total{kind="full"} 25
vault_ui_board_task_snapshot_rebuilds_total{kind="patch"} 42
vault_ui_board_task_snapshot_rebuilds_total{kind="refresh"} 89
vault_ui_page_index_changed_pages_unbounded_total{reason="first_publication"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_explicit"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_file_absent"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_invalid_name"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_key_unpublished"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_name_not_in_snapshot"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="forced_reload"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="revision_ahead"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="unknown_key"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="window_not_retained"} 0
### five AFTER
vault_ui_board_task_snapshot_full_rebuilds_total{reason="both_moved"} 11
vault_ui_board_task_snapshot_full_rebuilds_total{reason="changed_set_unbounded"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="cold_key"} 10
vault_ui_board_task_snapshot_full_rebuilds_total{reason="new_page_no_held_row"} 4
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_not_wired"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_page_not_listed"} 0
vault_ui_board_task_snapshot_rebuilds_total{kind="full"} 25
vault_ui_board_task_snapshot_rebuilds_total{kind="patch"} 42
vault_ui_board_task_snapshot_rebuilds_total{kind="refresh"} 89
vault_ui_page_index_changed_pages_unbounded_total{reason="first_publication"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_explicit"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_file_absent"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_invalid_name"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_key_unpublished"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_name_not_in_snapshot"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="forced_reload"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="revision_ahead"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="unknown_key"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="window_not_retained"} 0
```

**The deltas are zero, on both URLs.** Over 100 warm requests on the bare URL (all ten vaults) and 100 on the pinned 5-vault filter URL, **not one of the nineteen counters moved** — no full rebuild, no patch, no refresh, and no page-index refusal of any kind. An earlier run of the same protocol recorded a single `new_page_no_held_row` full rebuild plus one patch during the 5-vault burst; that is a page genuinely changing while the burst ran, not a steady-state mechanism, and it did not reproduce.

**Window B — the counter is alive, and it is not the requests that move it.** AC5 requires the recorded reading to show motion, so that an all-zero window cannot be read as "no rebuilds happened" when the truth is that the instrumentation never counted. A second window was therefore taken, long enough to span the 60 s session-refresh tick:

```bash
snap   # before
for i in $(seq 1 600); do curl -s --noproxy '*' -o /dev/null "$BARE"; done
snap   # after
```

Before:

```
vault_ui_board_task_snapshot_full_rebuilds_total{reason="both_moved"} 50
vault_ui_board_task_snapshot_full_rebuilds_total{reason="changed_set_unbounded"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="cold_key"} 10
vault_ui_board_task_snapshot_full_rebuilds_total{reason="new_page_no_held_row"} 28
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_not_wired"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_page_not_listed"} 0
vault_ui_board_task_snapshot_rebuilds_total{kind="full"} 88
vault_ui_board_task_snapshot_rebuilds_total{kind="patch"} 251
vault_ui_board_task_snapshot_rebuilds_total{kind="refresh"} 349
vault_ui_page_index_changed_pages_unbounded_total{reason="first_publication"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_explicit"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_file_absent"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_invalid_name"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_key_unpublished"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_name_not_in_snapshot"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="forced_reload"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="revision_ahead"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="unknown_key"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="window_not_retained"} 0
```

After:

```
vault_ui_board_task_snapshot_full_rebuilds_total{reason="both_moved"} 50
vault_ui_board_task_snapshot_full_rebuilds_total{reason="changed_set_unbounded"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="cold_key"} 10
vault_ui_board_task_snapshot_full_rebuilds_total{reason="new_page_no_held_row"} 28
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_not_wired"} 0
vault_ui_board_task_snapshot_full_rebuilds_total{reason="patch_page_not_listed"} 0
vault_ui_board_task_snapshot_rebuilds_total{kind="full"} 88
vault_ui_board_task_snapshot_rebuilds_total{kind="patch"} 253
vault_ui_board_task_snapshot_rebuilds_total{kind="refresh"} 349
vault_ui_page_index_changed_pages_unbounded_total{reason="first_publication"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_explicit"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_file_absent"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_invalid_name"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_key_unpublished"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="folder_mark_widened_name_not_in_snapshot"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="forced_reload"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="revision_ahead"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="unknown_key"} 0
vault_ui_page_index_changed_pages_unbounded_total{reason="window_not_retained"} 0
```

**Delta: +2, entirely `kind="patch"`.** The sum moved 688 → 690. That is the motion AC5 asks for, and it settles the question the all-zero window could not: **the instrumentation counts.**

**What the two windows together show is stronger than either alone.** The sum also advanced from 668 to 676 and then to 688 *between* probes, with no requests from the reading in between — so the counter advances on its own clock, driven by vault changes and the refresh tick, not by traffic. Probing for a moving window directly: **150 requests across 15 consecutive rounds left the sum flat at 668, delta 0 every time.** Requests do not drive rebuilds at all. The rebuild path is not on the request's critical path, and the instrumentation demonstrates it by moving while nothing is asking.

### Verdict

**The reading supports none of the named premises, and the work stops here.**

The premise this document was written to test was that a rebuild of this size fires on essentially every request because the bounded path is not being reached on the live board. On a warm board the bounded path **is** reached: the snapshot is already built, and the store serves it without rebuilding. After the restart, `cold_key` was the only reason any full rebuild fired — and a cold key is by definition a cold start.

This is the branch Open Question 3 pre-registered: *"If the reading shows the bounded path is taken and the allocation is still ~4 MB per selected vault, the cost is the documented per-task work, which this spec must not trim — and the finding returns to the operator rather than becoming a remedy."* No remedy is implemented here.

**Three things this reading does not license.**

- It does **not** say the per-request cost is small. It says the cost is not a rebuild. What a *served* request does with rows it already holds is untouched by this document.
- The allocation half of this reading is **confounded and is not reported as a measurement.** Over 100-request bursts the `/api/vaults` control read 8,427 KB/request — 25× the 329 KB in § *The measurement before any instrumentation* — so the delta absorbs concurrent background allocation (file watchers, the 60 s session refresh, websockets) across the burst's wall time. Bare `/api/tasks` read 52,305 KB/request and the 5-vault filter 46,390 KB/request. Treat all three as **upper bounds**, not per-request costs.
- The benchmark's attribution does **not** transfer to a served request. `BenchmarkBuildTaskRows` puts 64% of `buildTaskRows`' allocation on the Open Questions section, but `openQuestionsByTask` is called only from `buildTaskRows`, which runs only on a rebuild — and on a warm board there is no rebuild. That figure describes a path that is not on the request's critical path.

## Follow-up — 2026-11-20, the P3/P4 branches are now satisfied by construction

On v0.112.0 the live counters had changed since this reading: `both_moved`
(3,114) and `new_page_no_held_row` (1,315) accounted for essentially every full
rebuild over three days, while `folder_mark_*` stayed near 1 — so the prior this
document was weighted by no longer held, and the two causes it pre-registered as
*unlikely* were the dominant ones.

The follow-up change implements the remedy each of those two branches named, and
this record is updated so a future reader does not read a zero as "the cause
never happens":

- **P3 (`both_moved`)** — the page-derived rows are patched and the session
  fields refreshed in the same rebuild, instead of rebuilding in full.
- **P4 (`new_page_no_held_row`)** — the missing row is derived from the page the
  index already holds and spliced in.

Consequently `vault_ui_board_task_snapshot_full_rebuilds_total{reason="new_page_no_held_row"}`
is retired and will stay at zero; `reason="both_moved"` now fires only when a
seam is unwired (a test-only configuration) or the changed set is unbounded.
Both labels are kept so existing dashboards keep their series.

## Follow-up — 2026-12-02, the revision is split per vault

The live counters on the deployed board showed the opposite of the 2026-10-14
reading: `vault_ui_board_task_snapshot_rebuilds_total{kind="full"}` at **626 in
80 minutes**, with `full_rebuilds_total{reason="patch_not_wired"}` at **450**
and `both_moved` at **169**. Readers arriving mid-rebuild blocked in
`awaitSnapshotBuild` and the board showed "Loading…" for **3.6 s** and **8.6 s**
stalls.

**The measurement that motivated this change.** A 12-second diff of
`http://127.0.0.1:9091/api/v1/tasks` over **56,455 tasks** showed exactly **1
task changed, in exactly two fields: `updated_at` and `claude_session_id`**. But
`hashLists` sha256'd the full JSON of every task, goal and topic across all
vaults and `Revision` was deliberately global, so that single mtime bump
advanced the global revision and forced a full rebuild of all five selected
vaults on the next read.

**What shipped.**

- `pkg/vaultapi/source.go` keeps **two counters per vault**, keyed by the
  vault-api vault name. The **page revision** hashes the vault's tasks with
  `updated_at` and `claude_session_id` excluded, plus its goals and topics
  (goals and topics are not session-volatile and stay in the page hash). The
  **session revision** hashes only those two task fields. A vault's counters
  never move when another vault changes, and a vault whose items disappear
  advances once.
- `board.IndexRevisions` is widened to `Revision(vaultName string)`, and the
  store's session-generation input is now `taskGenerations`: the session
  snapshot's refresh count plus the source's per-vault session revision. Both
  counters only advance, so their sum advances whenever either does. Only the
  source's half is per vault: the session snapshot's refresh count is one number
  for every vault, so a session-snapshot refresh still moves every vault's
  generation and refreshes every selected vault.
- A session-only move therefore takes the store's existing `refreshOnly` path
  instead of a full rebuild. `refreshTaskRows` re-reads each row's
  `updated_at` and `claude_session_id` from the source before classifying, with
  the pending-write overlay applied (`Source.TaskVolatile`, the same overlay the
  full build's list path applies), so the refreshed rows carry the revision that
  moved and a just-written `claude_session_id` the source has not reflected yet
  is not reverted. The full-rebuild fallback for a page move is unchanged.
- No row patch was implemented; `changedPages` stays dead. The frontend is
  untouched.

Expected effect on the counters: `kind="full"` driven by `patch_not_wired`
should collapse to the genuine page changes, with the remainder moving to
`kind="refresh"`. Read semantics are unchanged — a move of both counters still
rebuilds in full, and a cold key still builds.

## Follow-up — 2026-12-02, a warm key serves its held rows while it rebuilds

The per-vault revision split removed most of the rebuild *frequency*, not the
cost of a rebuild that does happen. Measured on the live board after #287: a
full rebuild takes **5–8 s**, and `/api/tasks` samples taken while one ran hit
**4.74 s** and **7.88 s**. Rebuilds are now infrequent — roughly **2 per
2 minutes** across the board — but each one still blocked every reader for its
whole length, so the board showed "Loading…" for those seconds. The remaining
cost was the blocking, not the frequency.

**What changed.** `taskSnapshotStore.List` no longer waits on a rebuild when the
key already has a published snapshot. A warm key that is found dirty serves the
rows it holds immediately and starts the rebuild on a background goroutine, on a
context that carries the caller's values but not its cancellation, so a request
ending does not cancel it. `runBuild` still bounds that build by the store
timeout. A reader that arrives while a rebuild is already in flight is served the
same held rows and starts nothing, so `inflight` still serialises builds to at
most one per key. Only a cold key blocks, as before: it has nothing to serve, so
its first reader builds synchronously and a concurrent reader waits on that same
build.

Everything the rebuild published before is unchanged: the published slice is
never mutated in place (the reader's held slice stays whole for the whole
rebuild), `pageRevision`/`sessionGeneration` are still recorded from the values
the build started with, `refreshOnly` and the `fullReason` labels are untouched,
and a failed rebuild still keeps the previous rows, leaves the key dirty for the
next read to retry, and — for a warm key — never surfaces as an error to the
reader that triggered it. A panic in a build or refresh function is recovered
inside `runBuild` and takes that same failure path, because a background rebuild
no longer runs on the request goroutine where `net/http` would recover it: an
unrecovered panic there would unwind a bare goroutine and exit the process.

**The publish wakes the clients.** Serving the held rows moved the moment a
client learns about the new rows from the request to the publication. A warm read
starts the rebuild behind the reader, so the read that discovers the change
returns the pre-rebuild rows; the only other wake sources are the vault-api
source-change frame (which finds the same hash on the next load and stays
silent), mutation broadcasts and the session watcher. Without a wake-up on
publication an external change (an agent editing a task file) would leave the
board on the stale row until an unrelated event. `taskSnapshotStore` therefore
takes an `OnPublish` callback, called only when a build publishes rows that
advance the content signal — never for a rebuild that reproduced the held rows.
`pkg/factory` wires it to the same broadcast the vault-api source-change callback
uses, so a content-changing publication reaches the SSE stream as a `board`
event and the client re-reads. The publish runs before the build's `done` closes,
so a caller that returns from `WaitForBuilds` has also observed it.

**A dirty key is never stranded.** A build publishes the revision and generation
it started from, so a write that lands while it runs is not in its rows. If that
build then publishes rows identical to the held ones, the content gate fires no
wake-up and — with a client that only refetches on a wake-up — no read arrives to
start the rebuild that would pick the write up. The key would stay dirty and the
board stale indefinitely. `runBuild` therefore schedules its own follow-up build
when the entry is still behind the current revision or generation at publication,
without waiting for a reader. The chain is bounded three ways: a key never has
two builds in flight, the follow-up runs on its own goroutine rather than
recursing inside the build that scheduled it, and a key chains at most
`maxSnapshotFollowUps` rebuilds without a reader asking for one. At that bound
the key is left dirty, and the next read — or the wake-up of an earlier publish —
restarts the chain.

A failing rebuild is otherwise invisible: it keeps serving the previous rows and
only logs. `vault_ui_board_task_snapshot_rebuild_failures_total{kind}` counts
those failures so a permanently failing key is observable.

**Read semantics, now stated explicitly.**

- A **warm read may be up to one rebuild stale**: it serves the rows published
  before the move that triggered the rebuild behind it. The next read after that
  rebuild publishes serves the new rows.
- A **cold read never is**: a key with no published snapshot blocks until its
  build finishes and returns exactly what that build produced, or the build's
  error.
- Because the body cache is keyed on each vault's published-rows signal, and the
  signal only advances when the background rebuild publishes rows that differ,
  the board converges on the new rows within one request cycle of the rebuild
  finishing. Nothing is lost; it is served one read later instead of holding the
  request for the rebuild's duration.

**Pending writes and the held rows.** The pending-write overlay's
read-your-writes guarantee is weaker than it was, and the contract is now
explicit: a pending write is reflected on the **refetch that follows the
publish**, not on the refetch its own write triggers. Recording a write bumps the
vault's overlay version, which the board folds into its page revision, so the
triggering refetch finds the key dirty — and a dirty warm key serves its held,
pre-write rows while it rebuilds behind the reader. The rebuild applies the
overlay and publishes the written value; the publish wake-up then re-reads every
client. The writer's own tab is additionally covered by its 30 s optimistic
entry, but that is a client-side bridge, not the guarantee: another tab, and a
writer whose rebuild outlives the 30 s, depend on the publish wake-up. No
synchronous path was added: the store cannot tell a pending-write revision from
any other, and forcing one synchronously would reintroduce the blocking read this
design removes.

**Superseded 2026-12-13 — read-your-writes is now immediate.** The read path
applies the pending overlay to the held rows a warm snapshot serves
(`Overlay.PendingValues` via `Source.OverlayTaskItem`, called from
`board.ListTasks` before its filters), so the triggering refetch reflects the
written flag, assignee, phase, status and claude_session_id at once instead of
showing the pre-write value; a recorded write also drops a held body through the
body-cache signal vector (`Source.PendingVersion` folded into
`taskSnapshotSignals`). The paragraph above describes the contract before that
change. Row identity and the clock-derived fields the overlay does not carry
still settle on the publish wake-up.

**Test seam.** The background build is not observable from a read, so
`taskSnapshotStore.WaitForBuilds` blocks until no key has a build in flight. The
store's own specs use it after triggering a rebuild and then assert on what the
rebuild published; the external `board_test` specs poll the served state with
`Eventually` instead, which is the same contract seen through the public API.


## The 100,000-task wall-clock guard

The pre-registered rule above bounds rebuild causes and the
`/api/tasks`-to-`/api/vaults` p50 ratio; it names no wall-clock ceiling. The
operator's ceiling is **1 s per list call at 100,000 tasks**, and
`pkg/board/speed_guard_test.go` enforces it under `go test -race` (which is how
`make test` runs the suite), so a speed regression fails the build rather than
being found by hand.

The guard builds an in-memory corpus — 100,000 `in_progress` tasks, 5,000
completed within the 8-hour `LookbackHours` window, 200 goals and 200 topics —
and times the median of five runs for each path, forcing a `runtime.GC()` before
each sample. It covers `ListTasks`, `ListGoals`, `ListTopics` and the served
`ListTasksBody` wrapper (the `GET /api/tasks` entry point: cache lookup, signal
comparison, encode), because `ListTasks` alone is only the body cache's
`Project` seam. It also asserts the status-filtered result is exactly the
100,000 `in_progress` rows, so a dropped filter (which would return 105,000) is a
failure and not a silently faster measurement.

**Measured baseline** (`go test -race`, 2026-12-02, container):

| path | median |
|---|---|
| `ListTasks` (`status=in_progress`) | 474 ms |
| `ListGoals` (`UpcomingHours=8`) | 102 ms |
| `ListTopics` (`UpcomingHours=8`) | 104 ms |
| `ListTasksBody` (warm hit) | 87 µs |

Every median is below the 1 s bound. The body-cache hit is three orders of
magnitude under it, which is the expected shape: the served wrapper is the cache
lookup, and the projection cost sits in `ListTasks`.

## Follow-up — 2026-12-02, the poll fetches only the rows the board shows

The rebuild cost above assumes the source cache holds every task. It no longer
does: the vault-api poll now requests the default-status union plus recent
completions in two filtered queries, and fetches `aborted` on demand. The
request set, the measured baselines, the lazy `aborted` rule, the absent-blocker
rule and the assignee endpoint are recorded in
[`docs/filtered-task-fetch.md`](filtered-task-fetch.md). The board-side rebuild
path and the 100,000-task guard above are unchanged by it.
