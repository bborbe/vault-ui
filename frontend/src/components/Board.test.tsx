import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import Board, { COLUMN_CAP, REVEAL_PAGE, ROW_BUDGET } from "./Board";
import type { CardActions } from "./Card";
import type { TaskResponse } from "../types";

const actions: CardActions = {
  onToggleSession: vi.fn(),
  onForceStop: vi.fn(),
  onJump: vi.fn(),
  onSessionTab: vi.fn().mockResolvedValue(true),
  onFlag: vi.fn(),
  onMenu: vi.fn(),
  onAssign: vi.fn(),
  onAssigneeFilter: vi.fn(),
  onDetail: vi.fn(),
  onBlocker: vi.fn(),
  onSetMode: vi.fn(),
};

// makeCards builds `n` task cards that all land in the Todo column, so a single
// column carries the whole row set and the cap is observable in one place.
function makeCards(n: number): TaskResponse[] {
  return Array.from({ length: n }, (_, i) => ({
    id: `t-${i}`,
    title: `Task ${i}`,
    status: "next",
    phase: "todo",
    vault: "private-personal",
    obsidian_url: "",
    blocked_by: [],
    blocked: false,
    blockers: [],
    upcoming: false,
    recently_completed: false,
    goals: [],
    flag: false,
    priority: 2,
    open_questions: [],
  })) as unknown as TaskResponse[];
}

function renderBoard(cards: TaskResponse[]) {
  return render(
    <Board
      kind="task"
      cards={cards}
      sort="default"
      actions={actions}
      now={new Date("2026-12-11T12:00:00Z")}
      metadataOpen={new Set()}
      activeAssignees={[]}
      onDropPhase={vi.fn()}
    />,
  );
}

function renderedCards(container: HTMLElement) {
  return container.querySelectorAll(".task-card").length;
}

describe("Board row bound", () => {
  it("renders every card and no reveal control at or below the row budget", () => {
    const cards = makeCards(ROW_BUDGET);
    const { container } = renderBoard(cards);
    expect(renderedCards(container)).toBe(ROW_BUDGET);
    expect(container.querySelector("[data-column-more]")).toBeNull();
  });

  it("caps a column above the row budget and reports the hidden count", () => {
    const cards = makeCards(ROW_BUDGET + 100);
    const { container } = renderBoard(cards);
    expect(renderedCards(container)).toBe(COLUMN_CAP);
    const more = container.querySelector("[data-column-more]") as HTMLElement;
    expect(more).not.toBeNull();
    expect(more.dataset.hiddenCount).toBe(String(ROW_BUDGET + 100 - COLUMN_CAP));
  });

  it("reveals a page per activation and reaches every row", () => {
    const total = ROW_BUDGET + 100;
    const cards = makeCards(total);
    const { container } = renderBoard(cards);

    let rendered = renderedCards(container);
    let guard = 0;
    while (container.querySelector("[data-column-more]")) {
      const before = rendered;
      const hiddenBefore = Number(
        (container.querySelector("[data-column-more]") as HTMLElement).dataset.hiddenCount,
      );
      fireEvent.click(container.querySelector("[data-column-more]") as HTMLElement);
      rendered = renderedCards(container);
      const more = container.querySelector("[data-column-more]") as HTMLElement | null;
      const hiddenAfter = more ? Number(more.dataset.hiddenCount) : 0;
      // Each activation advances by exactly one page (or the remainder), and
      // the hidden count falls by the same amount.
      expect(rendered - before).toBe(Math.min(REVEAL_PAGE, hiddenBefore));
      expect(hiddenBefore - hiddenAfter).toBe(rendered - before);
      guard += 1;
      if (guard > 20) throw new Error("reveal never reached the terminal state");
    }
    // Terminal state: every matched row is rendered.
    expect(rendered).toBe(total);
    expect(screen.queryByText(/hidden/)).toBeNull();
  });
});
