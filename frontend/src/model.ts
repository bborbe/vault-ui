// The board's view model. Pure functions only: no DOM, no fetch. The column
// vocabulary, the per-kind fallbacks, the sort profiles and the card slots are
// ported from the old app.js so the e2e suite's DOM contract keeps meaning the
// same thing.
import type { GoalResponse, TaskResponse, TopicResponse } from "./types";

export type CardKind = "task" | "goal" | "topic";
export type View = "tasks" | "goals" | "topics";
export type Card = TaskResponse | GoalResponse | TopicResponse;

// The closed status enum, in display order.
export const ALL_STATUSES = [
  "next",
  "in_progress",
  "backlog",
  "completed",
  "hold",
  "aborted",
] as const;

export const PHASE_COLUMNS = [
  "todo",
  "planning",
  "execution",
  "ai_review",
  "human_review",
  "done",
] as const;

// The column a card with no recognised phase falls into. Tasks fall back to
// todo (actionable and unstarted); goals and topics fall back to the "—"
// column, because the board never writes their phase itself.
export const UNKNOWN_COLUMN = "unknown";

export const PHASE_LABELS: Record<string, string> = {
  todo: "Todo",
  planning: "Planning",
  in_progress: "Execution",
  execution: "Execution",
  ai_review: "AI Review",
  human_review: "Human Review",
  done: "Done",
  unknown: "—",
};

// defaultStatuses is the kind-aware default applied only on first load, when
// the URL carries no `status` at all. A view switch never rewrites it: the
// filter belongs to the operator, not to the view.
export function defaultStatuses(view: View): string[] {
  if (view === "goals" || view === "topics") {
    return ["backlog", "next", "in_progress", "hold", "completed"];
  }
  return ["in_progress", "hold", "completed"];
}

// columnsFor returns the column order for a view. The unknown column is only
// rendered for goals and topics; the tasks view never shows it.
export function columnsFor(kind: CardKind): string[] {
  return kind === "task"
    ? [...PHASE_COLUMNS]
    : [...PHASE_COLUMNS, UNKNOWN_COLUMN];
}

// columnFor maps a card to its column. `in_progress` is the legacy spelling of
// `execution` and renders in that column; any other unrecognised value takes
// the kind's fallback rather than disappearing.
export function columnFor(kind: CardKind, phase?: string | null): string {
  const resolved = phase === "in_progress" ? "execution" : phase;
  const fallback = kind === "task" ? "todo" : UNKNOWN_COLUMN;
  if (resolved && (PHASE_COLUMNS as readonly string[]).includes(resolved)) {
    return resolved;
  }
  return fallback;
}

// isInboxPhase is the one predicate for "this card's drop to Planning is an
// approval". A card with no phase renders in Todo and has never been approved, so
// its drop must run the approval too — the plain phase write is refused by the
// server with `409 invalid_transition "" -> "planning"`. A finished card is not in
// the inbox even with no phase, because approving it would pair a terminal status
// with a planning phase.
export function isInboxPhase(phase?: string | null, status?: string | null): boolean {
  if (phase === "todo") return true;
  return !phase && !isTerminal(status);
}

// isTerminal is the one predicate for "this work is finished". A terminal card
// offers no session control at all.
export function isTerminal(status?: string | null): boolean {
  return status === "completed" || status === "aborted";
}

// operatorFlagged reports a flag the operator set. An agent-set flag, or one
// with no recorded writer, is not the operator's word that the row should run.
export function operatorFlagged(card: Card): boolean {
  const { flag, flag_set_by: setBy } = card as { flag?: boolean; flag_set_by?: string };
  return flag === true && (setBy === "operator" || setBy === "legacy");
}

// wantedRunning is the one answer to "should this row have a session": the
// operator flagged it, whatever the page's `running` says, or the page says so.
// A finished row never should, flagged or not.
export function wantedRunning(card: Card): boolean {
  if (isTerminal((card as { status?: string }).status)) return false;
  return operatorFlagged(card) || (card as { running?: boolean }).running === true;
}

// stopUnfulfilled reports a requested stop the fleet has not carried out: the page
// says `running: false` and a session still runs. A guarded close answers the same
// refusal every time, so the next press on such a card forces it. A starting
// session is left out, as in the menu: there is no session to close yet.
export function stopUnfulfilled(card: Card): boolean {
  const row = card as { session_state?: string; running?: boolean; running_set?: boolean; status?: string };
  return (
    !isTerminal(row.status) &&
    !operatorFlagged(card) &&
    row.running_set === true &&
    row.running !== true &&
    (row.session_state === "live" || row.session_state === "closing")
  );
}

// withDeferMarks sets each card's upcoming and deferred marks from its `defer_at`,
// by the server's own rule (deferVisibility in pkg/board): past or none is
// neither, inside the window is upcoming, beyond it is deferred. The marks a list
// load brought go stale when the date changes or time passes. A completed task or
// goal carries no mark, as in a list load. A card whose marks do not change keeps
// its identity.
export function withDeferMarks(kind: CardKind, cards: Card[], now: Date, upcomingHours: number): Card[] {
  const start = now.getTime();
  const cutoff = start + upcomingHours * 3600 * 1000;
  return cards.map((card) => {
    const row = card as { status?: string; defer_at?: string | null; upcoming?: boolean; deferred?: boolean };
    const finished = row.status === "completed" && kind !== "topic";
    const at = row.defer_at && !finished ? Date.parse(row.defer_at) : Number.NaN;
    const upcoming = at > start && at <= cutoff;
    const deferred = at > start && at > cutoff;
    if (upcoming === Boolean(row.upcoming) && deferred === Boolean(row.deferred)) return card;
    return { ...card, upcoming, deferred };
  });
}

// isParked reports a row on hold or deferred to a later date: both beat the
// flag, so the flag alone does not make the fleet open it.
export function isParked(card: Card): boolean {
  const row = card as { status?: string; upcoming?: boolean; deferred?: boolean };
  return row.status === "hold" || row.upcoming === true || row.deferred === true;
}

// hasPriority reports whether a priority value is set. Zero is vault-api's
// absent sentinel — a row_changed event carries the raw Go int, which is 0 for
// a page with no priority — so 0 and "0" mean no priority and render no chip.
export function hasPriority(priority: unknown): boolean {
  if (priority === null || priority === undefined || priority === "") return false;
  if (typeof priority === "number") return priority !== 0;
  if (typeof priority === "string") {
    const parsed = Number.parseInt(priority, 10);
    if (!Number.isNaN(parsed)) return parsed !== 0;
  }
  return true;
}

// priorityValue normalises the polymorphic priority field. The API emits it as
// a number, a numeric string or a label; the board sorts on a number. Zero is
// absent, so an unprioritised row sorts after every set priority.
export function priorityValue(priority: unknown): number {
  if (typeof priority === "number") return priority === 0 ? 999 : priority;
  if (typeof priority === "string") {
    const parsed = Number.parseInt(priority, 10);
    if (!Number.isNaN(parsed)) return parsed === 0 ? 999 : parsed;
    switch (priority.toLowerCase()) {
      case "high":
      case "highest":
        return 1;
      case "medium":
        return 2;
      case "low":
        return 3;
      default:
        return 999;
    }
  }
  return 999;
}

export type SortKey = "default" | "priority" | "modified";

// localDay is the calendar day on the operator's clock as YYYY-MM-DD. The UTC day
// lags or leads it for some hours around midnight, which would call yesterday
// "today".
function localDay(value: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${value.getFullYear()}-${pad(value.getMonth() + 1)}-${pad(value.getDate())}`;
}

// urgencyTier buckets a task against today, using the same rules the old board
// did: 0 = overdue, 1 = due today, 2 = planned for today or earlier,
// 3 = nothing applicable. It drives the card's border class.
export function urgencyTier(
  card: { due_date?: string; planned_date?: string },
  now: Date,
): number {
  const today = localDay(now);
  const valid = (value?: string) =>
    value && /^\d{4}-\d{2}-\d{2}$/.test(value) ? value : null;
  const due = valid(card.due_date);
  const planned = valid(card.planned_date);
  if (due && due < today) return 0;
  if (due && due === today) return 1;
  if (planned && planned <= today) return 2;
  return 3;
}

// DateChip is one date written on a card. The tone picks its look: `over` and
// `due` are deadlines that need attention now, `plan` is planned for today,
// `planned-before` for an earlier day, and `other` is a date still to come.
export interface DateChip {
  text: string;
  tone: "over" | "due" | "plan" | "planned-before" | "other";
}

const WEEKDAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

// shortDate renders a YYYY-MM-DD date as "Thu 24 Dec", with the year only when
// it is not the current one.
function shortDate(value: string, today: string): string {
  const date = new Date(`${value}T00:00:00Z`);
  const year = value.slice(0, 4) === today.slice(0, 4) ? "" : ` ${value.slice(0, 4)}`;
  return `${WEEKDAYS[date.getUTCDay()]} ${date.getUTCDate()} ${MONTHS[date.getUTCMonth()]}${year}`;
}

// dateChips writes a task's due and planned dates, the due date first. It reads
// the dates by the same rules as urgencyTier, so the chip and the card's edge
// always agree.
export function dateChips(card: { due_date?: string; planned_date?: string }, now: Date): DateChip[] {
  const today = localDay(now);
  const valid = (value?: string) => (value && /^\d{4}-\d{2}-\d{2}$/.test(value) ? value : null);
  const due = valid(card.due_date);
  const planned = valid(card.planned_date);
  const chips: DateChip[] = [];
  if (due && due < today) {
    const days = Math.round((Date.parse(today) - Date.parse(due)) / 86_400_000);
    chips.push({ text: `Overdue ${days} day${days === 1 ? "" : "s"}`, tone: "over" });
  } else if (due) {
    chips.push(due === today ? { text: "Due today", tone: "due" } : { text: `Due ${shortDate(due, today)}`, tone: "other" });
  }
  if (planned) {
    chips.push(
      planned === today
        ? { text: "Planned today", tone: "plan" }
        : {
            text: `Planned ${shortDate(planned, today)}`,
            tone: planned < today ? "planned-before" : "other",
          },
    );
  }
  return chips;
}

// activityDateMs is the epoch of a card's activity_date, or -Infinity so a
// missing date sinks under the descending "modified" order.
function activityDateMs(card: Card): number {
  const value = (card as { activity_date?: string }).activity_date;
  return value ? new Date(value).getTime() : -Infinity;
}

// defaultSortCompare is each view's pre-sort-control ordering, preserved
// verbatim: tasks by urgency then priority; goals and topics by priority then
// id for a stable tiebreak.
function defaultSortCompare(a: Card, b: Card, kind: CardKind): number {
  if (kind === "task") {
    const ta = urgencyTier(a as TaskResponse, new Date());
    const tb = urgencyTier(b as TaskResponse, new Date());
    if (ta !== tb) return ta - tb;
  }
  const pa = priorityValue(a.priority);
  const pb = priorityValue(b.priority);
  if (pa !== pb) return pa - pb;
  if (kind !== "task") {
    return (a.id || "").localeCompare(b.id || "");
  }
  return 0;
}

// sortCards orders a column. Flagged cards come first in every mode — the flag
// is the operator's own "look at this" marker and beats urgency, priority and
// recency.
export function sortCards(cards: Card[], key: SortKey, kind: CardKind): Card[] {
  const sorted = [...cards];
  sorted.sort((a, b) => {
    const flagged = Number(Boolean(b.flag)) - Number(Boolean(a.flag));
    if (flagged !== 0) return flagged;
    if (key === "priority") {
      return priorityValue(a.priority) - priorityValue(b.priority);
    }
    if (key === "modified") {
      const ma = activityDateMs(a);
      const mb = activityDateMs(b);
      if (ma !== mb) return mb - ma;
    }
    return defaultSortCompare(a, b, kind);
  });
  return sorted;
}

// matchesAssignee mirrors the server's `assignee` filter for kinds whose
// endpoint has no such parameter (topics). An empty selection matches
// everything; "" is the control's "unassigned" token.
export function matchesAssignee(assignees: string[], card: Card): boolean {
  if (assignees.length === 0) return true;
  return assignees.includes((card as { assignee?: string }).assignee || "");
}

// matchesStatus is the client-side status filter for the topics endpoint, which
// returns every topic by design.
export function matchesStatus(statuses: string[], card: Card): boolean {
  return statuses.includes((card as { status?: string }).status || "in_progress");
}

// matchesRole filters on the page's own `role:` value. An empty selection
// matches everything. A card declaring no role is excluded while a role is
// selected — the board never guesses an owner the page did not name, and the
// chip says so in its tooltip. This is the one filter that separates the
// operator's own work from the fleet's: `assignee` cannot, because a headless
// worker keeps the operator's name on the task it holds. Only tasks carry a
// `role` on the board (GoalResponse and TopicResponse have no such field, and
// no goal or topic page declares one), so matchesBoardFilters applies this to
// the Tasks view only; elsewhere an active role filter would hide every row.
export function matchesRole(roles: string[], card: Card): boolean {
  if (roles.length === 0) return true;
  return roles.includes((card as { role?: string }).role || "");
}

// BoardFilters is the filter subset a board row must satisfy. BoardState is
// assignable to it; the structural shape keeps this module free of a cycle
// through state.ts.
export interface BoardFilters {
  view: View;
  vaults: string[];
  assignees: string[];
  statuses: string[];
  roles: string[];
  goals: string[];
  liveOnly: boolean;
}

// matchesBoardFilters is the one predicate both paths use: the fetch's rows are
// filtered by it at render, and an event-applied row is gated by it before it
// enters the store. Without the second use an event can insert or keep a row
// the open view would never have fetched.
export function matchesBoardFilters(card: Card, filters: BoardFilters): boolean {
  // The role filter is a Tasks-view filter: goals and topics carry no role on
  // the board, so applying it there would hide every row of that view.
  if (filters.view === "tasks" && !matchesRole(filters.roles, card)) return false;
  if (!matchesAssignee(filters.assignees, card)) return false;
  const row = card as unknown as Record<string, unknown>;
  if (
    filters.statuses.length > 0 &&
    !filters.statuses.includes(String(row.status ?? "in_progress"))
  ) {
    return false;
  }
  if (filters.vaults.length > 0) {
    const vault = String(row.vault ?? "").toLowerCase();
    if (!filters.vaults.some((selected) => selected.toLowerCase() === vault)) {
      return false;
    }
  }
  if (filters.goals.length > 0) {
    const goals = (row.goals as string[] | undefined) ?? [];
    if (!goals.some((goal) => filters.goals.includes(goal))) return false;
  }
  if (filters.liveOnly && row.session_state !== "live") return false;
  return true;
}

// roleLabel is the card badge's text for a page's `role:` value. The field is
// free-form on disk, so the three known values get a friendly label and any
// other value renders verbatim rather than being swallowed.
export function roleLabel(role: string): string {
  if (role === "human") return "human";
  if (role === "agent") return "agent";
  if (role === "manager") return "manager";
  return role;
}

// roleTitle spells the consequence of the value, so the badge is readable
// without knowing the vocabulary.
export function roleTitle(role: string): string {
  if (role === "human") return "The operator works this task";
  if (role === "agent") return "A fleet worker works this task";
  if (role === "manager") return "A manager session owns this task";
  return "Owner role";
}

export interface BucketedCards {
  byColumn: Map<string, Card[]>;
  pinned: Card[];
}

// bucketCards places every card in its column. Order within a column is
// active → upcoming → deferred → recently completed → hold: a parked item sinks
// below everything else. A held or deferred card is never placed in Done at all
// — parked work is not finished work — so a held or deferred card whose phase
// is `done` falls back to Todo.
export function bucketCards(kind: CardKind, cards: Card[], sort: SortKey): BucketedCards {
  const byColumn = new Map<string, Card[]>();
  for (const column of columnsFor(kind)) byColumn.set(column, []);

  const pinned: Card[] = [];
  const active: Card[] = [];
  const upcoming: Card[] = [];
  const deferred: Card[] = [];
  const hold: Card[] = [];

  for (const card of cards) {
    if (Boolean((card as TaskResponse).recently_completed)) {
      pinned.push(card);
      continue;
    }
    const status = (card as { status?: string }).status;
    if (status === "hold") {
      hold.push(card);
    } else if (Boolean((card as { deferred?: boolean }).deferred)) {
      deferred.push(card);
    } else if (Boolean((card as { upcoming?: boolean }).upcoming)) {
      upcoming.push(card);
    } else {
      active.push(card);
    }
  }

  const place = (card: Card, column: string) => {
    const bucket = byColumn.get(column);
    (bucket ?? byColumn.get(UNKNOWN_COLUMN)!).push(card);
  };

  const push = (cards: Card[]) => {
    for (const card of cards) place(card, columnFor(kind, (card as { phase?: string }).phase));
  };

  // Sort each group on its own, then distribute in group order: a column must
  // read active → upcoming, and a per-column re-sort would undo that.
  push([...sortCards(active, sort, kind), ...sortCards(upcoming, sort, kind)]);

  // Recently completed go to Done above anything held: a card that just
  // finished outranks a parked one.
  byColumn.set("done", [...byColumn.get("done")!, ...sortCards(pinned, sort, kind)]);

  // Deferred cards sink below upcoming and above held. A deferred card whose
  // phase is `done` falls back to Todo, the same way a held card does: parked
  // work is not finished work.
  for (const card of sortCards(deferred, sort, kind)) {
    const column = columnFor(kind, (card as { phase?: string }).phase);
    place(card, column === "done" ? "todo" : column);
  }

  // Held cards are the last group in every column, and never land in Done: a
  // held card whose phase is `done` falls back to Todo. Flag-first ordering
  // still applies inside the held group.
  for (const card of sortCards(hold, sort, kind)) {
    const column = columnFor(kind, (card as { phase?: string }).phase);
    place(card, column === "done" ? "todo" : column);
  }
  return { byColumn, pinned };
}

// cardKey is the identity the board uses. Topics key on the vault-qualified
// pair because a topic name is a filename and is not unique across vaults.
export function cardKey(kind: CardKind, card: Card): string {
  if (kind === "topic") {
    return `${(card as TopicResponse).vault}\u0000${(card as TopicResponse).id}`;
  }
  return (card as TaskResponse).id;
}

// itemKey is cardKey for an item named only by kind, vault and id — the shape a
// write_failed event carries — so it addresses the same pending entry.
export function itemKey(kind: CardKind, vault: string, id: string): string {
  return cardKey(kind, { id, vault } as unknown as Card);
}

// writeID is the id a mutation route should carry: the vault file's own name,
// which vault-cli resolves with one stat. A fetched card's `id` is already that
// name (`pkg/board/tasks.go` sets `ID: item.Name`), but a `row_changed` patch
// overwrites it with vault-api's own id — the page's `task_identifier` UUID —
// so from the first echo onwards every write misses the stat and falls back to
// reading every file in the folder (1.3s over a 15k-file tasks dir, measured
// 2026-12-09). Deriving the name from the card's own `obsidian_url`
// ("<folder>/<name>.md") makes the write independent of whichever id space the
// row happens to be carrying, and costs no read of its own.
//
// A card with no parseable obsidian_url keeps its id: a slow write beats a
// write against the wrong page.
export function writeID(card: Card): string {
  const id = (card as { id: string }).id;
  const url = (card as { obsidian_url?: string }).obsidian_url;
  if (!url) return id;
  let file = "";
  try {
    file = new URL(url).searchParams.get("file") ?? "";
  } catch {
    return id;
  }
  const name = file.split("/").pop() ?? "";
  const stem = name.endsWith(".md") ? name.slice(0, -".md".length) : name;
  return stem === "" ? id : stem;
}

export function cardTitle(card: Card): string {
  return (card as TaskResponse).title;
}

// extractJira strips a Jira issue key out of a heading and resolves the key's
// project to its Atlassian domain. The key is also returned so a card can badge
// it; an unknown project keeps the key but yields no URL.
export interface JiraRef {
  title: string;
  issueKey: string;
  issueUrl: string;
}

const JIRA_KEY = /\b([A-Z]+)-(\d+)\b/;
const JIRA_DOMAINS: Record<string, string> = {
  BRO: "seibertgroup.atlassian.net",
  TRADE: "borbe.atlassian.net",
};

export function extractJira(text: string): JiraRef {
  const match = text.match(JIRA_KEY);
  if (!match) return { title: text, issueKey: "", issueUrl: "" };
  const issueKey = match[0];
  const domain = JIRA_DOMAINS[match[1]];
  return {
    title: text.replace(JIRA_KEY, "").trim(),
    issueKey,
    issueUrl: domain ? `https://${domain}/browse/${issueKey}` : "",
  };
}

// jiraBadge resolves a card's Jira badge from the page's own `jira:` value,
// falling back to the key in the title. The heading always comes from the
// title, because extractJira strips the key out of the text it returns.
export function jiraBadge(
  title: string,
  jira?: string | null,
): { title: string; issueKey: string; issueUrl: string } {
  const heading = extractJira(title).title;
  const source = typeof jira === "string" && jira.trim() !== "" ? jira : title;
  const ref = extractJira(source);
  return { title: heading, issueKey: ref.issueKey, issueUrl: ref.issueUrl };
}

// pageUrlFromObsidianUrl turns the board's obsidian:// deep link into the
// in-app page route, so a card opens the page inside vault-ui instead of
// handing it to Obsidian. "" when the link carries no vault or file.
export function pageUrlFromObsidianUrl(obsidianUrl?: string | null): string {
  if (!obsidianUrl) return "";
  try {
    const parsed = new URL(obsidianUrl);
    const vault = parsed.searchParams.get("vault") || "";
    const file = parsed.searchParams.get("file") || "";
    if (!vault || !file) return "";
    const encodedPath = file.split("/").map(encodeURIComponent).join("/");
    return `/v/${encodeURIComponent(vault)}/page/${encodedPath}`;
  } catch {
    return "";
  }
}

// formatActivityAge renders the age of a card's last activity as one largest
// unit — glanceable staleness, not precision.
export function formatActivityAge(iso: string | null | undefined, now: Date): string {
  if (!iso) return "";
  const then = new Date(iso);
  if (Number.isNaN(then.getTime())) return "";
  const seconds = Math.floor((now.getTime() - then.getTime()) / 1000);
  if (seconds < 60) return "<1m";
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h`;
  const days = Math.floor(hours / 24);
  if (days < 7) return `${days}d`;
  return `${Math.floor(days / 7)}w`;
}

// formatDeferBadge is the defer-date badge's text. A defer landing today reads
// `Until HH:MM` (the time is the useful part); any other day reads
// `Until Thu 24 Dec`. The caller renders it only while the defer is in the future —
// the server owns that flag (`upcoming`/`deferred`), so this function never
// decides "past".
export function formatDeferBadge(deferDate: string | null | undefined, now: Date): string {
  if (!deferDate) return "";
  const d = new Date(deferDate);
  if (Number.isNaN(d.getTime())) return deferDate.slice(0, 10);
  const pad = (n: number) => String(n).padStart(2, "0");
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  if (sameDay) return `Until ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return `Until ${shortDate(localDay(d), localDay(now))}`;
}

// startingElapsed is the "Starting…" badge's elapsed clock, from the durable
// launch marker. A legacy marker is the literal "true" and carries no age.
export function startingElapsed(marker: string | null | undefined, now: Date): string {
  if (!marker || marker === "true") return "";
  const started = Date.parse(marker);
  if (Number.isNaN(started)) return "";
  const secs = Math.max(0, Math.floor((now.getTime() - started) / 1000));
  const mins = Math.floor(secs / 60);
  return ` ${mins}:${String(secs % 60).padStart(2, "0")}`;
}

// modeLabel is the execution-mode pill's text. The field is free-form on disk,
// so the two known modes get a friendly label and any other value renders
// verbatim.
export function modeLabel(mode: string): string {
  if (mode === "headless") return "headless";
  if (mode === "interactive") return "interactive";
  return mode;
}

export function modeTitle(mode: string): string {
  if (mode === "headless") return "Starts a headless worker (no UI)";
  if (mode === "interactive") return "Opens an interactive session";
  return "Execution mode";
}

// SwitchMode is one of the two modes the fleet can run a session in.
export type SwitchMode = "headless" | "interactive";

// sessionTypeOf is what a live or closing session really is, or "" without one.
// A pane without a reported type means a terminal session.
export function sessionTypeOf(card: Card): string {
  const row = card as { session_state?: string; session_type?: string | null; jump_pane?: string | null };
  if (row.session_state !== "live" && row.session_state !== "closing") return "";
  return row.session_type || (row.jump_pane ? "interactive" : "");
}

// shownMode is the mode pill's value: the running session's real type, else the
// page's mode, which only says how the next Start opens the row.
export function shownMode(card: Card): string {
  return sessionTypeOf(card) || (card as { mode?: string }).mode || "";
}

// switchTarget is the mode a click on the pill or the menu entry asks for, or
// null on a card that shows no mode.
export function switchTarget(card: Card): SwitchMode | null {
  const shown = shownMode(card);
  if (shown === "") return null;
  return shown === "headless" ? "interactive" : "headless";
}

// pendingSwitch is the mode a live session still has to move to, or null. It
// follows the fleet's own rule: a session it should keep running, whose reported
// type differs from the page's mode. The fleet retries the switch every tick, so
// the two stay apart while the session is mid-turn.
export function pendingSwitch(card: Card): SwitchMode | null {
  const row = card as { session_state?: string; session_type?: string | null; mode?: string };
  if (row.session_state !== "live" || !row.session_type || !wantedRunning(card)) return null;
  if (row.mode !== "headless" && row.mode !== "interactive") return null;
  return row.mode === row.session_type ? null : row.mode;
}

// switchNeedsRunning reports a live session on an open page that has no `running`
// key. The fleet switches and retries only rows that should run, so the mode
// click has to say so on the page. A row on hold is left out: the fleet closes it.
export function switchNeedsRunning(card: Card): boolean {
  const row = card as { session_state?: string; running_set?: boolean; status?: string };
  return (
    row.session_state === "live" &&
    row.running_set !== true &&
    row.status !== "hold" &&
    !isTerminal(row.status)
  );
}

// titleParts splits a heading so the Obsidian arrow can be glued to its last
// word: a title that filled its last line used to push a lone "↗" onto a line
// of its own.
export function titleParts(title: string): { head: string; tail: string } {
  const cut = title.lastIndexOf(" ");
  if (cut === -1) return { head: "", tail: title };
  return { head: title.slice(0, cut + 1), tail: title.slice(cut + 1) };
}

export function kindLabel(kind: CardKind): string {
  return kind === "goal" ? "Goal" : kind === "topic" ? "Topic" : "Task";
}

export function routeFor(kind: CardKind): "tasks" | "goals" | "topics" {
  return kind === "goal" ? "goals" : kind === "topic" ? "topics" : "tasks";
}

// CardConfig describes which affordances a card kind carries. The card
// template branches on these fields, never on the kind name.
export interface CardConfig {
  draggable: boolean;
  menu: boolean;
  detail: boolean;
  assigneeClickable: boolean;
  greyWhenTerminal: boolean;
  idDataset: "taskId" | "goalId" | "topicId";
  kindDataset: string | null;
  vaultDataset: boolean;
  extraClass: string;
  titleLinkExtraClass: string;
  holdTitle: string;
}

export const CARD_CONFIG: Record<CardKind, CardConfig> = {
  task: {
    draggable: true,
    menu: true,
    detail: false,
    assigneeClickable: true,
    greyWhenTerminal: false,
    idDataset: "taskId",
    kindDataset: null,
    vaultDataset: false,
    extraClass: "",
    titleLinkExtraClass: "",
    holdTitle: "On hold — blocked, not actively worked",
  },
  goal: {
    draggable: true,
    menu: true,
    detail: false,
    assigneeClickable: true,
    greyWhenTerminal: true,
    idDataset: "goalId",
    kindDataset: "goal",
    vaultDataset: false,
    extraClass: "goal-card",
    titleLinkExtraClass: "",
    holdTitle: "On hold — paused, not actively worked",
  },
  topic: {
    draggable: true,
    menu: true,
    detail: true,
    assigneeClickable: true,
    greyWhenTerminal: true,
    idDataset: "topicId",
    kindDataset: null,
    vaultDataset: true,
    extraClass: "topic-card",
    titleLinkExtraClass: "topic-title-link",
    holdTitle: "On hold — paused, not actively worked",
  },
};

// OperationalStatus is the ONE derived, human-readable status a card renders in
// place of the raw session badge cluster (wanted state + session state +
// pending marker + live/starting badge + activity age). Precedence: Starting
// (launch in flight) › Live › Broken › Needs input › Blocked › mismatch ›
// Waiting › Idle › Ready. Live comes early because its status is the session's
// live indicator; the blocker line and the flagged marker still say why the
// row waits. The status never decides which controls a card has.
export type OperationalTone = "live" | "wait" | "needs" | "bad" | "idle" | "done";

export interface OperationalStatus {
  key: string;
  label: string;
  tone: OperationalTone;
  /** Mismatch line rendered above the status row. */
  exception?: string;
  mismatch: boolean;
}

// operationalStatus derives the one status a card shows. A starting state comes
// only from claude-wrapper's per-row `starting` answer, never from a
// click-pending flag of the board's own or the page's claude_session_started
// marker, which only supplies the elapsed clock.
export function operationalStatus(card: Card, now: Date): OperationalStatus {
  const status = (card as { status?: string }).status;
  if (isTerminal(status)) {
    return { key: "done", label: "✓ Done", tone: "done", mismatch: false };
  }
  // Hold and a future defer date beat the operator's flag, and vault-api writes
  // `running: true` with every such flag, so on a parked row neither says that
  // a missing session is a mismatch.
  const flagParked = isParked(card) && operatorFlagged(card);
  const running = isParked(card) ? (card as { running?: boolean }).running === true : wantedRunning(card);
  const runningSet = (card as { running_set?: boolean }).running_set === true;
  const raw = (card as { session_state?: string }).session_state || "no session";
  const wrapperState =
    raw === "no session" || raw === "live" || raw === "closing" || raw === "unknown";
  const stale =
    wrapperState && (card as { session_state_stale?: boolean }).session_state_stale === true;
  const activityDate = (card as { activity_date?: string }).activity_date;
  const age = formatActivityAge(activityDate, now);
  const startedMarker = (card as { claude_session_started?: string }).claude_session_started;
  const flag = (card as { flag?: boolean }).flag === true;
  // A hold reason only renders on a flagged card (the same gating the hold
  // summary row applies), so an unflagged row's stale hold never turns the
  // derived status into Waiting.
  const hold = flag ? (card as { hold_reason?: { reason?: string } }).hold_reason : undefined;
  const flagged = (card as { flagged_state?: { state?: string; known?: boolean } }).flagged_state;
  const blockers = ((card as { blockers?: string[] }).blockers ?? []) as string[];

  const live = raw === "live";
  const closing = raw === "closing";
  if (raw === "starting") {
    const elapsed = startingElapsed(startedMarker, now);
    return { key: "starting", label: `◌ Starting…${elapsed}`, tone: "idle", mismatch: false };
  }
  if (live || closing) {
    const base = closing
      ? { key: "closing", label: `● Closing…${age ? ` · ${age}` : ""}`, tone: "live" as const }
      : { key: "live", label: `● Live${age ? ` · ${age}` : ""}`, tone: "live" as const };
    // Mismatch: the page requests a stop, but a session is still live.
    if (runningSet && !running) {
      return { ...base, exception: "Stop requested · session still live", mismatch: true };
    }
    return { ...base, exception: stale ? "Session state stale" : undefined, mismatch: false };
  }
  if (flagged && flagged.known !== false && flagged.state === "broken") {
    return { key: "broken", label: "Broken · session failed", tone: "bad", mismatch: false };
  }
  if (flagged && flagged.known !== false && flagged.state === "waiting-on-operator") {
    return { key: "needs-input", label: "◆ Needs your input", tone: "needs", mismatch: false };
  }
  if (blockers.length > 0) {
    return { key: "blocked", label: "Blocked", tone: "idle", mismatch: false };
  }

  const waiting = Boolean(hold) || (flagged && flagged.known !== false && flagged.state === "waiting");
  const unknownState = raw === "unknown";
  const idleLabel = `◐ Inactive${age ? ` · last active ${age} ago` : ""}`;
  const waitingLabel = `◷ Waiting for event${age ? ` · ${age}` : ""}`;
  const withStale = (s: OperationalStatus): OperationalStatus =>
    stale ? { ...s, exception: "Session state stale" } : s;

  // Mismatch: the page requests a run, but no session is live.
  if (running && !flagParked) {
    let base: OperationalStatus;
    if (waiting) {
      base = { key: "waiting", label: waitingLabel, tone: "wait", mismatch: true };
    } else if (unknownState) {
      base = { key: "unknown", label: "Session unknown", tone: "idle", mismatch: true };
    } else {
      base = { key: "idle", label: idleLabel, tone: "idle", mismatch: true };
    }
    return {
      ...base,
      exception: unknownState ? "Should be running · state unknown" : "Should be running · not live",
    };
  }
  if (waiting) {
    return withStale({ key: "waiting", label: waitingLabel, tone: "wait", mismatch: false });
  }
  if (unknownState) {
    return withStale({ key: "unknown", label: "Session unknown", tone: "idle", mismatch: false });
  }
  return withStale({ key: "ready", label: "Ready", tone: "idle", mismatch: false });
}
