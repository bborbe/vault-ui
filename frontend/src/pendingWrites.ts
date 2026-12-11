// pendingWrites holds the pure halves of App's optimistic-write overlay, so
// the reconcile-on-timeout rules can be tested without rendering the board.

import { settle, type SyncEntry } from "./syncLog";

export interface PendingWrite {
  fields: Record<string, unknown>;
  until: number;
}

export interface ExpiredWrite {
  fields: Record<string, unknown>;
  at: number;
}

// caughtUp reports whether a card already carries every field a write set.
export function caughtUp(card: unknown, fields: Record<string, unknown>): boolean {
  const row = card as Record<string, unknown>;
  return Object.entries(fields).every(([field, value]) => row[field] === value);
}

// expirePending moves every pending write whose overlay ran out into
// `expired`, drops its sync row, and reports whether any expired. The write is
// kept in `expired` rather than forgotten: under load it may land after the
// TTL, and the next read settles it when the card shows its value. The badge
// row leaves silently — the 202 already confirmed the write, so a slow echo is
// not a failure.
export function expirePending(
  pending: Map<string, PendingWrite>,
  expired: Map<string, ExpiredWrite>,
  now: number,
  setSyncLog: (update: (log: SyncEntry[]) => SyncEntry[]) => void,
): boolean {
  let any = false;
  for (const [key, entry] of pending) {
    if (entry.until > now) continue;
    pending.delete(key);
    expired.set(key, { fields: entry.fields, at: now });
    setSyncLog((log) => settle(log, key));
    any = true;
  }
  return any;
}
