// pendingWrites holds the pure halves of App's optimistic-write overlay, so
// the reconcile-on-timeout rules can be tested without rendering the board.
import type { Card } from "./model";

export interface PendingWrite {
  fields: Record<string, unknown>;
  until: number;
  // card is the card as clicked, kept so a late frame can be matched against
  // the entry even after the card has left the loaded view.
  card?: Card;
}

export interface ExpiredWrite {
  fields: Record<string, unknown>;
  at: number;
  card?: Card;
}

export interface UnconfirmedWrite {
  fields: Record<string, unknown>;
  card?: Card;
}

// fileKey names a card the way App holds its optimistic entries: kind, vault
// and file name joined by NUL, so a kind or vault cannot collide with a name.
export function fileKey(kind: string, vault: string, name: string): string {
  return [kind, vault, name].join("\u0000");
}

// pendingWriteKeys turns the server's unconfirmed-write list into the set of
// entry keys it still holds as pending.
export function pendingWriteKeys(
  writes: { vault: string; item_kind: string; task_id: string }[] | undefined,
): Set<string> {
  return new Set(
    (writes ?? []).map((write) => fileKey(write.item_kind, write.vault, write.task_id)),
  );
}

// settleOnPendingAnswer picks the caught-up candidates the server's answer
// lets settle: a candidate the server no longer lists as pending has really
// landed; one it still lists stays held.
export function settleOnPendingAnswer(candidates: string[], answer: Set<string>): string[] {
  return candidates.filter((key) => !answer.has(key));
}

// lingerNeedsServer reports whether the linger has to ask the server before
// deciding: only a card in view that still disagrees is evidence on its own.
export function lingerNeedsServer(
  card: unknown | undefined,
  fields: Record<string, unknown>,
): boolean {
  return !evidenceOfLostWrite(card, fields);
}

// lingerVerdict turns the server's answer into the linger's verdict: a write
// the server still holds as pending is unconfirmed, one it no longer holds
// settles silently.
export function lingerVerdict(stillPending: boolean): "unconfirmed" | "settle" {
  return stillPending ? "unconfirmed" : "settle";
}

// evidenceOfLostWrite decides whether an expired write that outlived its linger
// is reported as unconfirmed without asking the server. Only a card in the
// loaded view whose fields still disagree with the written ones is evidence of
// a lost write; a card not in the view, or one that agrees, asks the server
// whether it still holds the write.
export function evidenceOfLostWrite(
  card: unknown | undefined,
  fields: Record<string, unknown>,
): boolean {
  return card !== undefined && card !== null && !caughtUp(card, fields);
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
    expired.set(key, { fields: entry.fields, at: now, card: entry.card });
    any = true;
  }
  return any;
}
