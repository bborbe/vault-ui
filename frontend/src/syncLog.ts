// syncLog is the visible twin of App's pending-write overlay: one entry per
// optimistic write whose echo has not landed yet, plus the writes that ended
// badly. A write that lands simply leaves the log; a refused write stays for
// LINGER_MS so the operator sees it instead of the card silently snapping back.
//
// App's optimistic() creates the entry on the 202 and the write's own agreeing
// row_changed (or a caught-up load) ends it, so the badge counts writes whose
// file rewrite is still outstanding. The overlay's 30 s expiry drops the value
// guard, and the 60 s linger then decides by evidence: a write whose card still
// disagrees becomes `unconfirmed` instead of vanishing as if it had landed.
// It stays until a later row or load shows the written value, a new write
// replaces it, or the operator dismisses it.

export type SyncState = "waiting" | "failed" | "unconfirmed";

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
// A failed entry stays visible this long after it ended.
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

// settle drops the entry for a write the server has caught up with, or whose
// overlay clock ran out without a verdict. A failed entry is left alone: a late
// confirmation does not erase a refusal the operator was already shown.
export function settle(log: SyncEntry[], key: string): SyncEntry[] {
  const settles = (entry: SyncEntry) =>
    entry.key === key && (entry.state === "waiting" || entry.state === "unconfirmed");
  return log.some(settles) ? log.filter((entry) => !settles(entry)) : log;
}

// unconfirm turns a waiting entry into an unconfirmed one: the evidence says
// the card still shows vault-api's value, not the written one. It does not
// expire by itself.
export function unconfirm(log: SyncEntry[], key: string): SyncEntry[] {
  const found = log.find((entry) => entry.key === key && entry.state === "waiting");
  if (!found) return log;
  return log.map((entry) => (entry === found ? { ...entry, state: "unconfirmed" } : entry));
}

// dismiss drops the entry for one card, whatever its state: the operator's
// explicit "I have seen this".
export function dismiss(log: SyncEntry[], key: string): SyncEntry[] {
  const next = log.filter((entry) => entry.key !== key);
  return next.length === log.length ? log : next;
}

function end(
  log: SyncEntry[],
  key: string,
  state: "failed" | "unconfirmed",
  now: number,
  reason?: string,
): SyncEntry[] {
  const found = log.find(
    (entry) =>
      entry.key === key && (entry.state === "waiting" || entry.state === "unconfirmed"),
  );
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

// prune forgets ended entries older than LINGER_MS. A waiting or unconfirmed
// entry is never forgotten by the clock: the operator dismisses it.
export function prune(log: SyncEntry[], now: number): SyncEntry[] {
  const kept = log.filter(
    (entry) =>
      entry.state === "waiting" ||
      entry.state === "unconfirmed" ||
      now - (entry.endedAt ?? now) < LINGER_MS,
  );
  return kept.length === log.length ? log : kept;
}

// summarize is what the badge renders: how many entries are showing and the
// worst state among them. An unconfirmed write is a problem to look at, not a
// refusal, so it turns the badge amber (slow) rather than red (failed).
export function summarize(log: SyncEntry[], now: number): { count: number; level: SyncLevel } {
  if (log.length === 0) return { count: 0, level: "none" };
  if (log.some((entry) => entry.state === "failed")) return { count: log.length, level: "failed" };
  if (
    log.some((entry) => entry.state === "unconfirmed") ||
    log.some((entry) => now - entry.startedAt >= SLOW_MS)
  ) {
    return { count: log.length, level: "slow" };
  }
  return { count: log.length, level: "ok" };
}

// describeFields renders an entry's write as `flag → true, phase → done`.
export function describeFields(fields: Record<string, unknown>): string {
  return Object.entries(fields)
    .map(([field, value]) => `${field} → ${value === null || value === undefined ? "∅" : String(value)}`)
    .join(", ");
}
