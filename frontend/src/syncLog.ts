// syncLog is the visible twin of App's pending-write overlay: one entry per
// optimistic write the board is still waiting on, plus the writes that ended
// badly. A write that lands simply leaves the log; a refused or timed-out write
// stays for LINGER_MS so the operator sees it instead of the card silently
// snapping back.
//
// Since a write settles on its own 202 (docs/optimistic-writes.md), App no
// longer creates a `waiting` entry: the badge shows only writes that ended
// badly. The state stays in the machine because it is what `fail` and `timeOut`
// transition out of, and addWaiting is how the tests build such an entry.

export type SyncState = "waiting" | "failed" | "timed_out";

export interface SyncEntry {
  key: string;
  title: string;
  fields: Record<string, unknown>;
  startedAt: number;
  state: SyncState;
  reason?: string;
  endedAt?: number;
}

export type SyncLevel = "none" | "ok" | "slow" | "failed";

// A write still waiting after SLOW_MS turns the badge amber.
export const SLOW_MS = 10000;
// A failed or timed-out entry stays visible this long after it ended.
export const LINGER_MS = 60000;

// addWaiting records a newly queued write, replacing any entry for the same
// card: the newest write is the one the board is now waiting on.
export function addWaiting(
  log: SyncEntry[],
  key: string,
  title: string,
  fields: Record<string, unknown>,
  now: number,
): SyncEntry[] {
  return [
    ...log.filter((entry) => entry.key !== key),
    { key, title, fields, startedAt: now, state: "waiting" },
  ];
}

// settle drops the entry for a write the server has caught up with. A
// timed-out entry is dropped too: the overlay's clock ran out, but a later
// read or event showing the written value proves the write landed, so the
// row must not keep claiming it failed.
export function settle(log: SyncEntry[], key: string): SyncEntry[] {
  const settles = (entry: SyncEntry) =>
    entry.key === key && (entry.state === "waiting" || entry.state === "timed_out");
  return log.some(settles) ? log.filter((entry) => !settles(entry)) : log;
}

function end(
  log: SyncEntry[],
  key: string,
  state: Exclude<SyncState, "waiting">,
  now: number,
  reason?: string,
): SyncEntry[] {
  const found = log.find((entry) => entry.key === key && entry.state === "waiting");
  if (!found) return log;
  return log.map((entry) => (entry === found ? { ...entry, state, reason, endedAt: now } : entry));
}

// fail marks a refused write. A refusal for a card with no waiting entry (it
// raced ahead of its own 202) is still recorded, under the key alone.
export function fail(
  log: SyncEntry[],
  key: string,
  title: string,
  reason: string,
  now: number,
): SyncEntry[] {
  const next = end(log, key, "failed", now, reason);
  if (next !== log) return next;
  return [...log, { key, title, fields: {}, startedAt: now, state: "failed", reason, endedAt: now }];
}

// timeOut marks a write the server never confirmed within the overlay's life.
export function timeOut(log: SyncEntry[], key: string, now: number): SyncEntry[] {
  return end(log, key, "timed_out", now);
}

// prune forgets ended entries older than LINGER_MS.
export function prune(log: SyncEntry[], now: number): SyncEntry[] {
  const kept = log.filter(
    (entry) => entry.state === "waiting" || now - (entry.endedAt ?? now) < LINGER_MS,
  );
  return kept.length === log.length ? log : kept;
}

// summarize is what the badge renders: how many entries are showing and the
// worst state among them.
export function summarize(log: SyncEntry[], now: number): { count: number; level: SyncLevel } {
  if (log.length === 0) return { count: 0, level: "none" };
  if (log.some((entry) => entry.state !== "waiting")) return { count: log.length, level: "failed" };
  if (log.some((entry) => now - entry.startedAt >= SLOW_MS)) return { count: log.length, level: "slow" };
  return { count: log.length, level: "ok" };
}

// describeFields renders an entry's write as `flag → true, phase → done`.
export function describeFields(fields: Record<string, unknown>): string {
  return Object.entries(fields)
    .map(([field, value]) => `${field} → ${value === null || value === undefined ? "∅" : String(value)}`)
    .join(", ");
}
