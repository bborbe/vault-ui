import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import type { FlaggedStateResponse, HoldResponse } from "../types";
import type { Card as CardModel, CardKind } from "../model";
import {
  CARD_CONFIG,
  formatDeferBadge,
  hasPriority,
  isTerminal,
  jiraBadge,
  modeLabel,
  modeTitle,
  operationalStatus,
  pageUrlFromObsidianUrl,
  roleLabel,
  roleTitle,
  urgencyTier,
} from "../model";

export interface CardActions {
  onToggleSession: (kind: CardKind, card: CardModel) => void;
  onStartSession: (kind: CardKind, card: CardModel) => void;
  onStopSession: (kind: CardKind, card: CardModel) => void;
  onJump: (kind: CardKind, card: CardModel) => void;
  onFlag: (kind: CardKind, card: CardModel) => void;
  onMenu: (kind: CardKind, card: CardModel, anchor: HTMLElement) => void;
  onAssign: (kind: CardKind, card: CardModel) => void;
  onAssigneeFilter: (assignee: string) => void;
  onDetail: (kind: CardKind, card: CardModel) => void;
  onBlocker: (kind: CardKind, name: string) => void;
  onTakeOver: (kind: CardKind, card: CardModel) => void;
}

// IconName names one glyph of the card's single icon family.
type IconName =
  | "play"
  | "stop"
  | "pause"
  | "flag"
  | "user"
  | "clock"
  | "tag"
  | "clipboard"
  | "arrow-up-right";

// ICON_PATHS are the Lucide-style 24x24 outlines the Icon component draws.
const ICON_PATHS: Record<IconName, ReactNode> = {
  play: <polygon points="6 3 20 12 6 21 6 3" />,
  stop: <rect x="6" y="6" width="12" height="12" rx="1" />,
  pause: (
    <>
      <rect x="6" y="4" width="4" height="16" rx="1" />
      <rect x="14" y="4" width="4" height="16" rx="1" />
    </>
  ),
  flag: <path d="M4 15s1-1 4-1 5 2 8 2 4-1 4-1V3s-1 1-4 1-5-2-8-2-4 1-4 1z" />,
  user: (
    <>
      <circle cx="12" cy="7" r="4" />
      <path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2" />
    </>
  ),
  clock: (
    <>
      <circle cx="12" cy="12" r="10" />
      <polyline points="12 6 12 12 16 14" />
    </>
  ),
  tag: (
    <>
      <path d="M12.586 2.586A2 2 0 0 0 11.172 2H4a2 2 0 0 0-2 2v7.172a2 2 0 0 0 .586 1.414l8.704 8.704a2.426 2.426 0 0 0 3.42 0l6.58-6.58a2.426 2.426 0 0 0 0-3.42z" />
      <circle cx="7.5" cy="7.5" r=".5" fill="currentColor" />
    </>
  ),
  clipboard: (
    <>
      <rect x="8" y="2" width="8" height="4" rx="1" />
      <path d="M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2" />
    </>
  ),
  "arrow-up-right": (
    <>
      <path d="M7 7h10v10" />
      <path d="M7 17 17 7" />
    </>
  ),
};

// Icon renders one 14px outline glyph from the card's single icon family.
function Icon({ name }: { name: IconName }) {
  return (
    <svg
      className="ui-icon"
      viewBox="0 0 24 24"
      width="14"
      height="14"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.6"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {ICON_PATHS[name]}
    </svg>
  );
}

// Card renders one board card in a fixed region order — title → context →
// exception → status — so the operator's eyes find the same information in the
// same place on every card. The session state is ONE derived operational
// status (model.operationalStatus) with ONE primary action; raw state lives in
// the diagnostic popover. The class names the e2e suite relies on
// (`.task-card`, `.goal-card`, `.topic-card`, `.task-title-link`, `.menu-btn`,
// `.session-toggle`, `.jump-btn`, `.flag-btn`, `.role-badge`, `.priority-chip`)
// are a contract and must not be renamed without re-targeting the Go specs.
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
  const [showMetadata, setShowMetadata] = useState(false);
  const [statusPos, setStatusPos] = useState<PopoverPosition | null>(null);
  const statusOpen = statusPos !== null;
  const statusRef = useRef<HTMLButtonElement | null>(null);
  const popoverRef = useRef<HTMLDivElement | null>(null);
  const popoverId = useId();

  // The popover is portaled to document.body, so it closes on an outside press
  // or Escape (otherwise it lingers over a dialog opened from the card), and on
  // scroll or resize it follows its status button — closing once the button
  // leaves the visible area of the scrolled container.
  useEffect(() => {
    if (!statusOpen) return;
    const close = () => setStatusPos(null);
    const follow = (event: Event) => {
      const target = event.target;
      if (target instanceof Node && popoverRef.current?.contains(target)) return;
      const button = statusRef.current;
      if (!button) return close();
      const rect = button.getBoundingClientRect();
      const scroller = target instanceof Element ? target.getBoundingClientRect() : null;
      const top = scroller ? scroller.top : 0;
      const bottom = scroller ? scroller.bottom : window.innerHeight;
      if (rect.bottom < top || rect.top > bottom) return close();
      setStatusPos(popoverPosition(rect));
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") close();
    };
    const onPress = (event: MouseEvent) => {
      const target = event.target as Node;
      if (popoverRef.current?.contains(target) || statusRef.current?.contains(target)) return;
      close();
    };
    window.addEventListener("scroll", follow, true);
    window.addEventListener("resize", follow);
    document.addEventListener("keydown", onKey);
    document.addEventListener("mousedown", onPress);
    return () => {
      window.removeEventListener("scroll", follow, true);
      window.removeEventListener("resize", follow);
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("mousedown", onPress);
    };
  }, [statusOpen]);

  const config = CARD_CONFIG[kind];
  const id = (card as { id: string }).id;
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
  const dueDate = (card as { due_date?: string }).due_date || "";
  const recentlyCompleted = Boolean((card as { recently_completed?: boolean }).recently_completed);
  const onHold = status === "hold";
  const obsidianUrl = (card as { obsidian_url?: string }).obsidian_url || "";
  const flaggedState = (card as { flagged_state?: FlaggedStateResponse }).flagged_state;
  const hold = visibleHold(card, flag, status);
  const markerInfo = flaggedStateMarker(flag, status, flaggedState);
  const marker = markerInfo ? <FlaggedStateMarker marker={markerInfo} /> : null;
  const running = (card as { running?: boolean }).running === true;
  const runningSet = (card as { running_set?: boolean }).running_set === true;
  const rawState = (card as { session_state?: string }).session_state || "none";
  const sessionID = (card as { claude_session_id?: string }).claude_session_id;
  const jumpPane = (card as { jump_pane?: string }).jump_pane;

  const jira = jiraBadge((card as { title: string }).title, (card as { jira?: string }).jira);
  const pageUrl = pageUrlFromObsidianUrl(obsidianUrl);

  const op = operationalStatus(card, now, starting.has(id));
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

  const dataAttrs: Record<string, string> = {
    [`data-${config.idDataset.replace(/[A-Z]/g, (m) => `-${m.toLowerCase()}`)}`]: id,
  };
  if (config.kindDataset !== null) dataAttrs["data-kind"] = config.kindDataset;
  if (config.vaultDataset) dataAttrs["data-vault"] = (card as { vault: string }).vault;

  // Hidden-by-default metadata: low-value values render only when the operator
  // opens "Show full metadata".
  const wantedLabel = !runningSet ? "not set" : running ? "running" : "stopped";
  // A quiet session is the one resumable state, whatever the page asks for; its
  // Stop lives in the card menu.
  const resumable = rawState === "quiet";
  const wantedKey = !runningSet ? "unset" : running ? "running" : "stopped";
  const showAssignee = assignee !== "";
  const showMode = mode !== "" && (mode !== "headless" || showMetadata);
  // The flag button is a control (present on every card so the operator can
  // flag); the *flag indicator* (`.flagged` + the flag badge) is what stays
  // hidden on an unflagged card.
  const showFlagButton = true;
  const holdPr = safeHttpUrl(hold?.pr_url);
  const exceptionText = op.exception ?? "";
  const exceptionClass =
    op.exceptionTone === "mismatch" ? "mismatch" : op.exceptionTone === "blocked" ? "blocked" : "";
  // A finished card has no urgency left to report.
  const urgent = !isTerminal(status) && exceptionText === "";
  const urgencyLine =
    urgent && tier === 0
      ? `Overdue${dueDate ? ` · due ${dueDate}` : ""}`
      : urgent && tier === 1
        ? "Due today"
        : "";
  const urgencyClass = tier === 0 ? "overdue" : tier === 1 ? "due" : "";
  const popoverRows: [string, string][] = [
    ["Requested", wantedLabel],
    ["Observed", rawState === "none" ? "none" : rawState],
    ["Last activity", activityDate || "—"],
    ["Mode", mode || "—"],
    ["Wait reason", hold ? holdDetail(hold) : "—"],
    ["Transcript", sessionID ? (rawState === "transcript_missing" ? "missing" : "present") : "none"],
  ];

  return (
    <div
      className={classes}
      {...dataAttrs}
      draggable={config.draggable}
      onDragStart={
        config.draggable
          ? (event) => {
              event.dataTransfer.effectAllowed = "move";
              event.dataTransfer.setData("text/plain", id);
              event.dataTransfer.setData("text/vault", (card as { vault?: string }).vault ?? "");
              event.currentTarget.classList.add("dragging");
              onDragStart?.(id);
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
      <div className="card-title-region">
        <h3 className="task-title">
          <a
            href={pageUrl || obsidianUrl}
            className={`task-title-link${config.titleLinkExtraClass ? ` ${config.titleLinkExtraClass}` : ""}`}
            title={pageUrl ? "Open page" : "Open in Obsidian"}
          >
            {jira.title}
          </a>
        </h3>
        <div className="card-title-actions">
          {pageUrl && (
            <a
              href={obsidianUrl}
              className="obsidian-icon obsidian-handoff"
              title="Open in Obsidian"
              aria-label="Open in Obsidian"
            >
              <Icon name="arrow-up-right" />
            </a>
          )}
          {config.menu && (
            <button
              type="button"
              className="menu-btn"
              aria-label="Card menu"
              onClick={(event) => actions.onMenu(kind, card, event.currentTarget)}
            >
              ⋯
            </button>
          )}
        </div>
      </div>

      <div className="card-context">
        {showFlagButton && (
          <button
            type="button"
            className={`flag-btn${flag ? " flagged" : ""}`}
            onClick={() => actions.onFlag(kind, card)}
            title={flag ? "Unflag — not picked for today" : "Flag — picked for today"}
          >
            <Icon name="flag" />
          </button>
        )}
        {onHold && (
          <span className="hold-badge" title={config.holdTitle}>
            <Icon name="pause" />
            HOLD
          </span>
        )}
        {showAssignee ? (
          config.assigneeClickable ? (
            <span
              className={`assignee-badge clickable${activeAssignees.includes(assignee) ? " active" : ""}`}
              onClick={() => actions.onAssigneeFilter(assignee)}
              title={activeAssignees.includes(assignee) ? "Clear filter" : `Filter by ${assignee}`}
            >
              <span className="assignee-icon">
                <Icon name="user" />
              </span>
              <span>{assignee}</span>
            </span>
          ) : (
            <span className="assignee-badge">
              <span className="assignee-icon">
                <Icon name="user" />
              </span>
              <span>{assignee}</span>
            </span>
          )
        ) : assignee === "" ? (
          <a
            className="assign-to-me-link"
            onClick={() => actions.onAssign(kind, card)}
            title={`Assign this ${kind} to me`}
          >
            + Assign to me
          </a>
        ) : null}
        {role && (
          <span className={`role-badge role-${role}`} title={roleTitle(role)}>
            {roleLabel(role)}
          </span>
        )}
        {hasPriority(priority) && (
          <span className={`priority-chip${String(priority) === "1" ? " priority-p1" : ""}`} title={`Priority ${String(priority)}`}>
            P{String(priority)}
          </span>
        )}
        {showMode && (
          <span className="mode-badge" title={modeTitle(mode)}>
            {modeLabel(mode)}
          </span>
        )}
        {(upcoming || deferred) && deferDate && (
          <span className="deferred-badge" title={`Deferred until ${deferDate}`}>
            <Icon name="clock" />
            {formatDeferBadge(deferDate, now)}
          </span>
        )}
        {jira.issueKey && jira.issueUrl && (
          <a href={jira.issueUrl} className="jira-badge" target="_blank" rel="noreferrer" title="Open in Jira">
            <span className="jira-icon">
              <Icon name="tag" />
            </span>
            <span>{jira.issueKey}</span>
          </a>
        )}
        {config.detail && (
          <button
            type="button"
            className="topic-detail-btn"
            title="Show tracked work"
            aria-label="Show tracked work"
            onClick={() => actions.onDetail(kind, card)}
          >
            <Icon name="clipboard" />
          </button>
        )}
        {marker}
        <button
          type="button"
          className="metadata-toggle"
          aria-expanded={showMetadata}
          title={showMetadata ? "Hide full metadata" : "Show full metadata"}
          onClick={() => setShowMetadata((v) => !v)}
        >
          {showMetadata ? "Hide metadata" : "Show metadata"}
        </button>
        {showMetadata && (
          <span className="metadata-extra">
            <span className="metadata-item">flag: {flag ? "flagged" : "unflagged"}</span>
            <span className="metadata-item">requested: {wantedLabel}</span>
            <span className="metadata-item">session: {rawState}</span>
            <span className="metadata-item">mode: {mode || "—"}</span>
            <span className="metadata-item">assignee: {assignee || "unassigned"}</span>
            {activityDate && <span className="metadata-item">last activity: {activityDate}</span>}
          </span>
        )}
      </div>

      {exceptionText !== "" && (
        <div className={`card-exception card-exception-${exceptionClass}`}>
          {op.exceptionTone === "blocked" && blockers.length > 0 ? (
            <span
              className="blocked-badge clickable"
              title={`blocked by ${blockers.join(", ")}`}
              onClick={() => actions.onBlocker(kind, blockers[0])}
            >
              {`Blocked by ${blockers.join(", ")}`} →
            </span>
          ) : (
            exceptionText
          )}
        </div>
      )}
      {exceptionText === "" && urgencyLine !== "" && (
        <div className={`card-exception card-exception-${urgencyClass}`}>{urgencyLine}</div>
      )}
      {hold && exceptionText === "" && urgencyLine === "" && (
        <div className="card-exception card-exception-hold" title={holdDetail(hold)}>
          {hold.summary || hold.label || hold.reason}
          {holdPr && (
            <>
              {" "}
              <a href={holdPr} target="_blank" rel="noreferrer">
                PR
              </a>
            </>
          )}
        </div>
      )}

      <div className="card-status-row">
        <button
          type="button"
          className={`operational-status tone-${op.tone}`}
          data-operational-status
          data-status-key={op.key}
          data-tone={op.tone}
          aria-expanded={statusOpen}
          aria-controls={statusOpen ? popoverId : undefined}
          aria-describedby={statusOpen ? popoverId : undefined}
          title="Session details"
          ref={statusRef}
          onClick={(event) => {
            if (statusOpen) {
              setStatusPos(null);
              return;
            }
            setStatusPos(popoverPosition(event.currentTarget.getBoundingClientRect()));
          }}
        >
          {op.label}
        </button>
        {statusPos &&
          createPortal(
            <div
              ref={popoverRef}
              id={popoverId}
              className="operational-popover"
              role="group"
              aria-label="Session details"
              style={statusPos}
            >
              {popoverRows.map(([label, value]) => (
                <div className="operational-popover-row" key={label}>
                  <span className="operational-popover-label">{label}</span>
                  <span className="operational-popover-value">{value}</span>
                </div>
              ))}
            </div>,
            document.body,
          )}
        <div className="card-status-actions">
          {op.action === "toggle" && (
            <button
              type="button"
              className={`session-toggle${running && !resumable ? " on" : ""}`}
              aria-pressed={resumable ? undefined : running}
              data-running={wantedKey}
              title={
                running && !resumable
                  ? "Write running: false on the page and ask the fleet to close the session"
                  : "Write running: true on the page and ask the fleet to open a session"
              }
              onClick={() => (resumable ? actions.onStartSession(kind, card) : actions.onToggleSession(kind, card))}
            >
              <Icon name={running && !resumable ? "stop" : "play"} />
              {resumable ? "Resume" : running ? "Stop" : "Start"}
            </button>
          )}
          {op.action === "take-over" && (
            <button type="button" className="take-over-btn" onClick={() => actions.onTakeOver(kind, card)}>
              Take over
            </button>
          )}
          {op.action === "manage" && (
            <>
              <button
                type="button"
                className="status-action-btn"
                onClick={(event) => actions.onMenu(kind, card, event.currentTarget)}
              >
                Manage
              </button>
              <button
                type="button"
                className={`session-toggle${running ? " on" : ""}`}
                aria-pressed={running}
                data-running={wantedKey}
                title="Write running: false on the page and ask the fleet to close the session"
                onClick={() => actions.onStopSession(kind, card)}
              >
                <Icon name="stop" />
                Stop
              </button>
            </>
          )}
          {(op.action === "review" || op.action === "inspect") && (
            <button
              type="button"
              className={`status-action-btn${op.action === "review" ? " primary" : ""}`}
              onClick={(event) => actions.onMenu(kind, card, event.currentTarget)}
            >
              {op.action === "review" ? "Review" : "Inspect"}
            </button>
          )}
          {op.key !== "done" && rawState === "live" && jumpPane && (
            <button
              type="button"
              className="jump-btn"
              title="Jump to this session's terminal pane"
              aria-label="Jump to this session's terminal pane"
              onClick={() => actions.onJump(kind, card)}
            >
              <Icon name="arrow-up-right" />
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

// PopoverPosition anchors the popover by its top or its bottom edge, so its
// height never has to be guessed; maxHeight is the room on that side.
interface PopoverPosition {
  left: number;
  top?: number;
  bottom?: number;
  maxHeight: number;
}

const POPOVER_WIDTH = 320;
const POPOVER_ROOM = 170;

// popoverPosition places the diagnostic popover below the status button, or
// above it when only that side has room for the six rows.
function popoverPosition(rect: DOMRect): PopoverPosition {
  const left = Math.max(8, Math.min(rect.left, window.innerWidth - POPOVER_WIDTH - 8));
  const below = window.innerHeight - rect.bottom - 14;
  const above = rect.top - 14;
  return below >= POPOVER_ROOM || below >= above
    ? { left, top: rect.bottom + 6, maxHeight: below }
    : { left, bottom: window.innerHeight - rect.top + 6, maxHeight: above };
}

// holdDetail is everything the wrapper said about a wait, for the tooltip and
// the popover's Wait reason row.
function holdDetail(hold: HoldResponse): string {
  return [
    hold.label || hold.reason,
    hold.summary,
    hold.since && `since ${hold.since}`,
    hold.until && `until ${hold.until}`,
    hold.card_id && `card ${hold.card_id}`,
    hold.blockers?.length ? `blocked by ${hold.blockers.join(", ")}` : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

// safeHttpUrl returns value only when it parses as an http(s) URL.
function safeHttpUrl(value?: string): string {
  if (!value) return "";
  try {
    const parsed = new URL(value);
    return parsed.protocol === "https:" || parsed.protocol === "http:" ? parsed.href : "";
  } catch {
    return "";
  }
}

// visibleHold resolves the wrapper hold reason that actually renders. The
// suppression rules are unchanged: a non-flagged or terminal card has no hold,
// a `not-absent` hold is redundant while the session is live, and a `blocked`
// hold is suppressed when the card's own exception row already names the
// blockers.
function visibleHold(card: CardModel, flag: boolean, status?: string): HoldResponse | null {
  const hold = (card as { hold_reason?: HoldResponse }).hold_reason;
  if (!hold || !flag || isTerminal(status)) return null;
  if (hold.reason === "not-absent" && (card as { session_state?: string }).session_state === "live") {
    return null;
  }
  const cardBlockers = (card as { blockers?: string[] }).blockers ?? [];
  if (hold.reason === "blocked" && cardBlockers.length > 0) return null;
  return hold;
}

const FLAGGED_STATE_MARKERS: Record<string, { glyph: string; label: string }> = {
  broken: { glyph: "✖", label: "broken" },
  waiting: { glyph: "◷", label: "waiting" },
  "waiting-on-operator": { glyph: "◆", label: "waiting on you" },
  unknown: { glyph: "?", label: "state unknown" },
};

interface FlaggedMarker {
  key: string;
  glyph: string;
  label: string;
}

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

// Keep ReactNode import used for older callers that referenced it.
export type CardNode = ReactNode;
