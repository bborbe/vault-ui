import { describe, expect, it } from "vitest";
import type { Card } from "./model";
import { pageUrlFromObsidianUrl } from "./model";
import { applyRowChange, kindOfView, storeKey, type RowChange } from "./store";

function change(overrides: Partial<RowChange>): RowChange {
  return {
    seq: 1,
    vault: "private-personal",
    kind: "task",
    id: "t-1",
    path: "25 Tasks/t-1.md",
    deleted: false,
    item: {},
    ...overrides,
  };
}

const rowA = {
  id: "t-1",
  title: "Migrate the board",
  status: "in_progress",
  phase: "execution",
  vault: "Private-Personal",
  obsidian_url: "obsidian://open?vault=Private-Personal&file=25%20Tasks%2Ft-1.md",
  blocked: true,
  blocked_by: ["t-0"],
  blockers: ["t-0"],
  upcoming: false,
  deferred: false,
  recently_completed: false,
  goals: ["g-1"],
  flag: false,
  priority: 1,
  session_state: "live",
  activity_date: "2026-12-01T10:00:00Z",
  hold_reason: { reason: "parked-until", label: "⏰ parked" },
  open_questions: [],
} as unknown as Card;

const rowB = {
  id: "t-2",
  title: "Another task",
  status: "in_progress",
  phase: "execution",
  vault: "private-personal",
  blocked: false,
  blockers: [],
  upcoming: false,
  recently_completed: false,
  goals: [],
  flag: false,
  priority: 2,
  open_questions: [],
} as unknown as Card;

describe("kindOfView", () => {
  it("maps each view to its entity kind", () => {
    expect(kindOfView("tasks")).toBe("task");
    expect(kindOfView("goals")).toBe("goal");
    expect(kindOfView("topics")).toBe("topic");
  });
});

describe("storeKey", () => {
  it("compares the vault case-insensitively", () => {
    expect(storeKey("task", "Private-Personal", "t-1")).toBe(
      storeKey("task", "private-personal", "t-1"),
    );
  });

  it("keeps kinds and ids apart", () => {
    expect(storeKey("task", "v", "x")).not.toBe(storeKey("goal", "v", "x"));
    expect(storeKey("task", "v", "x")).not.toBe(storeKey("task", "v", "y"));
  });
});

describe("applyRowChange", () => {
  it("replaces exactly the changed row and preserves the derived fields", () => {
    const next = applyRowChange(
      [rowA, rowB],
      change({
        item: {
          id: "t-1",
          title: "Migrated the board",
          status: "in_progress",
          updated_at: "2026-12-03T12:00:00Z",
        },
      }),
    );

    expect(next).toHaveLength(2);
    expect(next[0]).not.toBe(rowA);
    const updated = next[0] as unknown as Record<string, unknown>;
    expect(updated.title).toBe("Migrated the board");
    expect(updated.modified_date).toBe("2026-12-03T12:00:00Z");
    // The derived fields the item does not carry survive the patch.
    expect(updated.blockers).toEqual(["t-0"]);
    expect(updated.session_state).toBe("live");
    expect(updated.activity_date).toBe("2026-12-01T10:00:00Z");
    expect(updated.hold_reason).toEqual({ reason: "parked-until", label: "⏰ parked" });
    // The display vault is the row's, not the event's lower-cased raw name.
    expect(updated.vault).toBe("Private-Personal");
    // The untouched row keeps its object identity.
    expect(next[1]).toBe(rowB);
  });

  it("normalises the raw event's zero priority to null for tasks, goals and topics", () => {
    for (const kind of ["task", "goal", "topic"] as const) {
      const next = applyRowChange(
        [rowA],
        change({ kind, item: { priority: 0, updated_at: "2026-12-03T12:00:00Z" } }),
      );
      const updated = next[0] as unknown as Record<string, unknown>;
      expect(updated.priority).toBeNull();
    }
  });

  it("keeps a set priority from the raw event", () => {
    const next = applyRowChange([rowA], change({ item: { priority: 2 } }));
    expect((next[0] as unknown as Record<string, unknown>).priority).toBe(2);
  });

  it("moves a row completed from the board into Done", () => {
    const next = applyRowChange(
      [rowA],
      change({ item: { status: "completed", updated_at: "2026-12-03T12:00:00Z" } }),
    );
    const updated = next[0] as unknown as Record<string, unknown>;
    expect(updated.status).toBe("completed");
    expect(updated.phase).toBe("done");
    expect(updated.recently_completed).toBe(true);
  });

  it("clears recently_completed when a row is no longer completed", () => {
    const pinned = { ...rowA, recently_completed: true, phase: "done" } as unknown as Card;
    const next = applyRowChange(
      [pinned],
      change({ item: { status: "in_progress", phase: "execution" } }),
    );
    const updated = next[0] as unknown as Record<string, unknown>;
    expect(updated.recently_completed).toBe(false);
    expect(updated.phase).toBe("execution");
  });

  it("removes exactly the deleted row and keeps the rest identical", () => {
    const next = applyRowChange([rowA, rowB], change({ deleted: true, item: undefined as never }));
    expect(next).toEqual([rowB]);
    expect(next[0]).toBe(rowB);
  });

  it("is a no-op for a delete of an absent row", () => {
    const cards = [rowB];
    expect(applyRowChange(cards, change({ id: "gone", deleted: true }))).toBe(cards);
  });

  it("matches an existing row whose vault differs only by case", () => {
    const next = applyRowChange(
      [rowA],
      change({ vault: "private-personal", item: { title: "Renamed" } }),
    );
    expect(next).toHaveLength(1);
    expect((next[0] as unknown as { title: string }).title).toBe("Renamed");
    expect((next[0] as unknown as { vault: string }).vault).toBe("Private-Personal");
  });

  it("inserts a create (rename) with the derived link, defaults and Done phase", () => {
    const next = applyRowChange(
      [rowB],
      change({
        id: "New Task",
        path: "25 Tasks/New Task.md",
        item: {
          id: "New Task",
          title: "New Task",
          status: "completed",
          vault: "private-personal",
          updated_at: "2026-12-03T12:00:00Z",
          task_type: "task",
        },
      }),
    );

    expect(next).toHaveLength(2);
    const inserted = next[1] as unknown as Record<string, unknown>;
    expect(inserted.id).toBe("New Task");
    expect(inserted.title).toBe("New Task");
    expect(inserted.vault).toBe("private-personal");
    expect(inserted.status).toBe("completed");
    expect(inserted.phase).toBe("done");
    expect(inserted.recently_completed).toBe(true);
    expect(inserted.modified_date).toBe("2026-12-03T12:00:00Z");
    expect(inserted.open_questions).toEqual([]);
    // The response defaults the raw item lacks.
    expect(inserted.blocked).toBe(false);
    expect(inserted.blockers).toEqual([]);
    expect(inserted.upcoming).toBe(false);
    expect(inserted.deferred).toBe(false);
    expect(inserted.goals).toEqual([]);
    // A key the row shape does not own is never copied.
    expect(inserted).not.toHaveProperty("task_type");

    // The derived link must be a live in-app route, not just a well-formed
    // string: the parser returns "" on a malformed URI.
    expect(inserted.obsidian_url).toBe(
      "obsidian://open?vault=private-personal&file=25%20Tasks%2FNew%20Task.md",
    );
    expect(pageUrlFromObsidianUrl(inserted.obsidian_url as string)).toBe(
      "/v/private-personal/page/25%20Tasks/New%20Task.md",
    );
  });

  it("falls back to the event id and vault for a create with no item fields", () => {
    const next = applyRowChange(
      [],
      change({ id: "Loose", vault: "personal", path: "pages/Loose.md", item: {} }),
    );
    const inserted = next[0] as unknown as Record<string, unknown>;
    expect(inserted.title).toBe("Loose");
    expect(inserted.vault).toBe("personal");
    expect(inserted.phase).toBeUndefined();
    expect(inserted.recently_completed).toBe(false);
    expect(pageUrlFromObsidianUrl(inserted.obsidian_url as string)).toBe(
      "/v/personal/page/pages/Loose.md",
    );
  });
});

describe("applyRowChange path identity", () => {
  // The live pair observed on 2026-12-06: the row is named by its file
  // basename, while the event carries vault-api's id (a task_identifier UUID
  // after stamping, a slug before). Both carry the same vault-relative path.
  const reproRow = {
    id: "Repro Duplicate Card Probe",
    title: "Repro Duplicate Card Probe",
    status: "in_progress",
    phase: "execution",
    vault: "private-personal",
    obsidian_url:
      "obsidian://open?vault=private-personal&file=25%20Tasks/Repro%20Duplicate%20Card%20Probe.md",
    flag: false,
    open_questions: [],
  } as unknown as Card;

  it("replaces the row named by a UUID id via the shared path", () => {
    const next = applyRowChange([reproRow], {
      seq: 1,
      vault: "private-personal",
      kind: "task",
      id: "dad17338-50c7-4ec5-95fe-f1a6d3c76db4",
      path: "25 Tasks/Repro Duplicate Card Probe.md",
      deleted: false,
      item: { flag: true },
    });

    expect(next).toHaveLength(1);
    expect(next[0]).not.toBe(reproRow);
    expect((next[0] as unknown as Record<string, unknown>).flag).toBe(true);
  });

  it("replaces the row named by a slug id via the shared path", () => {
    const next = applyRowChange([reproRow], {
      seq: 1,
      vault: "private-personal",
      kind: "task",
      id: "repro-duplicate-card-probe",
      path: "25 Tasks/Repro Duplicate Card Probe.md",
      deleted: false,
      item: { flag: true },
    });

    expect(next).toHaveLength(1);
    expect((next[0] as unknown as Record<string, unknown>).flag).toBe(true);
  });

  it("does not over-match a row in the same vault with a different path", () => {
    // The id would match, so only the path check can keep this from matching.
    const next = applyRowChange(
      [rowA],
      change({ id: "t-1", path: "25 Tasks/t-other.md", item: { flag: true } }),
    );

    expect(next).toHaveLength(2);
    expect(next[0]).toBe(rowA);
  });

  it("still matches by id when the change carries no path", () => {
    const next = applyRowChange(
      [rowA],
      change({ path: "", item: { title: "Renamed" } }),
    );

    expect(next).toHaveLength(1);
    expect((next[0] as unknown as { title: string }).title).toBe("Renamed");
  });
});

describe("applyRowChange goal and topic", () => {
  it("inserts a goal without the task completed derivation", () => {
    const next = applyRowChange(
      [],
      change({
        kind: "goal",
        id: "g-1",
        path: "24 Goals/g-1.md",
        item: {
          id: "g-1",
          title: "Ship it",
          status: "completed",
          vault: "private-personal",
        },
      }),
    );
    const inserted = next[0] as unknown as Record<string, unknown>;
    expect(inserted.status).toBe("completed");
    // Only a task moves to Done on completion; a goal keeps its own phase.
    expect(inserted.phase).toBeUndefined();
    expect(inserted.recently_completed).toBe(false);
    expect(pageUrlFromObsidianUrl(inserted.obsidian_url as string)).toBe(
      "/v/private-personal/page/24%20Goals/g-1.md",
    );
  });

  it("updates an existing goal and deletes a topic by id + path", () => {
    const goalRow = {
      id: "g-1",
      title: "Ship it",
      status: "in_progress",
      vault: "Private-Personal",
      obsidian_url: "obsidian://open?vault=Private-Personal&file=24%20Goals%2Fg-1.md",
      recently_completed: false,
      open_questions: [],
    } as unknown as Card;
    const updatedGoal = applyRowChange(
      [goalRow],
      change({
        kind: "goal",
        id: "g-1",
        path: "24 Goals/g-1.md",
        item: { id: "g-1", title: "Ship it", status: "in_progress" },
      }),
    );
    expect(updatedGoal).toHaveLength(1);
    expect((updatedGoal[0] as unknown as Record<string, unknown>).vault).toBe(
      "Private-Personal",
    );

    const topicRow = {
      id: "p-1",
      title: "A topic",
      status: "in_progress",
      vault: "Private-Personal",
      obsidian_url: "obsidian://open?vault=Private-Personal&file=23%20Topics%2Fp-1.md",
      recently_completed: false,
      open_questions: [],
    } as unknown as Card;
    const deletedTopic = applyRowChange(
      [topicRow],
      change({ kind: "topic", id: "p-1", path: "23 Topics/p-1.md", deleted: true }),
    );
    expect(deletedTopic).toHaveLength(0);
  });
});

describe("the wanted state in a row frame", () => {
  it("takes the flag, who set it and running from the page", () => {
    const item = { flag: true, flag_set_by: "operator", running: true, running_set: true };
    const [row] = applyRowChange([rowA], change({ item }));
    expect(row).toMatchObject(item);
    const cleared = { flag: false, flag_set_by: "", running: true, running_set: true };
    expect(applyRowChange([row], change({ item: cleared }))[0]).toMatchObject(cleared);
  });
});
