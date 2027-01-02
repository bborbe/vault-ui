import { useState } from "react";
import type { Card as CardModel, CardKind, SortKey } from "../model";
import { PHASE_LABELS, UNKNOWN_COLUMN, bucketCards, cardKey, columnsFor } from "../model";
import Card, { type CardActions } from "./Card";

// The board renders every row while the filter stays small enough to paint
// cheaply. Past ROW_BUDGET cards it renders at most COLUMN_CAP per column and
// reveals the rest on request, so the DOM stays proportional to what the
// operator is looking at rather than to the vault. Below the budget nothing is
// hidden: the default filter must keep showing every row it matched.
export const ROW_BUDGET = 600;
export const COLUMN_CAP = 80;
export const REVEAL_PAGE = 200;

// Board renders the columns and their cards. The `data-phase` attribute, the
// `.kanban-column` / `.cards` structure and the `.view-toggle-btn[data-view]`
// buttons are the e2e suite's contract and the old stylesheet's selectors.
export default function Board({
  kind,
  cards,
  sort,
  actions,
  now,
  metadataOpen,
  isStopping,
  activeAssignees,
  onDropPhase,
}: {
  kind: CardKind;
  cards: CardModel[];
  sort: SortKey;
  actions: CardActions;
  now: Date;
  /** Card keys whose hidden metadata is shown. */
  metadataOpen: Set<string>;
  /** Whether the card's guarded stop still waits for the fleet's answer. */
  isStopping?: (card: CardModel) => boolean;
  activeAssignees: string[];
  onDropPhase: (itemID: string, vault: string, phase: string) => void;
}) {
  const [dragOver, setDragOver] = useState<string | null>(null);
  const [revealed, setRevealed] = useState<Record<string, number>>({});
  const { byColumn } = bucketCards(kind, cards, sort);
  const columns = columnsFor(kind);
  // A small filter renders in full; only a large one is bounded, so the
  // default view keeps every row and the bound applies where the cost is.
  const bounded = cards.length > ROW_BUDGET;

  return (
    <div className="kanban-board">
      {columns.map((column) => {
        const columnCards = byColumn.get(column) ?? [];
        const cap = bounded ? COLUMN_CAP + (revealed[column] ?? 0) : columnCards.length;
        const visible = columnCards.slice(0, cap);
        const hiddenCount = columnCards.length - visible.length;
        // The "—" lane exists only for goals and topics that carry no phase,
        // and stays hidden while it holds nothing.
        const hidden = column === UNKNOWN_COLUMN && columnCards.length === 0;
        return (
          <div
            key={column}
            className={`kanban-column${hidden ? " hidden" : ""}`}
            data-phase={column}
          >
            <h2 data-column-header={column}>{PHASE_LABELS[column] ?? column}</h2>
            <div
              className={`cards${dragOver === column ? " drag-over" : ""}`}
              id={`cards-${column}`}
              onDragOver={(event) => {
                event.preventDefault();
                setDragOver(column);
              }}
              onDragLeave={() => setDragOver((current) => (current === column ? null : current))}
              onDrop={(event) => {
                event.preventDefault();
                setDragOver(null);
                // The "—" lane is where a card with no recognised phase sits,
                // not a phase the vault accepts: dropping there would PATCH
                // phase "unknown" and be refused by the write.
                if (column === UNKNOWN_COLUMN) return;
                const taskID = event.dataTransfer.getData("text/plain");
                const vault = event.dataTransfer.getData("text/vault");
                // Only a card this board is showing may move: a stale or
                // foreign drag must not PATCH an id the user cannot see. The
                // vault is part of the match because a topic id is not unique
                // across vaults.
                if (!taskID) return;
                const dropped = cards.find(
                  (card) =>
                    (card as { id: string }).id === taskID &&
                    ((card as { vault?: string }).vault ?? "") === vault,
                );
                if (!dropped) return;
                onDropPhase(taskID, vault, column);
              }}
            >
              {visible.map((card) => (
                <Card
                  key={`${kind}:${(card as { vault?: string }).vault ?? ""}:${(card as { id: string }).id}`}
                  kind={kind}
                  card={card}
                  actions={actions}
                  now={now}
                  showMetadata={metadataOpen.has(cardKey(kind, card))}
                  stopping={isStopping?.(card) ?? false}
                  activeAssignees={activeAssignees}
                />
              ))}
            </div>
            {hiddenCount > 0 && (
              <button
                type="button"
                className="cards-more"
                data-column-more={column}
                data-hidden-count={hiddenCount}
                onClick={() =>
                  setRevealed((current) => ({
                    ...current,
                    [column]: (current[column] ?? 0) + REVEAL_PAGE,
                  }))
                }
              >
                Show {Math.min(REVEAL_PAGE, hiddenCount)} more ({hiddenCount} hidden)
              </button>
            )}
          </div>
        );
      })}
    </div>
  );
}
