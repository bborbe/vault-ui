// forceCloseWait holds the wait a Force stop click performs between queueing the
// `running: false` page write and sending the reconcile nudge. The running
// route answers 202 before the vault file is rewritten, so a nudge sent at once
// can read the page as `running: true` and answer noop ("already live"). The
// click reads the page back until it shows `running: false`, bounded so the
// click still ends the session within 10 seconds, then nudges.
import type { RunningRead } from "./api";

// FORCE_CLOSE_WAIT_MS bounds the read-back: a Force stop click must end the
// session within 10 seconds, so the wait stops at 8 seconds and the nudge goes
// out with whatever the page shows.
export const FORCE_CLOSE_WAIT_MS = 8000;

// FORCE_CLOSE_POLL_MS is the pause between two page reads.
export const FORCE_CLOSE_POLL_MS = 200;

export interface WaitForRunningFalseOptions {
  timeoutMs?: number;
  intervalMs?: number;
  now?: () => number;
  sleep?: (ms: number) => Promise<void>;
}

// waitForRunningFalse reads the page back until it shows `running: false`, or
// the bound passes. It resolves true when the write was seen landing and false
// when the bound expired first; a failed read is not a landed write and keeps
// polling until the bound.
export async function waitForRunningFalse(
  read: () => Promise<RunningRead | undefined>,
  options: WaitForRunningFalseOptions = {},
): Promise<boolean> {
  const timeoutMs = options.timeoutMs ?? FORCE_CLOSE_WAIT_MS;
  const intervalMs = options.intervalMs ?? FORCE_CLOSE_POLL_MS;
  const now = options.now ?? Date.now;
  const sleep =
    options.sleep ??
    ((ms: number) => new Promise<void>((resolve) => window.setTimeout(resolve, ms)));
  const deadline = now() + timeoutMs;
  for (;;) {
    try {
      const row = await read();
      if (row && row.running_set && !row.running) return true;
    } catch {
      // A failed read proves nothing about the write; keep polling.
    }
    if (now() >= deadline) return false;
    await sleep(Math.min(intervalMs, deadline - now()));
  }
}
