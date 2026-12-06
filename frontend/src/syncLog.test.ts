import { describe, expect, it } from "vitest";
import {
  LINGER_MS,
  SLOW_MS,
  addWaiting,
  describeFields,
  fail,
  prune,
  settle,
  summarize,
  timeOut,
  type SyncEntry,
} from "./syncLog";

const T0 = 1_000_000;

describe("syncLog", () => {
  it("counts a waiting write and drops it once it lands", () => {
    let log: SyncEntry[] = addWaiting([], "k1", "Card one", { flag: true }, T0);
    expect(summarize(log, T0)).toEqual({ count: 1, level: "ok" });
    log = settle(log, "k1");
    expect(summarize(log, T0)).toEqual({ count: 0, level: "none" });
  });

  it("replaces an earlier waiting write for the same card", () => {
    let log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    log = addWaiting(log, "k1", "Card one", { flag: false }, T0 + 100);
    expect(log).toHaveLength(1);
    expect(log[0].fields).toEqual({ flag: false });
  });

  it("turns amber when a write waits past SLOW_MS", () => {
    const log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    expect(summarize(log, T0 + SLOW_MS).level).toBe("slow");
  });

  it("keeps a refused write visible with its reason", () => {
    let log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    log = fail(log, "k1", "Card one", "file locked", T0 + 500);
    expect(log[0]).toMatchObject({ state: "failed", reason: "file locked", endedAt: T0 + 500 });
    expect(summarize(log, T0 + 500)).toEqual({ count: 1, level: "failed" });
    // A late confirmation does not erase the failure.
    expect(settle(log, "k1")).toBe(log);
  });

  it("records a refusal that arrived before its own write was tracked", () => {
    const log = fail([], "k2", "Card two", "refused", T0);
    expect(log).toHaveLength(1);
    expect(log[0].state).toBe("failed");
  });

  it("marks a write that expired unconfirmed as timed out instead of dropping it", () => {
    let log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    log = timeOut(log, "k1", T0 + 30000);
    expect(log[0].state).toBe("timed_out");
    expect(summarize(log, T0 + 30000).level).toBe("failed");
  });

  it("clears a timed-out row once a late read shows the write landed", () => {
    let log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    log = timeOut(log, "k1", T0 + 30000);
    log = settle(log, "k1");
    expect(log).toHaveLength(0);
    expect(summarize(log, T0 + 31000).level).toBe("none");
  });

  it("forgets ended rows after LINGER_MS but never a waiting one", () => {
    let log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    log = fail(log, "k1", "Card one", "x", T0);
    log = addWaiting(log, "k2", "Card two", { phase: "done" }, T0);
    expect(prune(log, T0 + LINGER_MS - 1)).toHaveLength(2);
    const pruned = prune(log, T0 + LINGER_MS);
    expect(pruned).toHaveLength(1);
    expect(pruned[0].key).toBe("k2");
  });

  it("describes fields", () => {
    expect(describeFields({ flag: true, assignee: null })).toBe("flag → true, assignee → ∅");
  });
});
