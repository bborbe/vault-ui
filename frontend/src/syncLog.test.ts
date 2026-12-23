import { describe, expect, it } from "vitest";
import {
  LINGER_MS,
  SLOW_MS,
  addWaiting,
  describeFields,
  dismiss,
  fail,
  prune,
  settle,
  summarize,
  unconfirm,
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

  it("forgets ended rows after LINGER_MS but never a waiting one", () => {
    let log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    log = fail(log, "k1", "Card one", "x", T0);
    log = addWaiting(log, "k2", "Card two", { phase: "done" }, T0);
    expect(prune(log, T0 + LINGER_MS - 1)).toHaveLength(2);
    const pruned = prune(log, T0 + LINGER_MS);
    expect(pruned).toHaveLength(1);
    expect(pruned[0].key).toBe("k2");
  });

  it("turns a waiting write unconfirmed, which is amber and never expires by itself", () => {
    let log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    log = unconfirm(log, "k1");
    expect(log[0].state).toBe("unconfirmed");
    expect(summarize(log, T0 + LINGER_MS * 10)).toEqual({ count: 1, level: "slow" });
    expect(prune(log, T0 + LINGER_MS * 10)).toHaveLength(1);
  });

  it("reports unconfirmed as slow, not failed, and failed still wins", () => {
    let log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    log = unconfirm(log, "k1");
    log = fail(log, "k2", "Card two", "refused", T0);
    expect(summarize(log, T0)).toEqual({ count: 2, level: "failed" });
  });

  it("ends an unconfirmed write when a later row shows the written value", () => {
    let log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    log = unconfirm(log, "k1");
    expect(settle(log, "k1")).toHaveLength(0);
  });

  it("drops an unconfirmed write when the operator dismisses it", () => {
    let log = addWaiting([], "k1", "Card one", { flag: true }, T0);
    log = unconfirm(log, "k1");
    expect(dismiss(log, "k1")).toHaveLength(0);
    expect(dismiss(log, "other")).toBe(log);
  });

  it("describes fields", () => {
    expect(describeFields({ flag: true, assignee: null })).toBe("flag → true, assignee → ∅");
  });
});
