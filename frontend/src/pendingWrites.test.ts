import { describe, expect, it } from "vitest";
import { caughtUp, expirePending, type ExpiredWrite, type PendingWrite } from "./pendingWrites";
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

  it("keeps the write in the expired set when the re-read still differs", () => {
    const h = harness();
    expirePending(h.pending, h.expired, T0 + 30000);
    const card = { flag: false };
    const entry = h.expired.get("k1");
    expect(entry && caughtUp(card, entry.fields)).toBe(false);
    expect(h.expired.has("k1")).toBe(true);
  });
});
