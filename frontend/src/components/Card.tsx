import type { ReactNode } from "react";
import type { StopResponse } from "../api";
import type { FlaggedStateResponse, HoldResponse } from "../types";
import StopControl from "./StopControl";
import type { Card as CardModel, CardKind } from "../model";
import {
  CARD_CONFIG,
  formatActivityAge,
  formatDeferBadge,
  hasPriority,
  isTerminal,
  jiraBadge,
  modeLabel,
  modeTitle,
  pageUrlFromObsidianUrl,
  roleLabel,
  roleTitle,
  startingElapsed,
  titleParts,
  urgencyTier,
} from "../model";

export interface CardActions {
  onRun: (kind: CardKind, card: CardModel) => void;
  onJump: (kind: CardKind, card: CardModel) => void;
  onFlag: (kind: CardKind, card: CardModel) => void;
  onMenu: (kind: CardKind, card: CardModel, anchor: HTMLElement) => void;
  onAssign: (kind: CardKind, card: CardModel) => void;
  onAssigneeFilter: (assignee: string) => void;
  onDetail: (kind: CardKind, card: CardModel) => void;
  onBlocker: (kind: CardKind, name: string) => void;
  onTakeOver: (kind: CardKind, card: CardModel) => void;
  onStop: (kind: CardKind, card: CardModel) => Promise<StopResponse>;
  onForceStop: (kind: CardKind, card: CardModel) => Promise<StopResponse>;
}

// Card renders one board card. The class names are the e2e suite's contract —
// `.task-card`, `.goal-card`, `.topic-card`, `.task-title-link`, `.menu-btn`,
// `.start-btn`, `.jump-btn`, `.live-badge` — so they are not styling choices
// and must not be renamed without re-targeting the Go specs.
export default function Card({
  kind,
  card,
  actions,
  now,
  starting,
  activeAssignees,
  onDragStart,
  onDragEnd,
}: {
  kind: CardKind;
  card: CardModel;
  actions: CardActions;
  now: Date;
  starting: Set<string>;
  activeAssignees: string[];
  onDragStart?: (id: string) => void;
  onDragEnd?: () => void;
}) {
  const config = CARD_CONFIG[kind];
  const status = (card as { status?: string }).status;
  const flag = Boolean((card as { flag?: boolean }).flag);
  const assignee = (card as { assignee?: string }).assignee || "";
  const priority = (card as { priority?: unknown }).priority;
  const mode = (card as { mode?: string }).mode || "";
  const role = (card as { role?: string }).role || "";
  const activityDate = (card as { activity_date?: string }).activity_date;
  const blockers = ((card as { blockers?: string[] }).blockers ?? []) as string[];
  const upcoming = Boolean((card as { upcoming?: boolean }).upcoming);
  const deferred = Boolean((card as { deferred?: boolean }).deferred);
  const deferDate = (card as { defer_date?: string }).defer_date || "";
  const recentlyCompleted = Boolean((card as { recently_completed?: boolean }).recently_completed);
  const onHold = status === "hold";
  const obsidianUrl = (card as { obsidian_url?: string }).obsidian_url || "";
  // The marker is a pure function of the wrapper's own verdict: `known` is
  // passed through from the payload, never re-derived from the card.
  const flaggedState = (card as { flagged_state?: FlaggedStateResponse }).flagged_state;
  const hold = visibleHold(card, flag, status);
  const markerInfo = flaggedStateMarker(flag, status, flaggedState);
  const marker = markerInfo ? <FlaggedStateMarker marker={markerInfo} /> : null;

  const jira = jiraBadge(
    (card as { title: string }).title,
    (card as { jira?: string }).jira,
  );
  const pageUrl = pageUrlFromObsidianUrl(obsidianUrl);
  const { head, tail } = titleParts(jira.title);

  const tier = kind === "task" ? urgencyTier(card as { due_date?: string; planned_date?: string }, now) : null;
  const classes = [
    "task-card",
    config.extraClass,
    tier === 0 ? "urgency-overdue" : tier === 1 ? "urgency-today" : tier === 2 ? "urgency-scheduled" : "",
    upcoming ? "upcoming" : "",
    deferred ? "deferred" : "",
    recentlyCompleted || (config.greyWhenTerminal && isTerminal(status)) ? "recently-completed" : "",
    onHold ? "on-hold" : "",
    flag ? "flagged" : "",
  ]
    .filter(Boolean)
    .join(" ");

  // The data attribute carries the item's own id, not the vault-qualified
  // board key: the blocker resolver compares it against a page name, and the
  // old page set the same plain value.
  const dataAttrs: Record<string, string> = {
    [`data-${config.idDataset.replace(/[A-Z]/g, (m) => `-${m.toLowerCase()}`)}`]: (card as { id: string }).id,
  };
  if (config.kindDataset !== null) dataAttrs["data-kind"] = config.kindDataset;
  if (config.vaultDataset) dataAttrs["data-vault"] = (card as { vault: string }).vault;

  const activityAge = formatActivityAge(activityDate, now);

  return (
    <div
      className={classes}
      {...dataAttrs}
      draggable={config.draggable}
      onDragStart={
        config.draggable
          ? (event) => {
              event.dataTransfer.effectAllowed = "move";
              event.dataTransfer.setData("text/plain", (card as { id: string }).id);
              // The vault rides along on a second entry because a topic's id is
              // its filename and is not unique across vaults: the drop has to
              // resolve the card the operator actually grabbed, not the first
              // one carrying the same id.
              event.dataTransfer.setData("text/vault", (card as { vault?: string }).vault ?? "");
              event.currentTarget.classList.add("dragging");
              onDragStart?.((card as { id: string }).id);
            }
          : undefined
      }
      onDragEnd={
        config.draggable
          ? () => {
              document.querySelectorAll(".task-card.dragging").forEach((el) => el.classList.remove("dragging"));
              onDragEnd?.();
            }
          : undefined
      }
    >
      {config.menu && (
        <button
          type="button"
          className="menu-btn"
          aria-label="Card menu"
          onClick={(event) => actions.onMenu(kind, card, event.currentTarget)}
        >
          ⋮
        </button>
      )}

      <div className="card-content">
        <h3 className="task-title">
          <a
            href={pageUrl || obsidianUrl}
            className={`task-title-link${config.titleLinkExtraClass ? ` ${config.titleLinkExtraClass}` : ""}`}
            title={pageUrl ? "Open page" : "Open in Obsidian"}
          >
            {head}
            <span className="title-tail">
              {tail}
              {!pageUrl && <span className="obsidian-icon">↗</span>}
            </span>
          </a>
          {pageUrl && (
            <a
              href={obsidianUrl}
              className="obsidian-icon obsidian-handoff"
              title="Open in Obsidian"
              aria-label="Open in Obsidian"
            >
              ↗
            </a>
          )}
        </h3>
      </div>

      {blockers.length > 0 && (
        <div className="card-blocked">
          <span
            className="blocked-badge clickable"
            title={`blocked by ${blockers.join(", ")}`}
            onClick={() => actions.onBlocker(kind, blockers[0])}
          >
            {`blocked by ${blockers.join(", ")}`}
          </span>
        </div>
      )}

      {hold ? (
        <HoldReasonRow hold={hold} marker={marker} />
      ) : marker ? (
        <div className="card-flagged-state">{marker}</div>
      ) : null}

      {/* The server owns the "future" flag: `upcoming` (a defer inside the
          Upcoming window) and `deferred` (beyond it) both mean defer_date > now,
          so the badge shows its date in either state; neither flag means the
          defer is past or absent. */}
      {(upcoming || deferred) && deferDate && (
        <div className="card-deferred">
          <span className="deferred-badge" title={`Deferred until ${deferDate}`}>
            ⏰ {formatDeferBadge(deferDate, now)}
          </span>
        </div>
      )}

      {jira.issueKey && jira.issueUrl && (
        <div className="card-jira">
          <a href={jira.issueUrl} className="jira-badge" target="_blank" rel="noreferrer" title="Open in Jira">
            <span className="jira-icon">🔖</span>
            <span>{jira.issueKey}</span>
          </a>
        </div>
      )}

      <div className="card-footer">
        <div className="card-footer-left">
          <button
            type="button"
            className={`flag-btn${flag ? " flagged" : ""}`}
            onClick={() => actions.onFlag(kind, card)}
            title={flag ? "Unflag — not picked for today" : "Flag — picked for today"}
          >
            {flag ? "🚩" : "⚑"}
          </button>
          {onHold && (
            <span className="hold-badge" title={config.holdTitle}>
              ⏸ HOLD
            </span>
          )}
          {assignee ? (
            config.assigneeClickable ? (
              <span
                className={`assignee-badge clickable${activeAssignees.includes(assignee) ? " active" : ""}`}
                onClick={() => actions.onAssigneeFilter(assignee)}
                title={activeAssignees.includes(assignee) ? "Clear filter" : `Filter by ${assignee}`}
              >
                <span className="assignee-icon">👤</span>
                <span>{assignee}</span>
              </span>
            ) : (
              <span className="assignee-badge">
                <span className="assignee-icon">👤</span>
                <span>{assignee}</span>
              </span>
            )
          ) : (
            <a
              className="assign-to-me-link"
              onClick={() => actions.onAssign(kind, card)}
              title={`Assign this ${kind} to me`}
            >
              + Assign to me
            </a>
          )}
          {role && (
            <span className={`role-badge role-${role}`} title={roleTitle(role)}>
              {roleLabel(role)}
            </span>
          )}
          {hasPriority(priority) && (
            <span className="priority-chip" title={`Priority ${String(priority)}`}>
              P{String(priority)}
            </span>
          )}
          {mode && (
            <span className="mode-badge" title={modeTitle(mode)}>
              {modeLabel(mode)}
            </span>
          )}
          {config.detail && (
            <button
              type="button"
              className="topic-detail-btn"
              title="Show tracked work"
              aria-label="Show tracked work"
              onClick={() => actions.onDetail(kind, card)}
            >
              📋
            </button>
          )}
        </div>
        <div className="card-actions">
          {activityAge && (
            <span className="activity-age" title={`Last activity: ${activityDate}`}>
              {activityAge}
            </span>
          )}
          <SessionControl kind={kind} card={card} now={now} starting={starting} actions={actions} />
        </div>
      </div>
    </div>
  );
}

// SessionControl is the one Start / Resume / Starting / Live control shared by
// all three card kinds. A terminal card renders no control at all.
function SessionControl({
  kind,
  card,
  now,
  starting,
  actions,
}: {
  kind: CardKind;
  card: CardModel;
  now: Date;
  starting: Set<string>;
  actions: CardActions;
}) {
  const status = (card as { status?: string }).status;
  const id = (card as { id: string }).id;
  const sessionID = (card as { claude_session_id?: string }).claude_session_id;
  const startedMarker = (card as { claude_session_started?: string }).claude_session_started;
  const sessionState = (card as { session_state?: string }).session_state;
  const sessionReason = (card as { session_reason?: string }).session_reason;
  const location = (card as { location?: string }).location;
  const jumpPane = (card as { jump_pane?: string }).jump_pane;
  const flag = Boolean((card as { flag?: boolean }).flag);

  if (isTerminal(status)) {
    return (
      <span className="done-chip" title="Finished — no session control on a closed card">
        ✓ Done
      </span>
    );
  }

  // Display-only summary of what the page wants (`running`) and what the
  // session is actually doing (`session_state`), plus a pending marker when
  // the two disagree. Rendered before the existing control on every
  // non-terminal branch.
  const running = (card as { running?: boolean }).running === true;
  const runningSet = (card as { running_set?: boolean }).running_set === true;
  const wantedState = !runningSet
    ? { key: "unset", label: "not set", title: "The page carries no running key" }
    : running
      ? { key: "running", label: "running", title: "The page says this row should run" }
      : { key: "stopped", label: "stopped", title: "The page says this row should stop" };
  const rawSessionState = (card as { session_state?: string }).session_state;
  const sessionStateKey =
    rawSessionState === undefined || rawSessionState === null || rawSessionState === ""
      ? "none"
      : rawSessionState;
  const sessionStateLabel =
    sessionStateKey === "transcript_missing" ? "transcript missing" : sessionStateKey;
  const pendingTitle =
    runningSet && running && rawSessionState !== "live"
      ? "The page says this row should run, but no session is live"
      : runningSet && !running && rawSessionState === "live"
        ? "The page says this row should stop, but a session is live"
        : null;
  const stateSummary = (
    <>
      <span className="wanted-state" data-wanted={wantedState.key} title={wantedState.title}>
        {wantedState.label}
      </span>
      <span className="session-state" data-session-state={sessionStateKey}>
        {sessionStateLabel}
      </span>
      {pendingTitle && (
        <span className="pending-marker" title={pendingTitle}>
          ⏳ pending
        </span>
      )}
    </>
  );

  // Marker means "launch turn in flight": Starting wins even once the id lands,
  // so a reload mid-launch stays "Starting…" instead of offering a take-over on
  // a booting session.
  if (startedMarker || starting.has(id)) {
    const elapsed = startingElapsed(startedMarker, now);
    return (
      <>
        {stateSummary}
        <span
          className="starting-badge"
          role="button"
          tabIndex={0}
          title={`Launch turn in flight${elapsed ? ` (${elapsed.trim()})` : ""} — click to take over and resume (ends the running launch turn; in-flight work is lost).`}
          onClick={() => actions.onTakeOver(kind, card)}
        >
          ⏳ Starting...{elapsed}
        </span>
      </>
    );
  }

  if (sessionState === "live") {
    return (
      <>
        {stateSummary}
        <span
          className="live-badge"
          role="button"
          tabIndex={0}
          title="Session is live — click to take over and resume (ends the running turn; in-flight work is lost)"
          onClick={() => actions.onTakeOver(kind, card)}
        >
          {location ? `● Live·${location}` : "● Live"}
        </span>
        {jumpPane && (
          <span
            className="jump-btn"
            role="button"
            tabIndex={0}
            title="Jump to this session's terminal pane"
            onClick={() => actions.onJump(kind, card)}
          >
            ↗
          </span>
        )}
        <StopControl
          stopKey={`${card.vault}|${kind}|${card.title}`}
          stopped={(card as { stopped?: boolean }).stopped === true}
          flagged={flag}
          onStop={() => actions.onStop(kind, card)}
          onForceStop={() => actions.onForceStop(kind, card)}
        />
      </>
    );
  }

  if (sessionID && sessionState === "transcript_missing") {
    // The wrapper proved the recorded session local and stopped with no
    // transcript: a resume cannot succeed, so the card states that instead of
    // rendering a disabled Resume.
    return (
      <>
        {stateSummary}
        <span
          className="transcript-missing"
          title="No transcript exists for the recorded session — a resume cannot succeed"
        >
          transcript missing
        </span>
      </>
    );
  }

  if (sessionID) {
    // Resume is offered only on an explicit `quiet` classification. A missing,
    // unrecognised or `indeterminate` state cannot prove the session dead, so
    // the control fails closed rather than enabling a second resume.
    const resumable = sessionState === "quiet";
    const disabledTitle = sessionReason
      ? `Not resumable: ${sessionReason} — resume disabled`
      : "Session state unknown — may be open elsewhere; resume disabled";
    return (
      <>
        {stateSummary}
        <button
          type="button"
          className={`resume-btn${resumable ? "" : " indeterminate"}`}
          disabled={!resumable}
          title={resumable ? undefined : disabledTitle}
          onClick={() => actions.onRun(kind, card)}
        >
          ▶ Resume
        </button>
      </>
    );
  }

  return (
    <>
      {stateSummary}
      <button type="button" className="start-btn" onClick={() => actions.onRun(kind, card)}>
        ▶ Start
      </button>
    </>
  );
}

// visibleHold resolves the wrapper hold reason that actually renders. The
// suppression rules are unchanged: a non-flagged or terminal card has no hold,
// a `not-absent` hold is redundant while the session is live, and a `blocked`
// hold is suppressed when the card's own `.card-blocked` row already names the
// blockers.
function visibleHold(card: CardModel, flag: boolean, status?: string): HoldResponse | null {
  const hold = (card as { hold_reason?: HoldResponse }).hold_reason;
  if (!hold || !flag || isTerminal(status)) return null;
  if (hold.reason === "not-absent" && (card as { session_state?: string }).session_state === "live") {
    return null;
  }
  // Suppression reads the card's own blockers, not the wrapper's: the card
  // already renders a `.card-blocked` row naming them, so repeating them here
  // would say it twice. The legacy page suppressed off `item.blockers` too.
  const cardBlockers = (card as { blockers?: string[] }).blockers ?? [];
  if (hold.reason === "blocked" && cardBlockers.length > 0) return null;
  return hold;
}

// FLAGGED_STATE_MARKERS maps the wrapper's verdict to the marker's glyph and
// label. The key is the class suffix; "unknown" is both the `known:false`
// fallback and the defensive bucket for a state the store never emits.
const FLAGGED_STATE_MARKERS: Record<string, { glyph: string; label: string }> = {
  broken: { glyph: "✖", label: "broken" },
  waiting: { glyph: "◷", label: "waiting" },
  "waiting-on-operator": { glyph: "✋", label: "waiting on you" },
  unknown: { glyph: "?", label: "state unknown" },
};

interface FlaggedMarker {
  key: string;
  glyph: string;
  label: string;
}

// flaggedStateMarker picks the marker from the wrapper's payload alone. The
// first matching no-marker case wins, then `known:false` reads as unknown, then
// the classified states. No card field (status, session_state, defer_date,
// blockers, hold reason) can change the answer.
function flaggedStateMarker(
  flag: boolean,
  status: string | undefined,
  flaggedState?: FlaggedStateResponse,
): FlaggedMarker | null {
  if (!flag || isTerminal(status) || !flaggedState) return null;
  if (flaggedState.state === "excluded") return null;
  if (flaggedState.state === "running") return null;

  let key: string;
  if (flaggedState.known === false) {
    key = "unknown";
  } else if (flaggedState.state === "broken") {
    key = "broken";
  } else if (flaggedState.state === "waiting") {
    key = "waiting";
  } else if (flaggedState.state === "waiting-on-operator") {
    key = "waiting-on-operator";
  } else {
    key = "unknown";
  }
  return { key, ...FLAGGED_STATE_MARKERS[key] };
}

function FlaggedStateMarker({ marker }: { marker: FlaggedMarker }) {
  return (
    <span
      className={`flagged-state flagged-state-${marker.key}`}
      title={`claude-wrapper state: ${marker.label}`}
    >
      <span className="flagged-state-glyph">{marker.glyph}</span>
      <span className="flagged-state-label">{marker.label}</span>
    </span>
  );
}

// HoldReasonRow renders why claude-wrapper's flagged tick holds a card rather
// than opening it. The marker, when present, sits inside the same chip so the
// card keeps one row.
function HoldReasonRow({ hold, marker }: { hold: HoldResponse; marker: ReactNode }) {
  const blockers = hold.blockers ?? [];
  const code = String(hold.reason || "").replace(/[^a-z0-9-]/g, "");
  const lines: string[] = [];
  if (hold.summary) lines.push(hold.summary);
  if (hold.until) lines.push(`until ${hold.until}`);
  if (hold.since) lines.push(`since ${hold.since}`);
  if (hold.card_id) lines.push(`card ${hold.card_id}`);
  if (hold.pr_url) lines.push(hold.pr_url);
  if (blockers.length) lines.push(`blocked by ${blockers.join(", ")}`);
  lines.push(`held by claude-wrapper: ${hold.reason || "unknown"}`);

  return (
    <div className="card-hold-reason">
      <span className={`hold-reason hold-reason-${code}`} title={lines.join("\n")}>
        <span className="hold-reason-label">{hold.label || "held"}</span>
        {hold.summary && <span className="hold-reason-summary"> {hold.summary}</span>}
        {safeHttpUrl(hold.pr_url) && (
          <a
            className="hold-reason-pr"
            href={safeHttpUrl(hold.pr_url)}
            target="_blank"
            rel="noreferrer"
            onClick={(event) => event.stopPropagation()}
          >
            {" "}PR
          </a>
        )}
        {marker}
      </span>
    </div>
  );
}

function safeHttpUrl(value?: string): string {
  if (!value) return "";
  try {
    const parsed = new URL(value);
    if (parsed.protocol === "https:" || parsed.protocol === "http:") return parsed.href;
  } catch {
    return "";
  }
  return "";
}
