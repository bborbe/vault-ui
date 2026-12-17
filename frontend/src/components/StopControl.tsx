import { useRef, useState } from "react";
import type { StopResponse } from "../api";

// REFUSAL_LABELS spell out the wrapper's refusal tokens (`refused:<token>`).
const REFUSAL_LABELS: Record<string, string> = {
  "unknown-session-id": "session id unknown",
  "unknown-session": "session not in the registry",
  "ambiguous-pid": "more than one process matches the session",
  "ambiguous-name": "more than one session matches",
  "identity-unproven": "session identity could not be proven",
  "signal-failed": "could not signal the session",
  "registry-unreadable": "session registry could not be read",
  "page-unreadable": "page could not be read",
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
  | { phase: "closing" }
  | { phase: "refused"; label: string; detail: string }
  | { phase: "forcing" }
  | { phase: "done" };

// settled holds each card's last Stop refusal, keyed by the caller's stopKey.
// A Stop writes the page's `running` field, and that write makes the board
// re-render the card — which used to remount this control and drop a refusal
// a second after it arrived. Keeping the settled answer outside the component
// lets the chip and its Force Close button survive that refresh (until a page
// reload).
const settled = new Map<string, StopState>();

// resetStopResults empties the settled answers; tests call it between cases.
export function resetStopResults(): void {
  settled.clear();
}

// StopControl is the one two-step Stop control shared by task, goal and topic
// cards, headless and interactive alike. It is rendered only while the card's
// session is live.
//
// First press runs the guarded stop (onStop): the button turns into Force Close
// while the close is in flight and stays Force Close when the wrapper refuses
// (busy-target, gate-held, live-workers, …). A second press on Force Close
// (onForceStop) kills the session without waiting for it to be idle. A closed
// or stopped answer makes the control disappear (the caller refreshes the
// card); a refusal leaves the refusal in words and the Force Close button.
// stopKey names the row (vault, kind, name) so its answer outlives a card
// refresh.
//
// stopped is the page's own Stop mark as the server reports it. A live card
// whose page is stopped was stopped but not closed — by this browser before a
// reload, by another one, or from the command line — so with no answer of its
// own the control shows "⏹ stopped" and a Close button that starts the same
// two-step flow. A refusal this browser saw still wins: it says why the close
// was refused.
export default function StopControl({
  onStop,
  onForceStop,
  stopKey,
  stopped = false,
  flagged = false,
}: {
  onStop: () => Promise<StopResponse>;
  onForceStop: () => Promise<StopResponse>;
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

  // generation invalidates an earlier call's answer: pressing Force Close while
  // the graceful stop is still in flight must not let that stop's late refusal
  // land on top of the force state.
  const generation = useRef(0);
  const stopInFlight = useRef(false);
  const forceInFlight = useRef(false);

  const stop = async () => {
    if (stopInFlight.current || forceInFlight.current) return;
    stopInFlight.current = true;
    const gen = ++generation.current;
    setState({ phase: "closing" });
    try {
      const result = await onStop();
      if (gen !== generation.current) return;
      const token = refusalToken(result.result);
      if (token === null) {
        setState({ phase: "done" });
        return;
      }
      setState({ phase: "refused", label: refusalLabel(token), detail: result.detail ?? "" });
    } catch (err) {
      if (gen !== generation.current) return;
      setState({ phase: "refused", label: (err as Error).message, detail: "" });
    } finally {
      stopInFlight.current = false;
    }
  };

  const force = async () => {
    if (forceInFlight.current) return;
    forceInFlight.current = true;
    const gen = ++generation.current;
    setState({ phase: "forcing" });
    try {
      const result = await onForceStop();
      if (gen !== generation.current) return;
      const token = refusalToken(result.result);
      if (token === null) {
        setState({ phase: "done" });
        return;
      }
      setState({ phase: "refused", label: refusalLabel(token), detail: result.detail ?? "" });
    } catch (err) {
      if (gen !== generation.current) return;
      setState({ phase: "refused", label: (err as Error).message, detail: "" });
    } finally {
      forceInFlight.current = false;
    }
  };

  if (state.phase === "done") return null;

  if (state.phase === "closing" || state.phase === "forcing") {
    return (
      <>
        <span
          className="stop-closing"
          title={
            state.phase === "forcing"
              ? "Killing the session now"
              : "Closing the session — press Force Close to kill it without waiting"
          }
        >
          {state.phase === "forcing" ? "⏹ force closing…" : "⏹ closing…"}
        </span>
        <button
          type="button"
          className="stop-force-btn"
          disabled={state.phase === "forcing"}
          title="Kill this session now without waiting for it to be idle"
          onClick={() => void force()}
        >
          {state.phase === "forcing" ? "Force Closing…" : "Force Close"}
        </button>
      </>
    );
  }

  if (state.phase === "refused") {
    return (
      <>
        <span className="stop-refused" title={state.detail || undefined}>
          ⏹ not closed: {state.label}
        </span>
        <button type="button" className="stop-force-btn" onClick={() => void force()}>
          Force Close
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
    <button
      type="button"
      className="stop-btn"
      title={
        flagged
          ? "Stop reopens this flagged row on the next tick"
          : "Stop this session and close it"
      }
      onClick={() => void stop()}
    >
      ⏹ Stop
    </button>
  );
}
