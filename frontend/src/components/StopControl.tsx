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

// StopControl is the one Stop button shared by task, goal and topic cards. It
// is rendered only while the card's session is live. A closed or stopped answer
// makes it disappear (the caller refreshes the card); a refusal leaves the
// stopped state, the refusal in words and a Close button that asks again — the
// wrapper's stop is idempotent, so asking again retries the close.
export default function StopControl({ onStop }: { onStop: () => Promise<StopResponse> }) {
  const [state, setState] = useState<StopState>({ phase: "idle" });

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

  return (
    <button
      type="button"
      className="stop-btn"
      disabled={state.phase === "busy"}
      title="Stop this session and close it"
      onClick={() => void stop()}
    >
      {state.phase === "busy" ? "Stopping…" : "⏹ Stop"}
    </button>
  );
}
