import { render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import Card, { type CardActions } from "./Card";
import type { TaskResponse } from "../types";

const actions: CardActions = {
  onRun: vi.fn(),
  onStartNew: vi.fn(),
  onJump: vi.fn(),
  onFlag: vi.fn(),
  onMenu: vi.fn(),
  onAssign: vi.fn(),
  onAssigneeFilter: vi.fn(),
  onDetail: vi.fn(),
  onBlocker: vi.fn(),
  onTakeOver: vi.fn(),
  onStop: vi.fn(),
  onForceStop: vi.fn(),
};

function makeCard(overrides: Record<string, unknown> = {}): TaskResponse {
  return {
    id: "t-1",
    title: "Test task",
    status: "in_progress",
    vault: "private-personal",
    obsidian_url: "",
    blocked_by: [],
    blocked: false,
    blockers: [],
    upcoming: false,
    recently_completed: false,
    goals: [],
    flag: true,
    priority: 1,
    open_questions: [],
    ...overrides,
  } as unknown as TaskResponse;
}

function renderCard(card: TaskResponse) {
  return render(
    <Card
      kind="task"
      card={card}
      actions={actions}
      now={new Date()}
      starting={new Set()}
      activeAssignees={[]}
    />,
  );
}

describe("Card flagged-state marker", () => {
  it("renders the broken marker", () => {
    const { container } = renderCard(makeCard({ flagged_state: { state: "broken", known: true } }));
    expect(container.querySelector(".flagged-state-broken")).not.toBeNull();
    expect(container.querySelector(".flagged-state-label")?.textContent).toBe("broken");
  });

  it("renders the waiting marker", () => {
    const { container } = renderCard(makeCard({ flagged_state: { state: "waiting", known: true } }));
    expect(container.querySelector(".flagged-state-waiting")).not.toBeNull();
    expect(container.querySelector(".flagged-state-label")?.textContent).toBe("waiting");
  });

  it("renders the waiting-on-operator marker", () => {
    const { container } = renderCard(
      makeCard({ flagged_state: { state: "waiting-on-operator", known: true } }),
    );
    expect(container.querySelector(".flagged-state-waiting-on-operator")).not.toBeNull();
    expect(container.querySelector(".flagged-state-label")?.textContent).toBe("waiting on you");
  });

  it("renders no marker for a running state", () => {
    const { container } = renderCard(makeCard({ flagged_state: { state: "running", known: true } }));
    expect(container.querySelector(".flagged-state")).toBeNull();
    expect(container.querySelector('[class*="flagged-state-"]')).toBeNull();
  });

  it("renders no marker for an excluded state", () => {
    const { container } = renderCard(
      makeCard({ flagged_state: { state: "excluded", known: false } }),
    );
    expect(container.querySelector(".flagged-state")).toBeNull();
    expect(container.querySelector('[class*="flagged-state-"]')).toBeNull();
  });

  it("renders no marker on an unflagged card", () => {
    const { container } = renderCard(
      makeCard({ flag: false, flagged_state: { state: "broken", known: true } }),
    );
    expect(container.querySelector(".flagged-state")).toBeNull();
    expect(container.querySelector('[class*="flagged-state-"]')).toBeNull();
  });

  it("renders state unknown when the wrapper did not answer", () => {
    const { container } = renderCard(makeCard({ flagged_state: { state: "", known: false } }));
    expect(container.querySelector(".flagged-state-unknown")).not.toBeNull();
    expect(container.querySelector(".flagged-state-label")?.textContent).toBe("state unknown");
  });

  it("uses a distinct glyph for each non-running state", () => {
    const glyphs = ["broken", "waiting", "waiting-on-operator"].map((state) => {
      const { container } = renderCard(makeCard({ flagged_state: { state, known: true } }));
      return container.querySelector(".flagged-state-glyph")?.textContent ?? "";
    });
    expect(new Set(glyphs).size).toBe(3);
  });

  it("derives the class only from the flagged state", () => {
    const variants: Record<string, unknown>[] = [
      { status: "in_progress", session_state: "live", blockers: ["Other"] },
      { status: "hold", blockers: [] },
      { status: "next", session_state: undefined, blockers: ["Other"] },
    ];
    for (const variant of variants) {
      const { container } = renderCard(
        makeCard({ flagged_state: { state: "broken", known: true }, ...variant }),
      );
      expect(container.querySelector(".flagged-state-broken")).not.toBeNull();
    }
  });
});

describe("Card priority chip", () => {
  it("renders no chip when priority is zero for task, goal and topic cards", () => {
    for (const kind of ["task", "goal", "topic"] as const) {
      const { container } = render(
        <Card
          kind={kind}
          card={makeCard({ priority: 0 })}
          actions={actions}
          now={new Date()}
          starting={new Set()}
          activeAssignees={[]}
        />,
      );
      expect(container.querySelector(".priority-chip")).toBeNull();
    }
  });

  it("renders the chip when priority is set", () => {
    const { container } = renderCard(makeCard({ priority: 2 }));
    expect(container.querySelector(".priority-chip")?.textContent).toBe("P2");
  });
});

describe("Card session control", () => {
  const sessionID = "11111111-1111-1111-1111-111111111111";

  it("enables Resume only on an explicit quiet classification", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "quiet" }),
    );
    const button = container.querySelector(".resume-btn") as HTMLButtonElement | null;
    expect(button).not.toBeNull();
    expect(button?.disabled).toBe(false);
    expect(button?.className).not.toContain("indeterminate");
  });

  it("disables Resume on indeterminate", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "indeterminate" }),
    );
    const button = container.querySelector(".resume-btn") as HTMLButtonElement | null;
    expect(button).not.toBeNull();
    expect(button?.disabled).toBe(true);
    expect(button?.className).toContain("indeterminate");
  });

  it("disables Resume when the session state is missing", () => {
    const { container } = renderCard(makeCard({ claude_session_id: sessionID }));
    const button = container.querySelector(".resume-btn") as HTMLButtonElement | null;
    expect(button).not.toBeNull();
    expect(button?.disabled).toBe(true);
  });

  it("disables Resume on a state it does not recognise", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "something_new" }),
    );
    const button = container.querySelector(".resume-btn") as HTMLButtonElement | null;
    expect(button).not.toBeNull();
    expect(button?.disabled).toBe(true);
    expect(button?.className).toContain("indeterminate");
  });

  it("renders the missing-transcript control with Start new on transcript_missing", () => {
    const { container } = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "transcript_missing",
        session_reason: "transcript_missing",
      }),
    );
    expect(container.querySelector(".transcript-missing")?.textContent).toContain("transcript missing");
    const button = container.querySelector(".transcript-missing .start-btn") as HTMLButtonElement | null;
    expect(button).not.toBeNull();
    expect(button?.textContent).toContain("Start new");
    expect(button?.disabled).toBe(false);
    expect(container.querySelector(".resume-btn")).toBeNull();
  });

  it("shows the specific reason on a disabled Resume", () => {
    const { container } = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "indeterminate",
        session_reason: "pod",
      }),
    );
    const button = container.querySelector(".resume-btn") as HTMLButtonElement | null;
    expect(button).not.toBeNull();
    expect(button?.disabled).toBe(true);
    expect(button?.title).toContain("pod");
  });
});
