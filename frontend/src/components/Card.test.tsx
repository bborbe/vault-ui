import { render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import Card, { type CardActions } from "./Card";
import type { TaskResponse } from "../types";

const actions: CardActions = {
  onToggleSession: vi.fn(),
  onJump: vi.fn(),
  onFlag: vi.fn(),
  onMenu: vi.fn(),
  onAssign: vi.fn(),
  onAssigneeFilter: vi.fn(),
  onDetail: vi.fn(),
  onBlocker: vi.fn(),
  onTakeOver: vi.fn(),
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

  it("renders the toggle from running and never disables it on an indeterminate session", () => {
    const { container } = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "indeterminate",
        running: true,
        running_set: true,
      }),
    );
    const button = container.querySelector(".session-toggle") as HTMLButtonElement | null;
    expect(button).not.toBeNull();
    expect(button?.disabled).toBe(false);
    expect(button?.getAttribute("aria-pressed")).toBe("true");
    expect(button?.getAttribute("data-running")).toBe("running");
    expect(button?.textContent).toContain("Stop");
  });

  it("renders Start when the page says stopped and enables the toggle", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, running: false, running_set: true }),
    );
    const button = container.querySelector(".session-toggle") as HTMLButtonElement | null;
    expect(button).not.toBeNull();
    expect(button?.disabled).toBe(false);
    expect(button?.getAttribute("aria-pressed")).toBe("false");
    expect(button?.getAttribute("data-running")).toBe("stopped");
    expect(button?.textContent).toContain("Start");
  });

  it("renders Start when the page carries no running key", () => {
    const { container } = renderCard(makeCard({ claude_session_id: sessionID }));
    const button = container.querySelector(".session-toggle") as HTMLButtonElement | null;
    expect(button).not.toBeNull();
    expect(button?.getAttribute("data-running")).toBe("unset");
    expect(button?.textContent).toContain("Start");
  });

  it("renders the liveness badge separately from the toggle", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "quiet", running: true, running_set: true }),
    );
    expect(container.querySelector(".session-toggle")).not.toBeNull();
    expect(container.querySelector(".session-state")?.getAttribute("data-session-state")).toBe("quiet");
    expect(container.querySelector(".live-badge")).toBeNull();
  });

  it("renders the live badge and jump only for a live session with a pane", () => {
    const { container } = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "live",
        jump_pane: "pane-1",
        running: true,
        running_set: true,
      }),
    );
    expect(container.querySelector(".live-badge")).not.toBeNull();
    expect(container.querySelector(".jump-btn")).not.toBeNull();
  });

  it("states transcript missing in the liveness badge", () => {
    const { container } = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "transcript_missing",
        session_reason: "transcript_missing",
      }),
    );
    expect(container.querySelector(".session-state")?.textContent).toContain("transcript missing");
    expect(container.querySelector(".session-state")?.getAttribute("data-session-state")).toBe(
      "transcript_missing",
    );
  });

  it("calls onToggleSession on click", () => {
    const onToggleSession = vi.fn();
    const { container } = render(
      <Card
        kind="task"
        card={makeCard({ running: true, running_set: true })}
        actions={{ ...actions, onToggleSession }}
        now={new Date()}
        starting={new Set()}
        activeAssignees={[]}
      />,
    );
    (container.querySelector(".session-toggle") as HTMLButtonElement).click();
    expect(onToggleSession).toHaveBeenCalledTimes(1);
  });
});

describe("Card wanted state and session state", () => {
  const running = { running: true, running_set: true };

  it("renders the wanted state, session state and no marker when running and live agree", () => {
    const { container } = renderCard(makeCard({ ...running, session_state: "live" }));
    const wanted = container.querySelector(".wanted-state");
    expect(wanted?.getAttribute("data-wanted")).toBe("running");
    expect(wanted?.textContent).toBe("running");
    const state = container.querySelector(".session-state");
    expect(state?.getAttribute("data-session-state")).toBe("live");
    expect(state?.textContent).toBe("live");
    expect(container.querySelector(".pending-marker")).toBeNull();
  });

  it("marks pending when running is true and the session is quiet", () => {
    const { container } = renderCard(makeCard({ ...running, session_state: "quiet" }));
    expect(container.querySelector(".pending-marker")).not.toBeNull();
    expect(container.querySelector(".session-state")?.getAttribute("data-session-state")).toBe("quiet");
  });

  it("marks pending when running is true and no session_state is set", () => {
    const { container } = renderCard(makeCard({ ...running }));
    expect(container.querySelector(".pending-marker")).not.toBeNull();
    expect(container.querySelector(".session-state")?.getAttribute("data-session-state")).toBe("none");
  });

  it("marks pending when running is true and the session is transcript_missing", () => {
    const { container } = renderCard(
      makeCard({ ...running, session_state: "transcript_missing" }),
    );
    expect(container.querySelector(".pending-marker")).not.toBeNull();
    const state = container.querySelector(".session-state");
    expect(state?.getAttribute("data-session-state")).toBe("transcript_missing");
    expect(state?.textContent).toBe("transcript missing");
  });

  it("marks pending when running is true and the session is indeterminate", () => {
    const { container } = renderCard(
      makeCard({ ...running, session_state: "indeterminate" }),
    );
    expect(container.querySelector(".pending-marker")).not.toBeNull();
  });

  it("marks pending when running is false and a session is live", () => {
    const { container } = renderCard(
      makeCard({ running: false, running_set: true, session_state: "live" }),
    );
    const wanted = container.querySelector(".wanted-state");
    expect(wanted?.getAttribute("data-wanted")).toBe("stopped");
    expect(wanted?.textContent).toBe("stopped");
    expect(container.querySelector(".pending-marker")?.getAttribute("title")).toBe(
      "The page says this row should stop, but a session is live",
    );
  });

  it("renders no marker when running is false and the session is quiet", () => {
    const { container } = renderCard(
      makeCard({ running: false, running_set: true, session_state: "quiet" }),
    );
    expect(container.querySelector(".pending-marker")).toBeNull();
  });

  it("renders no marker when running is false and no session_state is set", () => {
    const { container } = renderCard(makeCard({ running: false, running_set: true }));
    expect(container.querySelector(".pending-marker")).toBeNull();
  });

  it("renders not set and no marker when running_set is false", () => {
    const { container } = renderCard(
      makeCard({ running: false, running_set: false, session_state: "live" }),
    );
    const wanted = container.querySelector(".wanted-state");
    expect(wanted?.getAttribute("data-wanted")).toBe("unset");
    expect(wanted?.textContent).toBe("not set");
    expect(container.querySelector(".pending-marker")).toBeNull();
  });

  it("marks pending on a launch-marker card whose page wants running", () => {
    const { container } = renderCard(
      makeCard({
        ...running,
        claude_session_started: "2026-12-21T10:00:00Z",
      }),
    );
    expect(container.querySelector(".starting-badge")).not.toBeNull();
    expect(container.querySelector(".pending-marker")).not.toBeNull();
    expect(container.querySelector(".wanted-state")?.getAttribute("data-wanted")).toBe("running");
  });

  it("renders none of the three elements on a terminal card", () => {
    const { container } = renderCard(
      makeCard({ status: "completed", ...running, session_state: "live" }),
    );
    expect(container.querySelector(".done-chip")).not.toBeNull();
    expect(container.querySelector(".wanted-state")).toBeNull();
    expect(container.querySelector(".session-state")).toBeNull();
    expect(container.querySelector(".pending-marker")).toBeNull();
  });

  it("treats an empty session_state as none", () => {
    const { container } = renderCard(makeCard({ ...running, session_state: "" }));
    const state = container.querySelector(".session-state");
    expect(state?.getAttribute("data-session-state")).toBe("none");
    expect(state?.textContent).toBe("none");
  });
});
