import { useRef, useState } from "react";
import type { StopResponse } from "../api";

// REFUSAL_LABELS spell out the wrapper's refusal tokens (`refused:<token>`).
const REFUSAL_LABELS: Record<string, string> = {
  "unknown-session-id": "session id unknown",
  "ambiguous-pid": "more than one process matches the session",
  "held-session": "session is held",
  "busy-target": "session is busy",
  "dirty-worktree": "worktree has uncommitted changes",
  "gate-held": "a gate is held",
  "gate-unanswerable": "a gate cannot be answered",
  "headless-target": "headless session",
  "task-unresolved": "task could not be resolved",
  "task-not-terminal": "task is not finished",
  "close-worker-error": "close failed",
  "close-worker-unrunnable": "close could not run",
};

const REFUSED_PREFIX = "refused:";

// refusalToken returns the token of a `refused:<token>` result, or null when
// the result is not a refusal.
export function refusalToken(result: string): string | null {
  return result.startsWith(REFUSED_PREFIX) ? result.slice(REFUSED_PREFIX.length) : null;
}

// refusalLabel renders a refusal token for humans; an unknown token is shown
// with its dashes turned into spaces.
export function refusalLabel(token: string): string {
  return REFUSAL_LABELS[token] ?? (token.replace(/-/g, " ") || "refused");
}

type StopState =
  | { phase: "idle" }
  | { phase: "busy" }
  | { phase: "refused"; label: string; detail: string }
  | { phase: "done" };

// settled holds each card's last Stop refusal, keyed by the caller's stopKey.
// A Stop writes the page's `running` field, and that write makes the board
// re-render the card — which used to remount this control and drop a refusal
// a second after it arrived. Keeping the settled answer outside the component
// lets the chip and its Close button survive that refresh (until a page reload).
const settled = new Map<string, StopState>();

// resetStopResults empties the settled answers; tests call it between cases.
export function resetStopResults(): void {
  settled.clear();
}

// StopControl is the one Stop button shared by task, goal and topic cards. It
// is rendered only while the card's session is live. A closed or stopped answer
// makes it disappear (the caller refreshes the card); a refusal leaves the
// stopped state, the refusal in words and a Close button that asks again — the
// wrapper's stop is idempotent, so asking again retries the close. stopKey
// names the row (vault, kind, name) so its answer outlives a card refresh.
//
// stopped is the page's own Stop mark as the server reports it. A live card
// whose page is stopped was stopped but not closed — by this browser before a
// reload, by another one, or from the command line — so with no answer of its
// own the control shows "⏹ stopped" and the same Close. A refusal this browser
// saw still wins: it says why the close was refused.
export default function StopControl({
  onStop,
  stopKey,
  stopped = false,
  flagged = false,
}: {
  onStop: () => Promise<StopResponse>;
  stopKey?: string;
  stopped?: boolean;
  flagged?: boolean;
}) {
  const [state, setLocalState] = useState<StopState>(
    () => (stopKey ? settled.get(stopKey) : undefined) ?? { phase: "idle" },
  );
  const setState = (next: StopState) => {
    if (stopKey && next.phase === "refused") {
      settled.set(stopKey, next);
    } else if (stopKey && next.phase === "done") {
      // A closed row that goes live again later must show a fresh Stop.
      settled.delete(stopKey);
    }
    setLocalState(next);
  };

  const inFlight = useRef(false);

  const stop = async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    setState({ phase: "busy" });
    try {
      const result = await onStop();
      const token = refusalToken(result.result);
      if (token === null) {
        setState({ phase: "done" });
        return;
      }
      setState({ phase: "refused", label: refusalLabel(token), detail: result.detail ?? "" });
    } catch (err) {
      setState({ phase: "refused", label: (err as Error).message, detail: "" });
    } finally {
      inFlight.current = false;
    }
  };

  if (state.phase === "done") return null;

  if (state.phase === "refused") {
    return (
      <>
        <span className="stop-refused" title={state.detail || undefined}>
          ⏹ not closed: {state.label}
        </span>
        <button type="button" className="stop-close-btn" onClick={() => void stop()}>
          Close
        </button>
      </>
    );
  }

  if (state.phase === "idle" && stopped) {
    return (
      <>
        <span className="stop-refused" title="This page is stopped but its session is still live">
          ⏹ stopped
        </span>
        <button type="button" className="stop-close-btn" onClick={() => void stop()}>
          Close
        </button>
      </>
    );
  }

  return (
    <>
      {flagged && (
        <span
          className="stop-reopen-hint"
          title="A stopped flagged row has running set again and is reopened on the next tick"
        >
          Stop reopens this flagged row on the next tick
        </span>
      )}
      <button
        type="button"
        className="stop-btn"
        disabled={state.phase === "busy"}
        title="Stop this session and close it"
        onClick={() => void stop()}
      >
        {state.phase === "busy" ? "Stopping…" : "⏹ Stop"}
      </button>
    </>
  );
}
