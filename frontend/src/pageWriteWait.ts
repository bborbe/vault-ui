// pageWriteWait holds the wait a card click performs between queueing a page
// write (Start/Stop, mode, Force stop) and sending the reconcile nudge. The
// PATCH routes answer 202 before the vault file is rewritten, so a nudge sent at
// once can read the page's old value and answer noop. The click reads the page
// back until the written field shows the wanted value, bounded so a stalled
// write cannot hold the click forever, then nudges.
import type { RunningRead } from "./api";

// PAGE_WRITE_POLL_MS is the pause between two page reads.
export const PAGE_WRITE_POLL_MS = 200;

// PAGE_WRITE_WAIT_MS bounds the read-back for a Start/Stop or mode click. The
// mode write at 16:03 on 2026-12-22 took ~48 s to land on the page (it queued
// behind another vault-api write), so the 8 s Force stop bound would have
// expired first and nudged against the old value. 60 s covers that queue with
// margin while still ending a click whose write never lands.
export const PAGE_WRITE_WAIT_MS = 60000;

// FORCE_CLOSE_WAIT_MS bounds the Force stop read-back: a Force stop click must
// end the session within 10 seconds, so the wait stops at 8 seconds and the
// nudge goes out with whatever the page shows.
export const FORCE_CLOSE_WAIT_MS = 8000;

// FORCE_CLOSE_POLL_MS is the pause between two page reads for Force stop.
export const FORCE_CLOSE_POLL_MS = 200;

export interface PageWriteWaitOptions {
  timeoutMs?: number;
  intervalMs?: number;
  now?: () => number;
  sleep?: (ms: number) => Promise<void>;
  /** Ends the wait early, as not landed: the write was refused or superseded. */
  signal?: AbortSignal;
}

// PageWriteMatcher says whether a page read shows the wanted value.
export type PageWriteMatcher = (row: RunningRead) => boolean;

// runningIs matches a page that has the running key set to wanted.
export function runningIs(wanted: boolean): PageWriteMatcher {
  return (row) => row.running_set && row.running === wanted;
}

// modeIs matches a page whose mode field shows wanted.
export function modeIs(wanted: string): PageWriteMatcher {
  return (row) => row.mode === wanted;
}

// flagLanded matches a page carrying the operator's flag and `running: true`,
// which vault-api writes together. It reads the provenance and not `flag`: the
// board overlays `flag` before the page shows it.
export const flagLanded: PageWriteMatcher = (row) =>
  row.flag_set_by === "operator" && runningIs(true)(row);

// unflagStopLanded matches a page after "Unflag and stop": the provenance went
// with the flag, and `running: false` is there.
export const unflagStopLanded: PageWriteMatcher = (row) =>
  row.flag_set_by === "" && runningIs(false)(row);

// waitForPageWrite reads the page back until it shows the wanted value with no
// write to the row still queued, or the bound passes. The queue matters when two
// clicks follow each other: the page from before both can already show what the
// second one wants. Each read is aborted at the deadline so a stalled request
// cannot hold the click past the bound. It resolves true when the write was
// seen landing and false when the bound expired first; a failed or timed-out
// read is not a landed write and keeps polling until the bound.
export async function waitForPageWrite(
  read: (signal: AbortSignal) => Promise<RunningRead | undefined>,
  landed: PageWriteMatcher,
  options: PageWriteWaitOptions = {},
): Promise<boolean> {
  const timeoutMs = options.timeoutMs ?? PAGE_WRITE_WAIT_MS;
  const intervalMs = options.intervalMs ?? PAGE_WRITE_POLL_MS;
  const now = options.now ?? Date.now;
  const sleep =
    options.sleep ??
    ((ms: number) => new Promise<void>((resolve) => window.setTimeout(resolve, ms)));
  const deadline = now() + timeoutMs;
  for (;;) {
    const remaining = deadline - now();
    if (remaining <= 0 || options.signal?.aborted) return false;
    const controller = new AbortController();
    const cancel = () => controller.abort();
    options.signal?.addEventListener("abort", cancel, { once: true });
    const timer = window.setTimeout(() => controller.abort(), remaining);
    try {
      const row = await readWithinAbort(read, controller.signal);
      if (row && !row.write_pending && landed(row)) return !options.signal?.aborted;
    } catch {
      // A failed or timed-out read proves nothing about the write; keep
      // polling until the bound.
    } finally {
      window.clearTimeout(timer);
      options.signal?.removeEventListener("abort", cancel);
    }
    const left = deadline - now();
    if (left <= 0) return false;
    await sleep(Math.min(intervalMs, left));
  }
}

// waitForRunning waits until the page shows the wanted `running` value, using
// the general Start/Stop bound.
export function waitForRunning(
  read: (signal: AbortSignal) => Promise<RunningRead | undefined>,
  wanted: boolean,
  options: PageWriteWaitOptions = {},
): Promise<boolean> {
  return waitForPageWrite(read, runningIs(wanted), {
    timeoutMs: PAGE_WRITE_WAIT_MS,
    ...options,
  });
}

// waitForMode waits until the page shows the wanted `mode` value, using the
// general Start/Stop bound.
export function waitForMode(
  read: (signal: AbortSignal) => Promise<RunningRead | undefined>,
  wanted: string,
  options: PageWriteWaitOptions = {},
): Promise<boolean> {
  return waitForPageWrite(read, modeIs(wanted), {
    timeoutMs: PAGE_WRITE_WAIT_MS,
    ...options,
  });
}

// waitForRunningFalse reads the page back until it shows `running: false`, or
// the Force stop bound passes.
export function waitForRunningFalse(
  read: (signal: AbortSignal) => Promise<RunningRead | undefined>,
  options: PageWriteWaitOptions = {},
): Promise<boolean> {
  return waitForPageWrite(read, runningIs(false), {
    timeoutMs: FORCE_CLOSE_WAIT_MS,
    intervalMs: FORCE_CLOSE_POLL_MS,
    ...options,
  });
}

// readWithinAbort races the read against the signal so a request that never
// answers cannot hold the loop past the deadline.
function readWithinAbort(
  read: (signal: AbortSignal) => Promise<RunningRead | undefined>,
  signal: AbortSignal,
): Promise<RunningRead | undefined> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(new Error("read timed out"));
      return;
    }
    const onAbort = () => reject(new Error("read timed out"));
    signal.addEventListener("abort", onAbort, { once: true });
    read(signal).then(
      (row) => {
        signal.removeEventListener("abort", onAbort);
        resolve(row);
      },
      (err) => {
        signal.removeEventListener("abort", onAbort);
        reject(err);
      },
    );
  });
}
