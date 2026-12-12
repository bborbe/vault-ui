// pendingWrites holds the pure halves of App's optimistic-write overlay, so
// the reconcile-on-timeout rules can be tested without rendering the board.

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
// `expired` and reports whether any expired. The write is kept in `expired`
// rather than forgotten: under load it may land after the TTL, and the next
// read settles it when the card shows its value.
//
// The sync row is NOT settled here. The 202 confirmed acceptance, so a slow
// echo is not a failure — but it is not a settled write either, and dropping
// the row made the badge go quiet while the write was still in flight, which is
// what let a lost write look like a finished one. The row stays `waiting` until
// the write's own `row_changed`, a `write_failed` frame, or the expired entry's
// LINGER_MS runs out — `prune` never ends a `waiting` row on its own.
export function expirePending(
  pending: Map<string, PendingWrite>,
  expired: Map<string, ExpiredWrite>,
  now: number,
): boolean {
  let any = false;
  for (const [key, entry] of pending) {
    if (entry.until > now) continue;
    pending.delete(key);
    expired.set(key, { fields: entry.fields, at: now });
    any = true;
  }
  return any;
}
