import { describe, expect, it } from "vitest";
import type { Card } from "./model";
import {
  CARD_CONFIG,
  UNKNOWN_COLUMN,
  bucketCards,
  dateChips,
  cardKey,
  columnFor,
  extractJira,
  formatDeferBadge,
  hasPriority,
  isInboxPhase,
  itemKey,
  matchesAssignee,
  matchesBoardFilters,
  operationalStatus,
  operatorFlagged,
  stopUnfulfilled,
  pageUrlFromObsidianUrl,
  priorityValue,
  sortCards,
  urgencyTier,
  wantedRunning,
  writeID,
  switchNeedsRunning,
  withDeferMarks,
} from "./model";
import { buildSearch, parseSearch } from "./state";

describe("columnFor", () => {
  it("falls back to todo for a task with no phase", () => {
    expect(columnFor("task", undefined)).toBe("todo");
    expect(columnFor("task", null)).toBe("todo");
  });

  it("renames the legacy in_progress phase into the execution column", () => {
    expect(columnFor("task", "in_progress")).toBe("execution");
    expect(columnFor("task", "execution")).toBe("execution");
  });

  it("sends a phase-less goal or topic to the unknown column, never todo", () => {
    expect(columnFor("goal", undefined)).toBe(UNKNOWN_COLUMN);
    expect(columnFor("topic", null)).toBe(UNKNOWN_COLUMN);
    expect(columnFor("goal", "planning")).toBe("planning");
  });

  it("sends an unrecognised phase to the kind's fallback", () => {
    expect(columnFor("task", "nonsense")).toBe("todo");
    expect(columnFor("topic", "nonsense")).toBe(UNKNOWN_COLUMN);
  });
});

describe("priorityValue", () => {
  it("reads numbers, numeric strings and labels", () => {
    expect(priorityValue(2)).toBe(2);
    expect(priorityValue("3")).toBe(3);
    expect(priorityValue("high")).toBe(1);
    expect(priorityValue(undefined)).toBe(999);
  });

  it("treats zero as absent so an unprioritised row sorts last", () => {
    expect(priorityValue(0)).toBe(999);
    expect(priorityValue("0")).toBe(999);
  });
});

describe("hasPriority", () => {
  it("is false for the absent sentinel and true for a set priority", () => {
    expect(hasPriority(0)).toBe(false);
    expect(hasPriority("0")).toBe(false);
    expect(hasPriority(null)).toBe(false);
    expect(hasPriority(undefined)).toBe(false);
    expect(hasPriority("")).toBe(false);
    expect(hasPriority(1)).toBe(true);
    expect(hasPriority("2")).toBe(true);
  });
});

describe("sortCards", () => {
  it("puts flagged cards first in every sort mode", () => {
    const cards = [
      { id: "a", flag: false, priority: 1 },
      { id: "b", flag: true, priority: 9 },
    ] as unknown as Card[];
    expect(sortCards(cards, "priority", "task").map((c) => c.id)).toEqual(["b", "a"]);
    expect(sortCards(cards, "default", "task").map((c) => c.id)).toEqual(["b", "a"]);
  });

  it("orders by priority when asked", () => {
    const cards = [
      { id: "a", flag: false, priority: 3 },
      { id: "b", flag: false, priority: 1 },
    ] as unknown as Card[];
    expect(sortCards(cards, "priority", "task").map((c) => c.id)).toEqual(["b", "a"]);
  });

  it("sorts a zero priority after every set priority", () => {
    const cards = [
      { id: "unset", flag: false, priority: 0 },
      { id: "p2", flag: false, priority: 2 },
    ] as unknown as Card[];
    expect(sortCards(cards, "priority", "goal").map((c) => c.id)).toEqual(["p2", "unset"]);
    expect(sortCards(cards, "default", "goal").map((c) => c.id)).toEqual(["p2", "unset"]);
  });

  it("does not mutate the input slice", () => {
    const cards = [
      { id: "a", flag: false, priority: 3 },
      { id: "b", flag: false, priority: 1 },
    ] as unknown as Card[];
    sortCards(cards, "priority", "task");
    expect(cards.map((c) => c.id)).toEqual(["a", "b"]);
  });
});

describe("urgencyTier", () => {
  const now = new Date("2026-11-27T12:00:00Z");

  it("buckets overdue, today, this week and later", () => {
    expect(urgencyTier({ due_date: "2026-11-26" }, now)).toBe(0);
    expect(urgencyTier({ due_date: "2026-11-27" }, now)).toBe(1);
    expect(urgencyTier({ planned_date: "2026-11-30" }, now)).toBe(3);
    expect(urgencyTier({ planned_date: "2026-11-27" }, now)).toBe(2);
    expect(urgencyTier({ due_date: "2027-01-01" }, now)).toBe(3);
  });

  it("treats an absent or unparseable date as no urgency", () => {
    expect(urgencyTier({}, now)).toBe(3);
    expect(urgencyTier({ due_date: "not-a-date" }, now)).toBe(3);
  });
});

describe("extractJira", () => {
  it("strips a known project's key from the heading and resolves its domain", () => {
    expect(extractJira("BRO-123 Fix the thing")).toEqual({
      title: "Fix the thing",
      issueKey: "BRO-123",
      issueUrl: "https://seibertgroup.atlassian.net/browse/BRO-123",
    });
  });

  it("keeps the key but yields no URL for an unknown project", () => {
    expect(extractJira("XYZ-7 Do it")).toEqual({
      title: "Do it",
      issueKey: "XYZ-7",
      issueUrl: "",
    });
  });

  it("leaves a heading with no key untouched", () => {
    expect(extractJira("Plain title").title).toBe("Plain title");
  });
});

describe("pageUrlFromObsidianUrl", () => {
  it("converts an obsidian deep link into the in-app page route", () => {
    expect(
      pageUrlFromObsidianUrl(
        "obsidian://open?vault=fixture&file=25%20Tasks%2FCard%20Page%20Fixture.md",
      ),
    ).toBe("/v/fixture/page/25%20Tasks/Card%20Page%20Fixture.md");
  });

  it("returns empty for a link with no vault or file", () => {
    expect(pageUrlFromObsidianUrl("obsidian://open?vault=fixture")).toBe("");
    expect(pageUrlFromObsidianUrl("")).toBe("");
  });
});

describe("matchesAssignee", () => {
  it("matches everything when no filter is set", () => {
    expect(matchesAssignee([], { id: "a", title: "a" } as never)).toBe(true);
  });

  it("treats a missing assignee as the unassigned token", () => {
    expect(matchesAssignee([""], { id: "a", title: "a" } as never)).toBe(true);
    expect(matchesAssignee(["e2e"], { id: "a", title: "a" } as never)).toBe(false);
  });
});

describe("matchesBoardFilters", () => {
  const filters = {
    view: "tasks" as const,
    vaults: [],
    assignees: [],
    statuses: [],
    roles: [],
    goals: [],
    liveOnly: false,
  };
  const task = (overrides: Record<string, unknown>) =>
    ({ id: "t", title: "t", status: "in_progress", vault: "V", ...overrides }) as never;

  it("matches every row when no filter is set", () => {
    expect(matchesBoardFilters(task({}), filters)).toBe(true);
  });

  it("excludes a row by assignee, goal, live-only, status and vault", () => {
    expect(
      matchesBoardFilters(task({ assignee: "bob" }), { ...filters, assignees: ["eve"] }),
    ).toBe(false);
    expect(matchesBoardFilters(task({ goals: ["g1"] }), { ...filters, goals: ["g2"] })).toBe(
      false,
    );
    expect(
      matchesBoardFilters(task({ session_state: null }), { ...filters, liveOnly: true }),
    ).toBe(false);
    expect(
      matchesBoardFilters(task({ status: "backlog" }), {
        ...filters,
        statuses: ["in_progress"],
      }),
    ).toBe(false);
    expect(matchesBoardFilters(task({ vault: "Other" }), { ...filters, vaults: ["V"] })).toBe(
      false,
    );
  });

  it("keeps a row that satisfies every filter", () => {
    expect(
      matchesBoardFilters(
        task({ assignee: "bob", goals: ["g1"], session_state: "live", vault: "v" }),
        {
          view: "tasks",
          vaults: ["V"],
          assignees: ["bob"],
          statuses: ["in_progress"],
          roles: [],
          goals: ["g1"],
          liveOnly: true,
        },
      ),
    ).toBe(true);
  });

  it("applies the role filter on the Tasks view only", () => {
    const roleless = task({ role: null });
    expect(matchesBoardFilters(roleless, { ...filters, roles: ["human"] })).toBe(false);
    // Goals and topics carry no role on the board, so an active Human filter
    // must not hide them: the same row matches on those views.
    expect(
      matchesBoardFilters(roleless, { ...filters, view: "goals", roles: ["human"] }),
    ).toBe(true);
    expect(
      matchesBoardFilters(roleless, { ...filters, view: "topics", roles: ["human"] }),
    ).toBe(true);
  });
});

describe("bucketCards", () => {
  it("pins recently completed tasks to the bottom of done", () => {
    const { byColumn } = bucketCards(
      "task",
      [
        { id: "active", title: "a", phase: "todo", flag: false, priority: 1 } as never,
        { id: "done", title: "d", phase: "done", flag: false, priority: 1, recently_completed: true } as never,
      ],
      "default",
    );
    expect(byColumn.get("todo")!.map((c) => c.id)).toEqual(["active"]);
    expect(byColumn.get("done")!.map((c) => c.id)).toEqual(["done"]);
  });

  it("sinks held and upcoming cards below the active ones", () => {
    const { byColumn } = bucketCards(
      "task",
      [
        { id: "hold", title: "h", phase: "todo", flag: false, priority: 1, status: "hold" } as never,
        { id: "upcoming", title: "u", phase: "todo", flag: false, priority: 1, upcoming: true } as never,
        { id: "active", title: "a", phase: "todo", flag: false, priority: 9 } as never,
      ],
      "default",
    );
    expect(byColumn.get("todo")!.map((c) => c.id)).toEqual(["active", "upcoming", "hold"]);
  });

  it("orders active, upcoming, deferred then hold in one column", () => {
    const { byColumn } = bucketCards(
      "task",
      [
        { id: "hold", title: "h", phase: "todo", flag: false, priority: 1, status: "hold" } as never,
        { id: "deferred", title: "d", phase: "todo", flag: false, priority: 1, deferred: true } as never,
        { id: "upcoming", title: "u", phase: "todo", flag: false, priority: 1, upcoming: true } as never,
        { id: "active", title: "a", phase: "todo", flag: false, priority: 9 } as never,
      ],
      "default",
    );
    expect(byColumn.get("todo")!.map((c) => c.id)).toEqual([
      "active",
      "upcoming",
      "deferred",
      "hold",
    ]);
  });

  it("keeps a deferred card out of the done column", () => {
    const { byColumn } = bucketCards(
      "task",
      [
        { id: "deferred-done", title: "d", phase: "done", flag: false, priority: 1, deferred: true } as never,
      ],
      "default",
    );
    expect(byColumn.get("todo")!.map((c) => c.id)).toEqual(["deferred-done"]);
    expect(byColumn.get("done")!.map((c) => c.id)).toEqual([]);
  });

  it("keeps held cards out of the done column", () => {
    const { byColumn } = bucketCards(
      "task",
      [
        { id: "hold", title: "h", phase: "done", flag: false, priority: 1, status: "hold" } as never,
        { id: "pinned", title: "p", phase: "done", flag: false, priority: 1, recently_completed: true } as never,
        { id: "active", title: "a", phase: "done", flag: false, priority: 1 } as never,
      ],
      "default",
    );
    expect(byColumn.get("done")!.map((c) => c.id)).toEqual(["active", "pinned"]);
    expect(byColumn.get("todo")!.map((c) => c.id)).toEqual(["hold"]);
  });

  it("sinks held cards below the active ones, flag-first inside the held group", () => {
    const { byColumn } = bucketCards(
      "task",
      [
        { id: "held-unflagged", title: "hu", phase: "execution", flag: false, priority: 1, status: "hold" } as never,
        { id: "held-flagged", title: "hf", phase: "execution", flag: true, priority: 9, status: "hold" } as never,
        { id: "active", title: "a", phase: "execution", flag: false, priority: 9 } as never,
      ],
      "default",
    );
    expect(byColumn.get("execution")!.map((c) => c.id)).toEqual([
      "active",
      "held-flagged",
      "held-unflagged",
    ]);
  });
});

describe("parseSearch / buildSearch", () => {
  it("applies the kind-aware status default when the URL carries none", () => {
    expect(parseSearch("?view=tasks", 8).statuses).toEqual(["in_progress", "hold", "completed"]);
    expect(parseSearch("?view=goals", 8).statuses).toEqual([
      "backlog",
      "next",
      "in_progress",
      "hold",
      "completed",
    ]);
  });

  it("round-trips the filter set through the query string", () => {
    const state = parseSearch(
      "?view=goals&assignee=e2e&status=hold&vault=fixture&sort=priority&session_live=true",
      8,
    );
    const search = buildSearch(state);
    expect(search).toContain("view=goals");
    expect(search).toContain("assignee=e2e");
    expect(search).toContain("status=hold");
    expect(search).toContain("vault=fixture");
    expect(search).toContain("sort=priority");
    expect(search).toContain("session_live=true");
  });

  it("always emits the view and the sort", () => {
    expect(buildSearch(parseSearch("", 8))).toContain("view=tasks");
    expect(buildSearch(parseSearch("", 8))).toContain("sort=default");
  });
});

describe("itemKey", () => {
  it("addresses the same entry cardKey does, for every kind", () => {
    const card = { id: "Task A", vault: "private-personal" } as unknown as Card;
    expect(itemKey("task", "private-personal", "Task A")).toBe(cardKey("task", card));
    expect(itemKey("goal", "private-personal", "Task A")).toBe(cardKey("goal", card));
    expect(itemKey("topic", "private-personal", "Task A")).toBe(cardKey("topic", card));
  });

  it("keeps topics vault-qualified", () => {
    expect(itemKey("topic", "a", "T")).not.toBe(itemKey("topic", "b", "T"));
  });
});

describe("writeID", () => {
  const card = (obsidian_url?: string) =>
    ({ id: "9f2c-uuid", obsidian_url }) as unknown as Card;

  it("names the file, so a write resolves with one stat instead of a folder walk", () => {
    expect(
      writeID(card("obsidian://open?vault=private-personal&file=25%20Tasks%2FConfirm%20a%20Write.md")),
    ).toBe("Confirm a Write");
  });

  it("reads the Go-built link too, which leaves the folder slash unencoded", () => {
    expect(writeID(card("obsidian://open?vault=private-personal&file=24 Goals/Ship It.md"))).toBe("Ship It");
  });

  it("takes the last segment when the folder is nested", () => {
    expect(writeID(card("obsidian://open?vault=v&file=a/b/Nested.md"))).toBe("Nested");
  });

  it("falls back to the id when the link is missing or unparseable", () => {
    expect(writeID(card(undefined))).toBe("9f2c-uuid");
    expect(writeID(card("not a url"))).toBe("9f2c-uuid");
    expect(writeID(card("obsidian://open?vault=v"))).toBe("9f2c-uuid");
  });
});

describe("CARD_CONFIG draggable", () => {
  it("lets every kind start a drag, so the board writes a goal's and a topic's phase too", () => {
    expect(CARD_CONFIG.task.draggable).toBe(true);
    expect(CARD_CONFIG.goal.draggable).toBe(true);
    expect(CARD_CONFIG.topic.draggable).toBe(true);
  });

  it("keeps the per-kind affordances that are not the drag gesture", () => {
    expect(CARD_CONFIG.topic.detail).toBe(true);
  });

  it("gives a topic card the same lifecycle menu and assignee affordances as task and goal cards", () => {
    for (const kind of ["task", "goal", "topic"] as const) {
      expect(CARD_CONFIG[kind].menu).toBe(true);
      expect(CARD_CONFIG[kind].assigneeClickable).toBe(true);
    }
  });
});

describe("formatDeferBadge", () => {
  // Local-time construction keeps this timezone-independent: the helper compares
  // local calendar days, so a fixed offset string would drift on a far-offset host.
  const now = new Date(2026, 11, 11, 10, 0, 0);
  const iso = (d: Date) => d.toISOString();

  it("renders HH:MM for a defer later today", () => {
    expect(formatDeferBadge(iso(new Date(2026, 11, 11, 18, 0, 0)), now)).toBe("Until 18:00");
  });

  it("writes the date for a defer on any other day", () => {
    expect(formatDeferBadge(iso(new Date(2026, 11, 12, 9, 30, 0)), now)).toBe("Until Sat 12 Dec");
    expect(formatDeferBadge(iso(new Date(2026, 11, 10, 9, 30, 0)), now)).toBe("Until Thu 10 Dec");
  });

  it("returns empty for an absent or unparseable date", () => {
    expect(formatDeferBadge("", now)).toBe("");
    expect(formatDeferBadge(null, now)).toBe("");
    expect(formatDeferBadge("not-a-date", now)).toBe("not-a-date");
  });
});

describe("isInboxPhase", () => {
  it("treats a card with no phase as the approval inbox", () => {
    // The reported bug: such a card renders in Todo, so its drop to Planning must
    // run the approval instead of a phase write the server refuses.
    expect(isInboxPhase(undefined, "in_progress")).toBe(true);
    expect(isInboxPhase(null, "next")).toBe(true);
    expect(isInboxPhase("", "hold")).toBe(true);
  });

  it("keeps a literal todo card in the inbox", () => {
    expect(isInboxPhase("todo", "next")).toBe(true);
  });

  it("excludes a finished card even with no phase", () => {
    expect(isInboxPhase(undefined, "completed")).toBe(false);
    expect(isInboxPhase(undefined, "aborted")).toBe(false);
  });

  it("excludes a card past the inbox", () => {
    expect(isInboxPhase("planning", "next")).toBe(false);
    expect(isInboxPhase("execution", "in_progress")).toBe(false);
  });
});

describe("dateChips", () => {
  it("takes today from the local clock, right after and right before midnight", () => {
    for (const now of [new Date(2026, 11, 22, 0, 30), new Date(2026, 11, 22, 23, 30)]) {
      expect(dateChips({ due_date: "2026-12-22" }, now)[0].text).toBe("Due today");
      expect(dateChips({ due_date: "2026-12-21" }, now)[0].text).toBe("Overdue 1 day");
      expect(urgencyTier({ due_date: "2026-12-22" }, now)).toBe(1);
      expect(urgencyTier({ due_date: "2026-12-21" }, now)).toBe(0);
      expect(urgencyTier({ planned_date: "2026-12-23" }, now)).toBe(3);
    }
  });

  const now = new Date("2026-12-21T12:00:00Z");

  it.each([
    [{}, []],
    [{ due_date: "2026-12-21" }, [["Due today", "due"]]],
    [{ due_date: "2026-12-20" }, [["Overdue 1 day", "over"]]],
    [{ due_date: "2026-11-30" }, [["Overdue 21 days", "over"]]],
    [{ due_date: "2026-12-24" }, [["Due Thu 24 Dec", "other"]]],
    [{ due_date: "2027-01-04" }, [["Due Mon 4 Jan 2027", "other"]]],
    [{ planned_date: "2026-12-21" }, [["Planned today", "plan"]]],
    [{ planned_date: "2026-11-26" }, [["Planned Thu 26 Nov", "planned-before"]]],
    [{ planned_date: "2026-12-23" }, [["Planned Wed 23 Dec", "other"]]],
    [{ planned_date: "2026-12-21", due_date: "2026-12-21" }, [["Due today", "due"], ["Planned today", "plan"]]],
    [{ due_date: "soon", planned_date: "" }, []],
  ])("writes %j", (card, expected) => {
    expect(dateChips(card, now).map((chip) => [chip.text, chip.tone])).toEqual(expected);
  });
});

describe("wantedRunning", () => {
  const card = (fields: Record<string, unknown>) => ({ id: "t", title: "t", ...fields }) as never;

  it.each([
    ["operator", true],
    ["legacy", true],
    ["agent", false],
    ["", false],
    [undefined, false],
  ])("a flag set by %s counts as running: %s", (setBy, wanted) => {
    const flagged = card({ flag: true, flag_set_by: setBy, running: false, running_set: true });
    expect(operatorFlagged(flagged)).toBe(wanted);
    expect(wantedRunning(flagged)).toBe(wanted);
  });

  it("counts a page that asks for a run, and ignores a leftover provenance without a flag", () => {
    expect(wantedRunning(card({ flag: true, flag_set_by: "agent", running: true }))).toBe(true);
    expect(wantedRunning(card({ flag: false, flag_set_by: "operator" }))).toBe(false);
  });

  it.each(["completed", "aborted"])("never counts a %s row, flagged or not", (status) => {
    expect(wantedRunning(card({ status, flag: true, flag_set_by: "operator", running: true }))).toBe(false);
    expect(wantedRunning(card({ status, running: true }))).toBe(false);
  });
});

describe("operationalStatus", () => {
  const now = new Date("2026-12-21T12:00:00Z");
  const card = (overrides: Record<string, unknown>) => ({ id: "t", title: "t", ...overrides }) as never;

  it("derives Ready for a card with no session", () => {
    expect(operationalStatus(card({}), now)).toMatchObject({ key: "ready", label: "Ready" });
  });

  it("reports an operator-flagged row with no session as a mismatch, unless it is parked", () => {
    const flagged = { flag: true, flag_set_by: "operator", running: false, running_set: true };
    expect(operationalStatus(card(flagged), now).exception).toBe("Should be running · not live");
    expect(operationalStatus(card({ ...flagged, flag_set_by: "agent" }), now).exception).toBeUndefined();
    for (const parked of [{ status: "hold" }, { deferred: true }, { upcoming: true }]) {
      expect(operationalStatus(card({ ...flagged, ...parked }), now).exception).toBeUndefined();
    }
  });

  it("raises no mismatch on a parked row whose running came with the operator's flag", () => {
    const flagged = { flag: true, flag_set_by: "operator", running: true, running_set: true };
    for (const parked of [{ status: "hold" }, { deferred: true }, { upcoming: true }]) {
      expect(operationalStatus(card({ ...flagged, ...parked }), now)).toMatchObject({ key: "ready", mismatch: false });
      expect(operationalStatus(card({ ...flagged, ...parked }), now).exception).toBeUndefined();
      expect(operationalStatus(card({ ...flagged, ...parked, session_state: "live" }), now).mismatch).toBe(false);
      for (const other of [{ flag: false, flag_set_by: "" }, { flag_set_by: "agent" }]) {
        expect(operationalStatus(card({ ...flagged, ...parked, ...other }), now).exception).toBe(
          "Should be running · not live",
        );
      }
    }
  });

  it("reports no stop request on a live operator-flagged row", () => {
    const live = { session_state: "live", flag: true, running: false, running_set: true };
    expect(operationalStatus(card({ ...live, flag_set_by: "operator" }), now).mismatch).toBe(false);
    expect(operationalStatus(card({ ...live, flag_set_by: "agent" }), now).mismatch).toBe(true);
  });

  it("derives Ready for the literal no session state", () => {
    expect(operationalStatus(card({ session_state: "no session" }), now)).toMatchObject({
      key: "ready",
      label: "Ready",
    });
  });

  it("maps no session with a session id to the same absent branch as the old none state", () => {
    const s = operationalStatus(card({ claude_session_id: "s", session_state: "no session" }), now);
    expect(s.key).toBe("ready");
    expect(s.label).toBe("Ready");
  });

  it("derives Starting from the wrapper starting state", () => {
    const s = operationalStatus(card({ claude_session_id: "s", session_state: "starting" }), now);
    expect(s.key).toBe("starting");
    expect(s.label).toContain("Starting");
  });

  it("derives Live and the age", () => {
    const s = operationalStatus(
      card({ claude_session_id: "s", session_state: "live", activity_date: "2026-12-21T11:59:00Z" }),
      now,
    );
    expect(s.key).toBe("live");
    expect(s.tone).toBe("live");
    expect(s.label).toBe("● Live · 1m");
  });

  it("derives Closing as a live-style status with its own label and age", () => {
    const s = operationalStatus(
      card({ claude_session_id: "s", session_state: "closing", activity_date: "2026-12-21T11:59:00Z" }),
      now,
    );
    expect(s.key).toBe("closing");
    expect(s.tone).toBe("live");
    expect(s.label).toBe("● Closing… · 1m");
    expect(s.mismatch).toBe(false);
    expect(s.exception).toBeUndefined();
  });

  it("marks the stop-requested mismatch on a closing session", () => {
    const s = operationalStatus(
      card({ running: false, running_set: true, session_state: "closing" }),
      now,
    );
    expect(s.key).toBe("closing");
    expect(s.mismatch).toBe(true);
    expect(s.exception).toBe("Stop requested · session still live");
  });

  it("treats a running page with a closing session as Closing with no mismatch", () => {
    const s = operationalStatus(
      card({ running: true, running_set: true, session_state: "closing" }),
      now,
    );
    expect(s.key).toBe("closing");
    expect(s.mismatch).toBe(false);
    expect(s.exception).toBeUndefined();
  });

  it("derives Session unknown for the unknown state only", () => {
    const s = operationalStatus(card({ claude_session_id: "s", session_state: "unknown" }), now);
    expect(s.key).toBe("unknown");
    expect(s.label).toBe("Session unknown");
  });

  it("derives Waiting for event from a hold reason on a flagged card", () => {
    const s = operationalStatus(
      card({
        flag: true,
        claude_session_id: "s",
        session_state: "no session",
        hold_reason: { reason: "parked", summary: "x" },
      }),
      now,
    );
    expect(s.key).toBe("waiting");
    expect(s.label).toContain("Waiting for event");
  });

  it("ignores a hold reason on an unflagged card, matching the hold row", () => {
    const s = operationalStatus(
      card({
        flag: false,
        session_state: "no session",
        hold_reason: { reason: "parked", summary: "x" },
      }),
      now,
    );
    expect(s.key).toBe("ready");
    expect(s.label).toBe("Ready");
  });

  it("derives Needs your input for waiting-on-operator", () => {
    const s = operationalStatus(card({ flagged_state: { state: "waiting-on-operator", known: true } }), now);
    expect(s.key).toBe("needs-input");
  });

  it("derives Broken for a broken verdict", () => {
    const s = operationalStatus(card({ flagged_state: { state: "broken", known: true } }), now);
    expect(s.key).toBe("broken");
  });

  it("derives Blocked for open blockers", () => {
    const s = operationalStatus(card({ blockers: ["API migration"] }), now);
    expect(s.key).toBe("blocked");
    expect(s.exception).toBeUndefined();
  });

  it("marks the requested-run mismatch in words", () => {
    const s = operationalStatus(card({ running: true, running_set: true, session_state: "no session" }), now);
    expect(s.mismatch).toBe(true);
    expect(s.exception).toBe("Should be running · not live");
    expect(s.key).toBe("idle");
  });

  it("marks the stop-requested mismatch in words", () => {
    const s = operationalStatus(card({ running: false, running_set: true, session_state: "live" }), now);
    expect(s.mismatch).toBe(true);
    expect(s.exception).toBe("Stop requested · session still live");
  });

  it("derives Starting while a launch is in flight and Done on terminal cards", () => {
    const started = { claude_session_started: "2026-12-21T11:59:00Z" };
    expect(operationalStatus(card({ ...started, session_state: "starting" }), now)).toMatchObject({
      key: "starting",
      label: "◌ Starting… 1:00",
    });
    expect(operationalStatus(card({ status: "completed", session_state: "live" }), now).key).toBe("done");
  });

  it.each([
    ["no session", "ready"],
    ["live", "live"],
    ["closing", "closing"],
    ["unknown", "unknown"],
  ])("never lets the page's launch marker replace the wrapper's %s", (session_state, key) => {
    const started = { claude_session_started: "2026-12-21T11:59:00Z" };
    expect(operationalStatus(card({ ...started, session_state }), now).key).toBe(key);
  });

  it("keeps the precedence order across combined signals", () => {
    // Starting outranks a broken verdict and open blockers.
    expect(
      operationalStatus(
        card({
          session_state: "starting",
          flagged_state: { state: "broken", known: true },
          blockers: ["API migration"],
        }),
        now,
      ).key,
    ).toBe("starting");
    // Live outranks every flagged verdict and open blockers.
    for (const fields of [
      { flagged_state: { state: "broken", known: true } },
      { flagged_state: { state: "waiting-on-operator", known: true } },
      { blockers: ["API migration"] },
    ]) {
      expect(operationalStatus(card({ session_state: "live", ...fields }), now).key).toBe("live");
    }
    // Broken outranks Blocked.
    expect(
      operationalStatus(
        card({ flagged_state: { state: "broken", known: true }, blockers: ["API migration"] }),
        now,
      ).key,
    ).toBe("broken");
    // Needs input outranks Blocked.
    expect(
      operationalStatus(
        card({ flagged_state: { state: "waiting-on-operator", known: true }, blockers: ["API migration"] }),
        now,
      ).key,
    ).toBe("needs-input");
    // Blocked outranks the mismatch.
    expect(
      operationalStatus(
        card({ blockers: ["API migration"], running: true, running_set: true, session_state: "no session" }),
        now,
      ).key,
    ).toBe("blocked");
    // A mismatch outranks the base state and still names the base state.
    const mismatched = operationalStatus(
      card({ running: true, running_set: true, session_state: "no session" }),
      now,
    );
    expect(mismatched.key).toBe("idle");
    expect(mismatched.exception).toBe("Should be running · not live");
  });

  it("keeps the requested-run mismatch base states per observed state", () => {
    const waiting = operationalStatus(
      card({
        flag: true,
        running: true,
        running_set: true,
        session_state: "no session",
        hold_reason: { reason: "parked", summary: "x" },
      }),
      now,
    );
    expect(waiting.key).toBe("waiting");
    expect(waiting.mismatch).toBe(true);
    expect(waiting.exception).toBe("Should be running · not live");

    const unknown = operationalStatus(
      card({ running: true, running_set: true, session_state: "unknown" }),
      now,
    );
    expect(unknown.key).toBe("unknown");
    expect(unknown.exception).toBe("Should be running · state unknown");
  });

  it("treats a running page with a live session as Live with no mismatch", () => {
    const s = operationalStatus(
      card({ running: true, running_set: true, session_state: "live" }),
      now,
    );
    expect(s.key).toBe("live");
    expect(s.mismatch).toBe(false);
    expect(s.exception).toBeUndefined();
  });

  it("ignores running when the page carries no running key", () => {
    const s = operationalStatus(card({ running: false, session_state: "live" }), now);
    expect(s.key).toBe("live");
    expect(s.mismatch).toBe(false);
  });

  it("derives Ready when only a session id is present with no state", () => {
    const s = operationalStatus(card({ claude_session_id: "s" }), now);
    expect(s.key).toBe("ready");
    expect(s.label).toBe("Ready");
  });

  it("marks a stale wrapper answer with its exception while keeping the state label", () => {
    const cases: [Record<string, unknown>, string, string][] = [
      [{ session_state: "no session", session_state_stale: true }, "ready", "Ready"],
      [{ session_state: "live", session_state_stale: true }, "live", "● Live"],
      [{ session_state: "closing", session_state_stale: true }, "closing", "● Closing…"],
      [{ session_state: "unknown", session_state_stale: true }, "unknown", "Session unknown"],
    ];
    for (const [fields, key, label] of cases) {
      const s = operationalStatus(card(fields), now);
      expect(s.key).toBe(key);
      expect(s.label).toBe(label);
      expect(s.exception).toBe("Session state stale");
      expect(s.mismatch).toBe(false);
    }
    const fresh = operationalStatus(card({ session_state: "live", session_state_stale: false }), now);
    expect(fresh.exception).toBeUndefined();
  });

  it("lets a mismatch exception win over the stale exception", () => {
    const s = operationalStatus(
      card({ running: true, running_set: true, session_state: "no session", session_state_stale: true }),
      now,
    );
    expect(s.mismatch).toBe(true);
    expect(s.exception).toBe("Should be running · not live");
  });
});

describe("switchNeedsRunning", () => {
  const card = (over: object) =>
    ({ id: "t", status: "in_progress", session_state: "live", running_set: false, ...over }) as unknown as Card;

  it("is true only for a live session on an open page without a running key", () => {
    expect(switchNeedsRunning(card({}))).toBe(true);
    expect(switchNeedsRunning(card({ running_set: true }))).toBe(false);
    expect(switchNeedsRunning(card({ session_state: "no session" }))).toBe(false);
    expect(switchNeedsRunning(card({ session_state: "closing" }))).toBe(false);
    expect(switchNeedsRunning(card({ status: "hold" }))).toBe(false);
    expect(switchNeedsRunning(card({ status: "completed" }))).toBe(false);
  });
});

describe("withDeferMarks", () => {
  const now = new Date("2026-12-27T20:00:00Z");
  const card = (over: object) =>
    ({ id: "t", status: "in_progress", upcoming: false, deferred: false, ...over }) as unknown as Card;
  const marks = (over: object, hours = 8, kind: "task" | "goal" | "topic" = "task") => {
    const [row] = withDeferMarks(kind, [card(over)], now, hours) as { upcoming?: boolean; deferred?: boolean }[];
    return row.upcoming ? "upcoming" : row.deferred ? "deferred" : "active";
  };

  it.each([
    ["2026-12-27T20:00:01Z", "upcoming"],
    ["2026-12-28T04:00:00Z", "upcoming"],
    ["2026-12-28T04:00:01Z", "deferred"],
    ["2026-12-27T20:00:00Z", "active"],
    ["2026-12-01T00:00:00Z", "active"],
    [null, "active"],
  ])("marks defer_at %s as %s", (defer_at, want) => {
    expect(marks({ defer_at })).toBe(want);
    expect(marks({ defer_at, upcoming: want !== "upcoming", deferred: want !== "deferred" })).toBe(want);
  });

  it("uses the page's own Upcoming window", () => {
    const defer_at = "2026-12-28T10:00:00Z";
    expect(marks({ defer_at }, 8)).toBe("deferred");
    expect(marks({ defer_at }, 24)).toBe("upcoming");
    expect(marks({ defer_at: "2026-12-27T20:30:00Z" }, 0)).toBe("deferred");
  });

  it("marks a completed task or goal never and a completed topic like the list does", () => {
    const over = { status: "completed", defer_at: "2027-01-20T00:00:00Z" };
    expect(marks(over)).toBe("active");
    expect(marks(over, 8, "goal")).toBe("active");
    expect(marks(over, 8, "topic")).toBe("deferred");
  });

  it("keeps the identity of a card whose marks do not change", () => {
    const kept = card({ defer_at: "2027-01-20T00:00:00Z", deferred: true });
    expect(withDeferMarks("task", [kept], now, 8)[0]).toBe(kept);
  });
});

describe("stopUnfulfilled", () => {
  const asked = { status: "in_progress", running: false, running_set: true, session_state: "live" };
  it.each([
    ["live", asked, true],
    ["closing", { ...asked, session_state: "closing" }, true],
    ["starting", { ...asked, session_state: "starting" }, false],
    ["no session", { ...asked, session_state: "no session" }, false],
    ["unknown", { ...asked, session_state: "unknown" }, false],
    ["the page wants a run", { ...asked, running: true }, false],
    ["the page never said", { ...asked, running_set: false }, false],
    ["operator-flagged", { ...asked, flag: true, flag_set_by: "operator" }, false],
    ["agent-flagged", { ...asked, flag: true, flag_set_by: "agent" }, true],
    ["completed", { ...asked, status: "completed" }, false],
  ])("%s", (_name, card, want) => {
    expect(stopUnfulfilled(card as unknown as Card)).toBe(want);
  });
});
