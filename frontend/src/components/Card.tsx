import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import type { FlaggedStateResponse, HoldResponse } from "../types";
import type { Card as CardModel, CardKind } from "../model";
import {
  CARD_CONFIG,
  dateChips,
  formatActivityAge,
  formatDeferBadge,
  hasPriority,
  isTerminal,
  jiraBadge,
  modeLabel,
  modeTitle,
  pendingSwitch,
  sessionTypeOf,
  shownMode,
  switchTarget,
  operationalStatus,
  operatorFlagged,
  stopUnfulfilled,
  pageUrlFromObsidianUrl,
  roleLabel,
  roleTitle,
  urgencyTier,
  wantedRunning,
} from "../model";
import Icon from "./Icon";

export interface CardActions {
  /** run is the wanted state the button writes: true for Start, false for Stop. */
  onToggleSession: (kind: CardKind, card: CardModel, run: boolean) => void;
  onForceStop: (kind: CardKind, card: CardModel) => void;
  onJump: (kind: CardKind, card: CardModel) => void;
  onSessionTab: (kind: CardKind, card: CardModel, action: "attach" | "detach") => Promise<boolean>;
  onFlag: (kind: CardKind, card: CardModel) => void;
  onMenu: (kind: CardKind, card: CardModel, anchor: HTMLElement) => void;
  onAssign: (kind: CardKind, card: CardModel) => void;
  onAssigneeFilter: (assignee: string) => void;
  onDetail: (kind: CardKind, card: CardModel) => void;
  onBlocker: (kind: CardKind, name: string) => void;
  onSetMode: (kind: CardKind, card: CardModel, mode: "headless" | "interactive") => void;
}

// Card renders one board card in a fixed region order — title → context →
// exception → status — so the operator's eyes find the same information in the
// same place on every card. The session state is ONE derived operational
// status (model.operationalStatus) beside one Start / Stop button; raw state lives in
// the diagnostic popover. The class names the e2e suite relies on
// (`.task-card`, `.goal-card`, `.topic-card`, `.task-title-link`, `.menu-btn`,
// `.session-toggle`, `.jump-btn`, `.flag-btn`, `.role-badge`, `.priority-chip`)
// are a contract and must not be renamed without re-targeting the Go specs.
export default function Card({
  kind,
  card,
  actions,
  now,
  activeAssignees,
  showMetadata = false,
  stopping = false,
  onDragStart,
  onDragEnd,
}: {
  kind: CardKind;
  card: CardModel;
  actions: CardActions;
  now: Date;
  activeAssignees: string[];
  /** Set from the card menu; reveals the metadata hidden by default. */
  showMetadata?: boolean;
  /** The guarded stop has no answer yet, so the button must not force. */
  stopping?: boolean;
  onDragStart?: (id: string) => void;
  onDragEnd?: () => void;
}) {
  const [statusPos, setStatusPos] = useState<PopoverPosition | null>(null);
  const [tabPending, setTabPending] = useState(false);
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

  // The board learns of an opened or closed tab a few seconds after the click.
  // Until then the button on screen describes the past, so it stays disabled.
  const shownPane = (card as { jump_pane?: string }).jump_pane;
  useEffect(() => setTabPending(false), [shownPane]);
  useEffect(() => {
    if (!tabPending) return;
    const timer = window.setTimeout(() => setTabPending(false), TAB_PENDING_MS);
    return () => window.clearTimeout(timer);
  }, [tabPending]);
  const moveTab = async (action: "attach" | "detach") => {
    setTabPending(true);
    if (!(await actions.onSessionTab(kind, card, action))) setTabPending(false);
  };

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
  const recentlyCompleted = Boolean((card as { recently_completed?: boolean }).recently_completed);
  const onHold = status === "hold";
  const obsidianUrl = (card as { obsidian_url?: string }).obsidian_url || "";
  const flaggedState = (card as { flagged_state?: FlaggedStateResponse }).flagged_state;
  const hold = visibleHold(card, flag, status);
  const markerInfo = flaggedStateMarker(flag, status, flaggedState);
  const marker = markerInfo ? <FlaggedStateMarker marker={markerInfo} /> : null;
  const running = wantedRunning(card);
  const runningSet = (card as { running_set?: boolean }).running_set === true;
  const rawState = (card as { session_state?: string }).session_state || "no session";
  const sessionID = (card as { claude_session_id?: string }).claude_session_id;
  const sessionHost = (card as { claude_session_host?: string }).claude_session_host || "unknown";
  const hostHint = sessionID ? ` · session host: ${sessionHost}` : "";
  const jumpPane = (card as { jump_pane?: string }).jump_pane;
  const detachable = (card as { detachable?: boolean }).detachable === true;

  const jira = jiraBadge((card as { title: string }).title, (card as { jira?: string }).jira);
  const pageUrl = pageUrlFromObsidianUrl(obsidianUrl);

  const op = operationalStatus(card, now);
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
  // picks Show Metadata in the card menu.
  const wantedLabel = running ? "running" : runningSet ? "stopped" : "not set";
  const wantedKey = running ? "running" : runningSet ? "stopped" : "unset";
  // The operator's flag alone keeps the row wanted, so its stop clears the flag.
  const unflags = operatorFlagged(card);
  // A session that runs or is being launched can only be stopped, even when the
  // page never asked for it or already asks for a stop.
  const sessionLive = op.key === "live" || op.key === "closing" || op.key === "starting";
  const stops = running || sessionLive;
  const forces = !stopping && stopUnfulfilled(card);
  const showAssignee = assignee !== "";
  // A live card shows what its session really is; the page's mode only says how
  // the next Start opens the row, and the two can differ.
  const sessionType = sessionTypeOf(card);
  const shownType = shownMode(card);
  const nextMode = switchTarget(card);
  const switchingTo = pendingSwitch(card);
  const detached = sessionType === "interactive" && !jumpPane;
  const sessionShown = op.key === "live" || op.key === "closing";
  // The flag button is a control (present on every card so the operator can
  // flag); the *flag indicator* (`.flagged` + the flag badge) is what stays
  // hidden on an unflagged card.
  const showFlagButton = true;
  const holdPr = safeHttpUrl(hold?.pr_url);
  const exceptionText = op.exception ?? "";
  // The blocker line shows whatever the status is, so a live or waiting row
  // still names what blocks it.
  const showBlockers = blockers.length > 0 && !isTerminal(status);
  // A finished card has no date left to keep.
  const dates =
    kind === "task" && !isTerminal(status)
      ? dateChips(card as { due_date?: string; planned_date?: string }, now)
      : [];
  const popoverRows: [string, string][] = [
    ["Requested", wantedLabel],
    ["Observed", rawState],
    ["Last activity", activityDate || "—"],
    ["Mode", mode || "—"],
    ["Wait reason", hold ? holdDetail(hold) : "—"],
    ["Transcript", sessionID ? "present" : "none"],
    ["Session host", sessionID ? sessionHost : "—"],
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
            title={flag ? "Unflag — a running session keeps running" : "Flag — should run: the fleet opens a session"}
          >
            <Icon name="flag" />
          </button>
        )}
        {nextMode && (
          <button
            type="button"
            className={`mode-badge mode-control${sessionType ? ` session-type session-type-${sessionType}` : ""}`}
            title={
              sessionType === "headless"
                ? "This session runs headless: click to switch it to interactive"
                : detached
                  ? "This session is interactive, but no terminal tab shows it. Click to switch it to headless"
                  : sessionType
                    ? "This session runs in a terminal tab: click to switch it to headless"
                    : `${modeTitle(mode)} — click to switch to ${nextMode}`
            }
            onClick={() => actions.onSetMode(kind, card, nextMode)}
          >
            {(shownType === "headless" || shownType === "interactive") && (
              <Icon name={shownType === "headless" ? "bot" : "terminal"} />
            )}
            {modeLabel(shownType)}
            {detached && " · no tab"}
            <Icon name="switch" />
          </button>
        )}
        {dates.map((date) => (
          <span key={date.text} className={`date-chip date-chip-${date.tone}`}>
            <Icon name="calendar" />
            {date.text}
          </span>
        ))}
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

      {showBlockers && (
        <div className="card-exception card-exception-blocked">
          <span
            className="blocked-badge clickable"
            title={`blocked by ${blockers.join(", ")}`}
            onClick={() => actions.onBlocker(kind, blockers[0])}
          >
            {`Blocked by ${blockers.join(", ")}`} →
          </span>
        </div>
      )}
      {switchingTo && (
        <div
          className="card-exception card-exception-switching"
          title="The fleet switches the session once its current turn ends, and retries until it has"
        >
          switching to {switchingTo}…
        </div>
      )}
      {exceptionText !== "" && <div className="card-exception card-exception-mismatch">{exceptionText}</div>}
      {hold && !showBlockers && exceptionText === "" && (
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
          title={
            (op.key === "live" || op.key === "closing"
              ? `Session is live${activityDate ? `, last active ${formatActivityAge(activityDate, now)} ago` : ""} — click for session details`
              : op.key === "starting"
                ? "Launch turn in flight — click for session details"
                : "Session details") + hostHint
          }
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
          {op.key !== "done" && (
            <button
              type="button"
              className={`session-toggle${stops ? " on" : ""}`}
              aria-pressed={stops}
              data-running={wantedKey}
              title={
                forces
                  ? "The session is still live after a stop request: close it now, even if it is busy or waits for an answer"
                  : unflags
                  ? "Clear the flag, write running: false on the page and ask the fleet to close the session"
                  : stops
                  ? "Write running: false on the page and ask the fleet to close the session"
                  : "Write running: true on the page and ask the fleet to open a session"
              }
              onKeyDown={(event) => {
                // Nor is Enter held down since Stop: each repeat would click again.
                if (forces && event.repeat) event.preventDefault();
              }}
              onClick={(event) => {
                if (!forces) {
                  actions.onToggleSession(kind, card, !stops);
                  return;
                }
                // The second click of a double-click on Stop is not a force stop.
                if (event.detail > 1) return;
                actions.onForceStop(kind, card);
              }}
            >
              <Icon name={stops ? "stop" : "play"} />
              {forces ? "Force stop" : unflags ? "Unflag and stop" : stops ? "Stop" : "Start"}
            </button>
          )}
          {(op.key === "live" || op.key === "closing") && jumpPane && (
            <button
              type="button"
              className="jump-btn"
              title="Jump to this session's terminal pane"
              aria-label="Jump to this session's terminal pane"
              onClick={() => actions.onJump(kind, card)}
            >
              <Icon name="arrow-up-right" />
              Jump
            </button>
          )}
          {sessionShown && jumpPane && detachable && (
            <button
              type="button"
              className="session-tab-btn detach-btn"
              title="Close this session's terminal tab. The session keeps running."
              disabled={tabPending}
              onClick={() => void moveTab("detach")}
            >
              <Icon name="unlink" />
              Detach
            </button>
          )}
          {sessionShown && detached && detachable && (
            <button
              type="button"
              className="session-tab-btn attach-btn"
              title="Open a new terminal tab on this running session"
              disabled={tabPending}
              onClick={() => void moveTab("attach")}
            >
              <Icon name="terminal" />
              Reattach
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

// TAB_PENDING_MS bounds how long Detach and Reattach stay disabled after a click:
// longer than claude-wrapper's answer plus the board's refresh.
const TAB_PENDING_MS = 60_000;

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
  if (
    hold.reason === "not-absent" &&
    ((card as { session_state?: string }).session_state === "live" ||
      (card as { session_state?: string }).session_state === "closing")
  ) {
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
