import { describe, expect, it } from "vitest";
import { caughtUp, expirePending, type ExpiredWrite, type PendingWrite } from "./pendingWrites";
import { addWaiting, settle, type SyncEntry } from "./syncLog";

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
    expect(expirePending(h.pending, h.expired, T0 + 29999, h.setSyncLog)).toBe(false);
    expect(h.pending.size).toBe(1);
    expect(h.log()[0].state).toBe("waiting");
  });

  it("settles a write that landed after its overlay expired", () => {
    const h = harness();
    expect(expirePending(h.pending, h.expired, T0 + 30000, h.setSyncLog)).toBe(true);
    expect(h.log()[0].state).toBe("timed_out");
    // The re-read shows the written value: the row reconciles to settled.
    const card = { flag: true };
    const entry = h.expired.get("k1");
    expect(entry && caughtUp(card, entry.fields)).toBe(true);
    h.setSyncLog((log) => settle(log, "k1"));
    expect(h.log()).toHaveLength(0);
  });

  it("keeps a write timed out when the re-read still differs", () => {
    const h = harness();
    expirePending(h.pending, h.expired, T0 + 30000, h.setSyncLog);
    const card = { flag: false };
    const entry = h.expired.get("k1");
    expect(entry && caughtUp(card, entry.fields)).toBe(false);
    expect(h.log()[0].state).toBe("timed_out");
  });
});
