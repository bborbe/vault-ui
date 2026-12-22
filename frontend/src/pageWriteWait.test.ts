import { describe, expect, it } from "vitest";
import type { RunningRead } from "./api";
import {
  flagLanded,
  PAGE_WRITE_WAIT_MS,
  unflagStopLanded,
  waitForMode,
  waitForPageWrite,
  waitForRunning,
  waitForRunningFalse,
} from "./pageWriteWait";

// fakeClock is the injectable time source the wait takes: sleep advances the
// clock so the bound is reached without a real wait.
function fakeClock() {
  let now = 0;
  const slept: number[] = [];
  return {
    now: () => now,
    sleep: async (ms: number) => {
      slept.push(ms);
      now += ms;
    },
    slept,
  };
}

describe("waitForRunningFalse", () => {
  it("returns at once when the page already shows running false", async () => {
    const clock = fakeClock();
    let reads = 0;
    const landed = await waitForRunningFalse(
      async () => {
        reads++;
        return { running: false, running_set: true };
      },
      { now: clock.now, sleep: clock.sleep },
    );
    expect(landed).toBe(true);
    expect(reads).toBe(1);
    expect(clock.slept).toEqual([]);
  });

  it("reads the page back until the queued write shows running false", async () => {
    const clock = fakeClock();
    const pages: RunningRead[] = [
      { running: true, running_set: true },
      { running: true, running_set: true },
      { running: false, running_set: true },
    ];
    let reads = 0;
    const landed = await waitForRunningFalse(
      async () => pages[Math.min(reads++, pages.length - 1)],
      { now: clock.now, sleep: clock.sleep, intervalMs: 200, timeoutMs: 1000 },
    );
    expect(landed).toBe(true);
    expect(reads).toBe(3);
    expect(clock.slept).toEqual([200, 200]);
  });

  it("gives up at the bound when the page still shows running true", async () => {
    const clock = fakeClock();
    let reads = 0;
    const landed = await waitForRunningFalse(
      async () => {
        reads++;
        return { running: true, running_set: true };
      },
      { now: clock.now, sleep: clock.sleep, intervalMs: 200, timeoutMs: 1000 },
    );
    expect(landed).toBe(false);
    expect(clock.now()).toBe(1000);
    expect(reads).toBe(5);
  });

  it("keeps polling through a failed read and still sees the write land", async () => {
    const clock = fakeClock();
    let reads = 0;
    const landed = await waitForRunningFalse(
      async () => {
        reads++;
        if (reads === 1) throw new Error("read failed");
        return { running: false, running_set: true };
      },
      { now: clock.now, sleep: clock.sleep, intervalMs: 200, timeoutMs: 1000 },
    );
    expect(landed).toBe(true);
    expect(reads).toBe(2);
  });

  it("does not treat a page with no running key as the write landing", async () => {
    const clock = fakeClock();
    const landed = await waitForRunningFalse(
      async () => ({ running: false, running_set: false }),
      { now: clock.now, sleep: clock.sleep, intervalMs: 200, timeoutMs: 400 },
    );
    expect(landed).toBe(false);
  });

  it("treats a missing row as not landed yet", async () => {
    const clock = fakeClock();
    const landed = await waitForRunningFalse(
      async () => undefined,
      { now: clock.now, sleep: clock.sleep, intervalMs: 200, timeoutMs: 400 },
    );
    expect(landed).toBe(false);
  });

  it("aborts a stalled read at the bound instead of waiting forever", async () => {
    const started = Date.now();
    let sawAbort = false;
    const landed = await waitForRunningFalse(
      (signal) =>
        new Promise<RunningRead | undefined>(() => {
          signal.addEventListener("abort", () => {
            sawAbort = true;
          });
        }),
      { timeoutMs: 80, intervalMs: 20 },
    );
    expect(landed).toBe(false);
    expect(sawAbort).toBe(true);
    expect(Date.now() - started).toBeLessThan(1000);
  });
});

describe("waitForMode", () => {
  it("returns at once when the page already shows the wanted mode", async () => {
    const clock = fakeClock();
    let reads = 0;
    const landed = await waitForMode(
      async () => {
        reads++;
        return { running: false, running_set: true, mode: "headless" };
      },
      "headless",
      { now: clock.now, sleep: clock.sleep },
    );
    expect(landed).toBe(true);
    expect(reads).toBe(1);
    expect(clock.slept).toEqual([]);
  });

  it("reads the page back until the queued mode write lands", async () => {
    const clock = fakeClock();
    const pages: RunningRead[] = [
      { running: false, running_set: true, mode: "interactive" },
      { running: false, running_set: true, mode: "interactive" },
      { running: false, running_set: true, mode: "headless" },
    ];
    let reads = 0;
    const landed = await waitForMode(
      async () => pages[Math.min(reads++, pages.length - 1)],
      "headless",
      { now: clock.now, sleep: clock.sleep, intervalMs: 200, timeoutMs: 1000 },
    );
    expect(landed).toBe(true);
    expect(reads).toBe(3);
  });

  it("gives up at the bound when the page still shows the old mode", async () => {
    const clock = fakeClock();
    const landed = await waitForMode(
      async () => ({ running: false, running_set: true, mode: "interactive" }),
      "headless",
      { now: clock.now, sleep: clock.sleep, intervalMs: 200, timeoutMs: 1000 },
    );
    expect(landed).toBe(false);
    expect(clock.now()).toBe(1000);
  });

  it("bounds the mode wait at 60 s, covering the measured ~48 s write", async () => {
    const clock = fakeClock();
    const landed = await waitForMode(
      async () => ({ running: false, running_set: true, mode: "interactive" }),
      "headless",
      { now: clock.now, sleep: clock.sleep, intervalMs: 200 },
    );
    expect(landed).toBe(false);
    expect(clock.now()).toBe(PAGE_WRITE_WAIT_MS);
    expect(PAGE_WRITE_WAIT_MS).toBeGreaterThan(48000);
  });
});

describe("waitForRunning", () => {
  it("waits until the page shows the wanted running value", async () => {
    const clock = fakeClock();
    const pages: RunningRead[] = [
      { running: false, running_set: true },
      { running: true, running_set: true },
    ];
    let reads = 0;
    const landed = await waitForRunning(
      async () => pages[Math.min(reads++, pages.length - 1)],
      true,
      { now: clock.now, sleep: clock.sleep, intervalMs: 200, timeoutMs: 1000 },
    );
    expect(landed).toBe(true);
    expect(reads).toBe(2);
  });

  it("does not treat a page with no running key as the write landing", async () => {
    const clock = fakeClock();
    const landed = await waitForRunning(
      async () => ({ running: true, running_set: false }),
      true,
      { now: clock.now, sleep: clock.sleep, intervalMs: 200, timeoutMs: 400 },
    );
    expect(landed).toBe(false);
  });
});

describe("flag writes", () => {
  const page = (flag_set_by: string, running: boolean, running_set = true): RunningRead => ({
    running,
    running_set,
    flag_set_by,
  });

  it("has landed only when the page shows both halves", () => {
    expect(flagLanded(page("operator", true))).toBe(true);
    expect(flagLanded(page("", true))).toBe(false);
    expect(flagLanded(page("operator", false))).toBe(false);
    expect(unflagStopLanded(page("", false))).toBe(true);
    expect(unflagStopLanded(page("operator", false))).toBe(false);
    expect(unflagStopLanded(page("", true))).toBe(false);
    expect(unflagStopLanded(page("", false, false))).toBe(false);
  });

  it("does not take the page from before the write for the written page", async () => {
    const clock = fakeClock();
    const pages: RunningRead[] = [
      { ...page("", false), write_pending: true },
      { ...page("operator", true), write_pending: true },
      page("", false),
    ];
    let reads = 0;
    const landed = await waitForPageWrite(async () => pages[Math.min(reads++, 2)], unflagStopLanded, {
      now: clock.now,
      sleep: clock.sleep,
    });
    expect(landed).toBe(true);
    expect(reads).toBe(3);
  });

  it("ends a wait whose write was refused, even while a read hangs", async () => {
    const abort = new AbortController();
    const waiting = waitForPageWrite(() => new Promise(() => undefined), flagLanded, {
      signal: abort.signal,
      intervalMs: 1,
    });
    abort.abort();
    expect(await waiting).toBe(false);
  });
});
