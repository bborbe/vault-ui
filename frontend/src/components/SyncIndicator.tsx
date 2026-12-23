import { useEffect, useRef, useState } from "react";
import { describeFields, summarize, type SyncEntry } from "../syncLog";

const STATE_LABEL: Record<SyncEntry["state"], string> = {
  waiting: "waiting",
  failed: "✗ failed",
  unconfirmed: "⚠ unconfirmed",
};

function age(ms: number): string {
  const seconds = Math.max(0, Math.round(ms / 1000));
  return seconds < 60 ? `${seconds}s` : `${Math.floor(seconds / 60)}m`;
}

// SyncIndicator is the header badge counting board writes not yet confirmed by
// the server. Hover or click opens the list of those writes.
export default function SyncIndicator({
  log,
  now,
  onDismiss,
}: {
  log: SyncEntry[];
  now: number;
  onDismiss?: (key: string) => void;
}) {
  const [pinned, setPinned] = useState(false);
  const [hover, setHover] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const { count, level } = summarize(log, now);

  // An emptied badge unmounts its list; drop the pin so the next write does
  // not reopen it unasked.
  useEffect(() => {
    if (count === 0) {
      setPinned(false);
      setHover(false);
    }
  }, [count]);

  useEffect(() => {
    if (!pinned) return;
    const onDocumentClick = (event: MouseEvent) => {
      if (ref.current && !ref.current.contains(event.target as Node)) setPinned(false);
    };
    document.addEventListener("click", onDocumentClick);
    return () => document.removeEventListener("click", onDocumentClick);
  }, [pinned]);

  if (count === 0) return null;
  const open = pinned || hover;

  return (
    <div
      className="sync-indicator"
      ref={ref}
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
    >
      <button
        type="button"
        className={`sync-badge sync-${level}`}
        data-testid="sync-badge"
        title="Board writes not yet confirmed"
        onClick={() => setPinned((value) => !value)}
      >
        ⟳ {count}
      </button>
      {open && (
        <ul className="sync-list" data-testid="sync-list">
          {log.map((entry) => (
            <li key={`${entry.key}-${entry.startedAt}`} className={`sync-row sync-row-${entry.state}`}>
              <span className="sync-title">{entry.title}</span>
              <span className="sync-fields">{describeFields(entry.fields)}</span>
              <span className="sync-state">
                {STATE_LABEL[entry.state]}
                {entry.reason ? `: ${entry.reason}` : ""}
              </span>
              <span className="sync-age">{age(now - entry.startedAt)}</span>
              {entry.state === "unconfirmed" && (
                <>
                  <span className="sync-note">
                    vault-api has not confirmed this edit — the card may fall back to the old value
                  </span>
                  {onDismiss && (
                    <button
                      type="button"
                      className="sync-dismiss"
                      aria-label={`Dismiss ${entry.title}`}
                      title="Dismiss"
                      onClick={() => onDismiss(entry.key)}
                    >
                      ×
                    </button>
                  )}
                </>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
