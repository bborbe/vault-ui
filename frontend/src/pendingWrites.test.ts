import { describe, expect, it } from "vitest";
import {
  caughtUp,
  evidenceOfLostWrite,
  expirePending,
  fileKey,
  lingerNeedsServer,
  lingerVerdict,
  pendingWriteKeys,
  settleOnPendingAnswer,
  type ExpiredWrite,
  type PendingWrite,
} from "./pendingWrites";
import { addWaiting, type SyncEntry } from "./syncLog";

const T0 = 1_000_000;

function harness() {
  let log: SyncEntry[] = addWaiting([], "k1", "Card one", { flag: true }, T0);
  const setSyncLog = (update: (current: SyncEntry[]) => SyncEntry[]) => {
    log = update(log);
  };
  const pending = new Map<string, PendingWrite>([["k1", { fields: { flag: true }, until: T0 + 30000 }]]);
  const expired = new Map<string, ExpiredWrite>();
  return { pending, expired, setSyncLog, log: () => log };
}

describe("pendingWrites", () => {
  it("keeps a write pending until its overlay runs out", () => {
    const h = harness();
    expect(expirePending(h.pending, h.expired, T0 + 29999)).toBe(false);
    expect(h.pending.size).toBe(1);
    expect(h.log()[0].state).toBe("waiting");
  });

  it("keeps claiming the write when the overlay runs out, keeping it for the re-read", () => {
    const h = harness();
    expect(expirePending(h.pending, h.expired, T0 + 30000)).toBe(true);
    // A slow echo is not a failure, but it is not a settled write either: the
    // row keeps claiming it until the frame or the linger ends it, so a lost
    // write cannot look like a finished one.
    expect(h.log()).toHaveLength(1);
    expect(h.log()[0].state).toBe("waiting");
    expect(h.expired.get("k1")?.fields).toEqual({ flag: true });
  });

  it("recognises a write that landed after its overlay expired", () => {
    const h = harness();
    expirePending(h.pending, h.expired, T0 + 30000);
    const card = { flag: true };
    const entry = h.expired.get("k1");
    expect(entry && caughtUp(card, entry.fields)).toBe(true);
  });

  it("reports a lost write only when the card is in view and still disagrees", () => {
    expect(evidenceOfLostWrite({ flag: false }, { flag: true })).toBe(true);
    expect(evidenceOfLostWrite({ flag: true }, { flag: true })).toBe(false);
    expect(evidenceOfLostWrite(undefined, { flag: true })).toBe(false);
  });

  it("keeps the write in the expired set when the re-read still differs", () => {
    const h = harness();
    expirePending(h.pending, h.expired, T0 + 30000);
    const card = { flag: false };
    const entry = h.expired.get("k1");
    expect(entry && caughtUp(card, entry.fields)).toBe(false);
    expect(h.expired.has("k1")).toBe(true);
  });
});

describe("pending-write answers", () => {
  it("keys the server's list the same way the board keys its entries", () => {
    expect(fileKey("task", "private-personal", "Migrate")).toBe(
      "task\u0000private-personal\u0000Migrate",
    );
    const keys = pendingWriteKeys([
      { vault: "private-personal", item_kind: "task", task_id: "Migrate" },
      { vault: "other", item_kind: "goal", task_id: "Ship" },
    ]);
    expect(keys.has(fileKey("task", "private-personal", "Migrate"))).toBe(true);
    expect(keys.has(fileKey("goal", "other", "Ship"))).toBe(true);
    expect(keys.size).toBe(2);
    expect(pendingWriteKeys(undefined).size).toBe(0);
  });

  it("settles only candidates the server no longer lists as pending", () => {
    const answer = pendingWriteKeys([
      { vault: "v", item_kind: "task", task_id: "Held" },
    ]);
    expect(settleOnPendingAnswer(["task\u0000v\u0000Held", "task\u0000v\u0000Landed"], answer)).toEqual([
      "task\u0000v\u0000Landed",
    ]);
  });

  it("asks the server only when the card agrees or is not in view", () => {
    expect(lingerNeedsServer({ flag: false }, { flag: true })).toBe(false);
    expect(lingerNeedsServer({ flag: true }, { flag: true })).toBe(true);
    expect(lingerNeedsServer(undefined, { flag: true })).toBe(true);
  });

  it("turns the server's answer into unconfirmed or settled", () => {
    expect(lingerVerdict(true)).toBe("unconfirmed");
    expect(lingerVerdict(false)).toBe("settle");
  });
});
