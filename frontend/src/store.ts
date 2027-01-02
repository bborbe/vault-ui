// The board's row store. Pure functions only: no DOM, no fetch. The store is
// one list of rows keyed by (kind, lower-cased vault, id); a `row_changed`
// event replaces, removes or inserts exactly one row and leaves every other
// row's object identity untouched, so React re-renders only the changed card.
import { hasPriority, type Card, type CardKind, type View } from "./model";

// RowChange is the `row_changed` payload: vault-api's envelope forwarded
// verbatim by the server. `item` is the raw REST item, not a board response, so
// the store maps it onto the row shape client-side.
export interface RowChange {
  seq: number;
  vault: string;
  kind: CardKind;
  id: string;
  path: string;
  deleted: boolean;
  item: Record<string, unknown>;
}

// storeKey is the store identity: kind, lower-cased vault, and id. The event's
// raw vault may differ from a loaded row's display vault only by case, so the
// lower-casing makes the lookup case-insensitive.
export function storeKey(kind: CardKind, vault: string, id: string): string {
  return `${kind}\u0000${vault.toLowerCase()}\u0000${id}`;
}

// kindOfView maps the view name to the entity kind a row carries.
export function kindOfView(view: View): CardKind {
  return view === "goals" ? "goal" : view === "topics" ? "topic" : "task";
}

// The frontmatter keys the row shape owns. Anything else on the raw item —
// path, updated_at, vault, task_type, stage, cluster — is deliberately not
// copied: the display vault and the derived keys must survive an edit.
const ITEM_KEYS = [
  "id",
  "title",
  "status",
  "phase",
  "priority",
  "assignee",
  "goals",
  "flag",
  "flag_set_by",
  "running",
  "running_set",
  "blocked_by",
  "defer_date",
  "defer_at",
  "planned_date",
  "due_date",
  "claude_session_id",
  "claude_session_host",
  "jira",
  "mode",
  "role",
  "open_questions",
] as const;

// pickItem copies only the frontmatter keys the row shape owns. A row_changed
// event forwards vault-api's raw REST item, whose priority is a Go int that
// serialises 0 for a page with no priority; the list endpoints normalise that
// to null, so the store does too and the card neither renders P0 nor sorts it
// first.
export function pickItem(item: Record<string, unknown>): Record<string, unknown> {
  const picked: Record<string, unknown> = {};
  for (const key of ITEM_KEYS) {
    if (Object.prototype.hasOwnProperty.call(item, key)) picked[key] = item[key];
  }
  if (Object.prototype.hasOwnProperty.call(picked, "priority") && !hasPriority(picked.priority)) {
    picked.priority = null;
  }
  return picked;
}

// obsidianFromPath builds the same deep link board.ObsidianURL does. The vault
// is the raw vault-cli name, which is what the server's link uses.
export function obsidianFromPath(vault: string, path: string): string {
  return `obsidian://open?vault=${encodeURIComponent(vault)}&file=${encodeURIComponent(path)}`;
}

// defaults supplies the response defaults a raw item lacks.
function defaults(_kind: CardKind): Record<string, unknown> {
  return {
    blocked: false,
    blockers: [],
    upcoming: false,
    deferred: false,
    recently_completed: false,
    goals: [],
  };
}

// withCompleted is the one completed-row derivation both branches share. Only a
// task moves to Done on completion (the server's phaseOverride); a completed
// goal or topic keeps its own phase. Without it a task completed from the board
// would stay in its old column.
function withCompleted(
  kind: CardKind,
  row: Record<string, unknown>,
): Record<string, unknown> {
  if (kind === "task" && row.status === "completed") {
    return { ...row, phase: "done", recently_completed: true };
  }
  return { ...row, recently_completed: false };
}

// rowMatchesChange reports whether a stored row is the one a change names.
//
// Identity is the note's vault-relative path, which the event's `path` and the
// row's obsidian_url both carry: vault-api names the row by its own id space (a
// `task_identifier` UUID, or a slug before one exists) while the board names it
// by `item.Name`, so the ids never match. The vault is a secondary check — the
// same path can exist in two vaults — and is read from the same link, because
// the event's `vault` is the raw vault-cli name while a loaded row's `vault` is
// the display name (which a vault_name override can change).
//
// When either side has no usable path (no link, or an empty `path`), fall back
// to the id plus that raw vault, so a frame that matched before still matches.
// searchParams.get already URL-decodes `file`, so it is never decoded again: a
// second decode throws on a filename containing `%`.
export function rowMatchesChange(row: Card, change: RowChange): boolean {
  const stored = row as unknown as Record<string, unknown>;
  const url = stored.obsidian_url as string | undefined;

  // A row with no link carries neither a path nor a raw vault: fall back to the
  // bare id.
  if (!url) return String(stored.id) === change.id;

  let rowPath: string | null = null;
  let rowVault = "";
  try {
    const params = new URL(url).searchParams;
    rowPath = params.get("file");
    rowVault = params.get("vault") ?? "";
  } catch {
    return false;
  }

  if (rowPath && change.path) {
    if (rowPath !== change.path) return false;
    return rowVault.toLowerCase() === change.vault.toLowerCase();
  }

  // Either side lacks a usable path: fall back to the id, keeping the raw-vault
  // check the id comparison always had.
  if (String(stored.id) !== change.id) return false;
  return rowVault.toLowerCase() === change.vault.toLowerCase();
}

// applyRowChange returns a new list with exactly the changed row replaced,
// removed (deleted) or inserted (a create/rename), leaving every other row's
// object identity unchanged.
export function applyRowChange(cards: Card[], change: RowChange): Card[] {
  const index = cards.findIndex((row) => rowMatchesChange(row, change));

  if (change.deleted) {
    if (index === -1) return cards;
    return [...cards.slice(0, index), ...cards.slice(index + 1)];
  }

  const item = change.item ?? {};

  if (index !== -1) {
    const row = cards[index] as unknown as Record<string, unknown>;
    const updated = withCompleted(change.kind, {
      ...row,
      ...pickItem(item),
      modified_date: item.updated_at ?? row.modified_date,
    });
    const next = [...cards];
    next[index] = updated as unknown as Card;
    return next;
  }

  const vault = (item.vault as string | undefined) ?? change.vault;
  const inserted = withCompleted(change.kind, {
    ...defaults(change.kind),
    ...pickItem(item),
    id: change.id,
    title: (item.title as string | undefined) ?? change.id,
    vault,
    obsidian_url: obsidianFromPath(vault, change.path),
    modified_date: item.updated_at,
    open_questions: item.open_questions ?? [],
  });
  return [...cards, inserted as unknown as Card];
}
