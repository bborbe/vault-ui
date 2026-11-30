---
status: completed
spec: [041-deferred-rows-sink-to-column-bottom]
summary: Changed the shared deferVisibility rule so a row deferred beyond the upcoming window is emitted as visible+deferred instead of hidden, carried deferred (and defer_date for topics) onto all three wire structs, updated stale comments, added/updated Go tests for tasks, goals and topics including the window-widening flip, and added a CHANGELOG entry.
execution_id: efc30547-8d4a-5213-8935-f0ce621d8ebc-exec-192-spec-041-deferred-rule-and-wire
dark-factory-version: dev
created: "2026-11-30T13:24:33Z"
queued: "2026-11-30T13:47:17Z"
started: "2026-11-30T13:47:21Z"
completed: "2026-11-30T13:55:45Z"
branch: dark-factory/deferred-rows-sink-to-column-bottom
---

<summary>
- A row deferred beyond the upcoming window is no longer dropped: it stays on the board, marked as parked.
- Tasks, goals and topics all emit the same new "deferred" flag from one shared rule.
- The topic response gains the defer date the task and goal responses already carry.
- A row deferred inside the window is still marked "upcoming"; a past or absent defer is still plain and visible.
- Widening the upcoming window moves a parked row into the upcoming group instead.
- The existing "no defer" and "past defer" behaviour is unchanged and still asserted.
- The stale doc comments that describe the old "hide it" rule are corrected to match the new behaviour.
- The Go test suite pins all three list paths to the same four outcomes plus the window-widening flip.
</summary>

<objective>
Change the one shared deferred-visibility rule so a defer beyond the upcoming window yields a visible, deferred outcome instead of a hidden one, and carry that outcome outward from the tasks, goals and topics list paths onto their wire structs as `deferred` (all three) and `defer_date` (the topic response, matching task and goal). Prove the behaviour with Go tests that cover all three paths, the boundary flip, and the unchanged past/absent cases.
</objective>

<context>
Read `docs/dod.md` for the project's definition of done. There is no `CLAUDE.md` in this repo.

Read these files before changing anything:
- `pkg/board/tasks.go` — holds the shared `deferVisibility` rule, `taskRow`, `visibleRow` and `taskResponse`.
- `pkg/board/goals.go` — `goalRow`, `goalsForVault`, `goalResponse`.
- `pkg/board/topics.go` — `ListTopics` builds `api.TopicResponse` inline.
- `pkg/board/board.go` — `TaskQuery`, `GoalQuery`, `TopicQuery` (and their doc comments).
- `pkg/api/api.go` — `TaskResponse`, `GoalResponse`, `TopicResponse` wire structs.
- `pkg/board/board_test.go` — the existing defer/upcoming table test and the ListGoals/ListTopics specs.
- `pkg/board/parity_test.go` — the `deferred-visibility parity` spec and the task-list payload field-set spec.
- `pkg/board/taskbody.go` — `taskBodyBoundary` and its comments.

Coding guides (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-doc-best-practices.md`

The existing shared rule is `deferVisibility` in `pkg/board/tasks.go`; the goal and topic paths call it directly and the task path calls it through `visibleRow`. `parseDeferDate` (in `pkg/board/helpers.go`) already accepts date-only, RFC3339 and Go's `time.Time` string form — do not change parsing.
</context>

<requirements>
1. **Extend the shared rule's outcome.** In `pkg/board/tasks.go`, change `deferVisibility` to return a `deferred` outcome as well. New signature and body:

```go
// deferVisibility is the one deferred-visibility rule shared by the Tasks,
// Goals and Topics list paths: a row with no defer date is visible and neither
// upcoming nor deferred; a defer in the past is visible and neither; a defer
// inside the upcoming window is visible and marked upcoming; a defer beyond the
// window is visible and marked deferred.
func deferVisibility(
	ctx context.Context,
	deferDate string,
	now, cutoff time.Time,
) (visible, upcoming, deferred bool, err error) {
	if deferDate == "" {
		return true, false, false, nil
	}
	deferAt, ok := parseDeferDate(deferDate)
	if !ok {
		return false, false, false, errors.Errorf(ctx, "invalid defer_date %q", deferDate)
	}
	if !deferAt.After(now) {
		return true, false, false, nil
	}
	if !deferAt.After(cutoff) {
		return true, true, false, nil
	}
	return true, false, true, nil
}
```

The only behavioural change is the final `return`: a defer beyond the window used to be `false, false, nil` (hidden); it is now `true, false, true, nil` (visible, not upcoming, deferred). The boundary test stays `!deferAt.After(cutoff)` (inside the window is upcoming, the exact boundary is upcoming).

2. **Carry `deferred` through the task path.** In `pkg/board/tasks.go`:
   - Add `deferred bool` to the `taskRow` struct (next to `upcoming bool`).
   - In `visibleRow`, replace the call and the assignments:
     ```go
     visible, upcoming, deferred, err := deferVisibility(ctx, item.DeferDate, now, cutoff)
     if err != nil {
         return row, false, err
     }
     row.upcoming = upcoming
     row.deferred = deferred
     return row, visible, nil
     ```
   - In `taskResponse`, add `Deferred: row.deferred,` next to `Upcoming: row.upcoming,`.

3. **Carry `deferred` through the goal path.** In `pkg/board/goals.go`:
   - Add `deferred bool` to the `goalRow` struct (next to `upcoming bool`).
   - In `goalsForVault`, replace the call with:
     ```go
     visible, upcoming, deferred, err := deferVisibility(ctx, item.DeferDate, now, cutoff)
     if err != nil {
         return nil, err
     }
     if visible {
         row.upcoming = upcoming
         row.deferred = deferred
         rows = append(rows, row)
     }
     ```
   - In `goalResponse`, add `Deferred: row.deferred,` next to `Upcoming: row.upcoming,`.

4. **Carry `deferred` and the defer date through the topic path.** In `pkg/board/topics.go` (`ListTopics`):
   - Replace the call with:
     ```go
     visible, upcoming, deferred, deferErr := deferVisibility(ctx, item.DeferDate, now, cutoff)
     if deferErr != nil {
         return nil, deferErr
     }
     if !visible {
         continue
     }
     ```
   - In the `api.TopicResponse` literal, add `DeferDate: strPtr(item.DeferDate),` and `Deferred: deferred,` next to `Upcoming: upcoming,`.

5. **Add the wire fields.** In `pkg/api/api.go`:
   - Add to `TaskResponse`, next to `Upcoming`:
     ```go
     // Deferred is true when the row's `defer_date` falls beyond the upcoming
     // window: the row is emitted rather than hidden and the card renders it
     // parked. It is always emitted (no omitempty), false when the row is not
     // deferred or its defer is inside the window. Upcoming and Deferred are
     // never both true.
     Deferred bool `json:"deferred"`
     ```
   - Add the same `Deferred bool `json:"deferred"`` field (with an equivalent comment) to `GoalResponse`, next to its `Upcoming`.
   - Add to `TopicResponse`:
     ```go
     // DeferDate is the topic page's own `defer_date` frontmatter value, on the
     // same terms as TaskResponse.DeferDate: always emitted, null when the page
     // carries none. It is the value a deferred card shows as its date.
     DeferDate *string `json:"defer_date"`
     ```
     and, next to `Upcoming`:
     ```go
     // Deferred is true when the topic's `defer_date` falls beyond the upcoming
     // window, on the same terms as TaskResponse.Deferred: always emitted, false
     // when the topic is not deferred or its defer is inside the window.
     Deferred bool `json:"deferred"`
     ```
   - Rewrite the last sentence of the existing `TopicResponse.Upcoming` comment. It currently reads "A topic deferred beyond the window is omitted from the list entirely." Replace it so the comment ends: "A topic deferred beyond the window is emitted with `deferred` true."

6. **Correct the stale rule comments.** In `pkg/board/board.go`, the `TopicQuery.UpcomingHours` comment ends "one deferred beyond it is hidden." — change "hidden" to "marked deferred". In `pkg/board/taskbody.go`, the comments above `taskBodyCache.build` (the block that says "the one visibleRow drops, so it is absent from the responses") and above `taskBodyBoundary` (the block that says "a deferred row beyond now+upcoming_hours is dropped by visibleRow") are now inaccurate: a deferred row is emitted with `deferred` true and its `deferred`/`upcoming` flags flip at the boundary. Reword both to say the row is emitted as deferred and its flags flip at the boundary, so its entry instant still matters.

7. **Update the task defer/upcoming table test** in `pkg/board/board_test.go` (the `DescribeTable("applies the defer/upcoming window", ...)` block). Add a `deferred` parameter and assert it; the far-future entry becomes visible and deferred:

```go
DescribeTable("applies the defer/upcoming window",
	func(deferDate string, hours int, visible, upcoming, deferred bool) {
		h := newHarness(item("Task", func(i *ops.TaskListItem) { i.DeferDate = deferDate }))
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{
			UpcomingHours: hours,
		})
		Expect(err).NotTo(HaveOccurred())
		if !visible {
			Expect(responses).To(BeEmpty())
			return
		}
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Upcoming).To(Equal(upcoming))
		if deferred {
			Expect(responses[0].Deferred).To(BeTrue())
		} else {
			Expect(responses[0].Deferred).To(BeFalse())
		}
	},
	Entry("no defer date", "", 8, true, false, false),
	Entry("deferred in the past", "2020-01-01", 8, true, false, false),
	Entry("deferred far future", "2099-01-01", 8, true, false, true),
	Entry("deferred inside the window", "2026-10-05", 168, true, true, false),
)
```

8. **Add a goals defer/upcoming table test** in the `Describe("ListGoals", ...)` block of `pkg/board/board_test.go`, using the same four cases and the same assertions, driven through `h.list.items["23 Goals"]` and `board.ListGoals` with a `board.GoalQuery`:

```go
DescribeTable("applies the defer/upcoming window to goals",
	func(deferDate string, hours int, visible, upcoming, deferred bool) {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "Goal", Status: "in_progress", DeferDate: deferDate},
		}
		responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: hours})
		Expect(err).NotTo(HaveOccurred())
		if !visible {
			Expect(responses).To(BeEmpty())
			return
		}
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Upcoming).To(Equal(upcoming))
		if deferred {
			Expect(responses[0].Deferred).To(BeTrue())
		} else {
			Expect(responses[0].Deferred).To(BeFalse())
		}
	},
	Entry("no defer date", "", 8, true, false, false),
	Entry("deferred in the past", "2020-01-01", 8, true, false, false),
	Entry("deferred far future", "2099-01-01", 8, true, false, true),
	Entry("deferred inside the window", "2026-10-05", 168, true, true, false),
)
```

9. **Add a topics defer/upcoming table test** in the `Describe("ListTopics", ...)` block, same four cases, driven through `h.list.items["23 Topics"]` and `board.ListTopics` with a `board.TopicQuery`. Assert `Upcoming`, `Deferred`, and — to satisfy AC2 — that a topic carrying a defer date has a non-nil `DeferDate` equal to that value, while an undated topic has a nil `DeferDate`:

```go
DescribeTable("applies the defer/upcoming window to topics",
	func(deferDate string, hours int, visible, upcoming, deferred bool) {
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Topic", Status: "in_progress", DeferDate: deferDate},
		}
		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{UpcomingHours: hours})
		Expect(err).NotTo(HaveOccurred())
		if !visible {
			Expect(responses).To(BeEmpty())
			return
		}
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Upcoming).To(Equal(upcoming))
		if deferred {
			Expect(responses[0].Deferred).To(BeTrue())
		} else {
			Expect(responses[0].Deferred).To(BeFalse())
		}
		if deferDate == "" {
			Expect(responses[0].DeferDate).To(BeNil())
		} else {
			Expect(responses[0].DeferDate).NotTo(BeNil())
			Expect(*responses[0].DeferDate).To(Equal(deferDate))
		}
	},
	Entry("no defer date", "", 8, true, false, false),
	Entry("deferred in the past", "2020-01-01", 8, true, false, false),
	Entry("deferred far future", "2099-01-01", 8, true, false, true),
	Entry("deferred inside the window", "2026-10-05", 168, true, true, false),
)
```

10. **Update the existing goals spec** `It("keeps completed and undated goals visible and defers the rest", ...)` in `pkg/board/board_test.go`: it seeds `Done`, `Undated`, `Past`, `Soon`, `Far` and currently expects `HaveLen(4)` because `Far` was hidden. `Far` is now visible and deferred, so expect `HaveLen(5)`, track `response.Deferred` in a second map, and assert `Expect(deferred["Far"]).To(BeTrue())` and `Expect(deferred["Soon"]).To(BeFalse())`. Rename the `It` description to `"keeps completed and undated goals visible and marks far ones deferred"`.

11. **Add the window-widening test** (AC5) in the tasks `Describe` block of `pkg/board/board_test.go`. The harness clock is fixed at `baseTime` (`2026-10-04T12:00:00Z`), so a defer exactly `100h` out is deferred at `UpcomingHours: 8` and upcoming at `UpcomingHours: 168`:

```go
It("moves a row from deferred to upcoming as the window widens", func() {
	deferDate := baseTime.Add(100 * time.Hour).Format(time.RFC3339)
	h := newHarness(item("Task", func(i *ops.TaskListItem) { i.DeferDate = deferDate }))

	narrow, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
	Expect(err).NotTo(HaveOccurred())
	Expect(narrow).To(HaveLen(1))
	Expect(narrow[0].Deferred).To(BeTrue())
	Expect(narrow[0].Upcoming).To(BeFalse())

	wide, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 168})
	Expect(err).NotTo(HaveOccurred())
	Expect(wide).To(HaveLen(1))
	Expect(wide[0].Deferred).To(BeFalse())
	Expect(wide[0].Upcoming).To(BeTrue())
})
```

12. **Rewrite the deferred-visibility parity spec** in `pkg/board/parity_test.go` (the `Describe("deferred-visibility parity", ...)` block). Add a `deferred` field to the fixture struct, change `FarFuture` to visible/deferred, decode the task row's `deferred` field, and assert the flag for all three paths. Replace the fixture struct, the task decode struct and the assertion loop with:

```go
fixtures := []struct {
	name     string
	deferVal string
	visible  bool
	upcoming bool
	deferred bool
}{
	{"InsideWindow", now.Add(2 * time.Hour).Format(time.RFC3339), true, true, false},
	{"Past", now.Add(-24 * time.Hour).Format(time.RFC3339), true, false, false},
	{"FarFuture", now.Add(30 * 24 * time.Hour).Format(time.RFC3339), true, false, true},
	{"Undated", "", true, false, false},
}
```

```go
var taskRows []struct {
	ID       string `json:"id"`
	Upcoming bool   `json:"upcoming"`
	Deferred bool   `json:"deferred"`
}
Expect(json.Unmarshal(body.Identity, &taskRows)).To(Succeed())
```

```go
type flags struct{ upcoming, deferred bool }
taskByID := map[string]flags{}
for _, row := range taskRows {
	taskByID[row.ID] = flags{row.Upcoming, row.Deferred}
}
goalByID := map[string]flags{}
for _, goal := range goals {
	goalByID[goal.ID] = flags{goal.Upcoming, goal.Deferred}
}
topicByID := map[string]flags{}
for _, topic := range topics {
	topicByID[topic.ID] = flags{topic.Upcoming, topic.Deferred}
}

for label, byID := range map[string]map[string]flags{
	"tasks":  taskByID,
	"goals":  goalByID,
	"topics": topicByID,
} {
	for _, f := range fixtures {
		got, present := byID[f.name]
		if f.visible {
			Expect(present).To(BeTrue(), "%s: %s should be visible", label, f.name)
			Expect(got.upcoming).To(Equal(f.upcoming), "%s: %s upcoming flag", label, f.name)
			Expect(got.deferred).To(Equal(f.deferred), "%s: %s deferred flag", label, f.name)
			continue
		}
		Expect(present).To(BeFalse(), "%s: %s should be hidden", label, f.name)
	}
}
```

13. **Update the two exact payload field-set lists** (adding a wire field changes them):
   - In `pkg/board/parity_test.go`, the task-list payload field-set spec: insert `"deferred",` immediately after `"defer_date",` in the sorted expected list.
   - In `pkg/board/board_test.go`, the `It("serves the topic payload field set", ...)` spec: insert `"defer_date",` and `"deferred",` immediately after `"claude_session_started",` (sorted order: `claude_session_started` < `defer_date` < `deferred` < `flag`).

14. **Acceptance self-check (run these and confirm the printed values; they are the spec's AC1/AC2 evidence).**
    - `grep -rho 'deferred far future' pkg/board/*_test.go | wc -l` must print `3` (one table entry per list path).
    - `grep -rhc 'Deferred).To(BeTrue' pkg/board/*_test.go | awk '{s+=$1} END {print s}'` must print at least `3` (each path asserts the flag).
    - `grep -c 'DeferDate' pkg/api/api.go` must print at least `3` (task, goal and topic structs).
    - `go test -race -count=1 ./pkg/board/...` must exit 0.

</requirements>

<constraints>
- The wire field is named `deferred` on all three responses, emitted always as a boolean (no `omitempty`); `defer_date` is added to the topic response on the same terms the task and goal responses already carry it.
- Do not change `parseDeferDate` or introduce new parsing: a date-only value must keep classifying correctly.
- Do not change the upcoming-window default (`DefaultUpcomingHours`), the server-side maximum, or the toolbar's window options.
- Do not add a query parameter, a "show all deferred" toggle, or persisted filter state.
- Do not touch `pkg/handler/` (the `upcoming_hours` handler wiring is unchanged).
- Do not touch `frontend/src/components/Toolbar.tsx`.
- The completed/lookback behaviour is untouched: a completed task still resolves before the defer rule runs.
- Existing tests must keep passing; only the deferred expectations listed above change.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
Run `make precommit` — must pass. It runs the Go tests (`go test -race ./...`) and the frontend tests, and it is the check the new and updated table entries turn from failing to passing.
</verification>
