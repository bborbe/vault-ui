import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from "react";
import { switchTarget, type Card as CardModel, type CardKind } from "../model";

export interface MenuState {
  kind: CardKind;
  card: CardModel;
  anchor: HTMLElement;
}

export type MenuAction =
  | "toggle_metadata"
  | "force_close"
  | "switch_mode"
  | "clear_session"
  | "complete_task"
  | "defer_task"
  | "abort_task"
  | "hold_task"
  | "resume_task"
  | "complete_goal"
  | "defer_goal"
  | "abort_goal"
  | "hold_goal"
  | "resume_goal"
  | "complete_topic"
  | "defer_topic"
  | "abort_topic"
  | "hold_topic"
  | "resume_topic";

interface MenuItem {
  label: string;
  action: MenuAction;
  disabled?: boolean;
  /** Renders in the destructive style. */
  danger?: boolean;
}

// isLiveSession reports a card whose session is live or closing: the states
// Force Close applies to.
function isLiveSession(card: CardModel): boolean {
  const state = (card as { session_state?: string }).session_state;
  return state === "live" || state === "closing";
}

// menuItems is the per-kind lifecycle menu. Task, goal and topic share the
// shape; only the labels and the clear-session wording differ.
function menuItems(kind: CardKind, card: CardModel): MenuItem[] {
  const hasSession = Boolean((card as { claude_session_id?: string }).claude_session_id);
  const onHold = (card as { status?: string }).status === "hold";
  if (kind === "topic") {
    return [
      ...(hasSession ? [{ label: "Reset Session", action: "clear_session" as const }] : []),
      { label: "Complete Topic", action: "complete_topic" },
      { label: "Defer Topic", action: "defer_topic" },
      { label: "Abort Topic", action: "abort_topic" },
      onHold
        ? { label: "Resume Topic", action: "resume_topic" }
        : { label: "Hold Topic", action: "hold_topic" },
    ];
  }
  if (kind === "goal") {
    return [
      ...(hasSession ? [{ label: "Reset Session", action: "clear_session" as const }] : []),
      { label: "Complete Goal", action: "complete_goal" },
      { label: "Defer Goal", action: "defer_goal" },
      { label: "Abort Goal", action: "abort_goal" },
      onHold
        ? { label: "Resume Goal", action: "resume_goal" }
        : { label: "Hold Goal", action: "hold_goal" },
    ];
  }
  return [
    ...(hasSession ? [{ label: "Clear Session", action: "clear_session" as const }] : []),
    { label: "Complete Task", action: "complete_task" },
    { label: "Defer Task", action: "defer_task" },
    { label: "Abort Task", action: "abort_task" },
    onHold
      ? { label: "Resume Task", action: "resume_task" }
      : { label: "Hold Task", action: "hold_task" },
  ];
}

// Menu is the card's lifecycle popup. It is positioned next to its trigger,
// flipped up and clamped horizontally so a menu opened near the viewport edge
// stays on screen, and it closes on the first click outside.
export default function Menu({
  state,
  showsMetadata = false,
  onSelect,
  onClose,
}: {
  state: MenuState;
  showsMetadata?: boolean;
  onSelect: (action: MenuAction) => void;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [position, setPosition] = useState<{ top: number; left: number } | null>(null);

  useLayoutEffect(() => {
    const menu = ref.current;
    if (!menu) return;
    const rect = state.anchor.getBoundingClientRect();
    const menuRect = menu.getBoundingClientRect();
    let top = rect.bottom + 5;
    if (top + menuRect.height > window.innerHeight) {
      top = rect.top - menuRect.height - 5;
    }
    let left = rect.left - 150;
    if (left < 0) {
      left = 5;
    } else if (left + menuRect.width > window.innerWidth) {
      left = window.innerWidth - menuRect.width - 5;
    }
    setPosition({ top, left });
  }, [state.anchor]);

  // Focus the first item once the menu is placed, so it works from the keyboard.
  const placed = position !== null;
  useEffect(() => {
    if (placed) ref.current?.querySelector<HTMLElement>("[role=menuitem]")?.focus({ preventScroll: true });
  }, [placed]);

  const onItemKey = (event: ReactKeyboardEvent<HTMLElement>, select: () => void) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      select();
      return;
    }
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    event.preventDefault();
    const items = Array.from(ref.current?.querySelectorAll<HTMLElement>("[role=menuitem]") ?? []);
    const step = event.key === "ArrowDown" ? 1 : -1;
    items[(items.indexOf(event.currentTarget) + step + items.length) % items.length]?.focus();
  };

  useEffect(() => {
    // Capture phase: the trigger's own click must not immediately close the
    // menu it just opened.
    const onClick = (event: MouseEvent) => {
      if (ref.current && !ref.current.contains(event.target as Node)) {
        event.stopPropagation();
        onClose();
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      onClose();
      state.anchor.focus();
    };
    const timer = window.setTimeout(() => {
      document.addEventListener("click", onClick, true);
      document.addEventListener("keydown", onKeyDown);
    }, 0);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("click", onClick, true);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [onClose, state.anchor]);

  const nextMode = switchTarget(state.card);
  const items: MenuItem[] = [
    ...menuItems(state.kind, state.card),
    ...(nextMode ? [{ label: `Switch to ${nextMode}`, action: "switch_mode" as const }] : []),
    ...(isLiveSession(state.card)
      ? [{ label: "Force Close Session…", action: "force_close" as const, danger: true }]
      : []),
    { label: showsMetadata ? "Hide Metadata" : "Show Metadata", action: "toggle_metadata" },
  ];

  return (
    <div
      ref={ref}
      className="task-menu"
      role="menu"
      style={
        position
          ? { position: "fixed", top: position.top, left: position.left }
          : { position: "fixed", visibility: "hidden" }
      }
    >
      {items.map((item) => (
        <div
          key={item.action}
          className={`task-menu-item${item.disabled ? " disabled" : ""}${item.danger ? " danger" : ""}`}
          role="menuitem"
          tabIndex={-1}
          aria-disabled={item.disabled || undefined}
          onClick={item.disabled ? undefined : () => onSelect(item.action)}
          onKeyDown={(event) => onItemKey(event, () => !item.disabled && onSelect(item.action))}
        >
          {item.label}
        </div>
      ))}
    </div>
  );
}
