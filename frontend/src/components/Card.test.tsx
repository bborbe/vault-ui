import { fireEvent, render } from "@testing-library/react";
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

function renderCard(card: TaskResponse, props: Record<string, unknown> = {}) {
  return render(
    <Card
      kind="task"
      card={card}
      actions={actions}
      now={new Date()}
      starting={new Set()}
      activeAssignees={[]}
      {...props}
    />,
  );
}

const sessionID = "11111111-1111-1111-1111-111111111111";

describe("Card operational status", () => {
  it("renders Ready with Start for a card with no session", () => {
    const { container } = renderCard(makeCard());
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("ready");
    expect(status?.textContent).toBe("Ready");
    const toggle = container.querySelector(".session-toggle") as HTMLButtonElement;
    expect(toggle.textContent).toContain("Start");
    expect(toggle.getAttribute("aria-pressed")).toBe("false");
  });

  it("renders Inactive with Resume only for an explicit quiet session", () => {
    const { container } = renderCard(makeCard({ claude_session_id: sessionID, session_state: "quiet" }));
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("idle");
    expect(status?.textContent).toContain("Inactive");
    const toggle = container.querySelector(".session-toggle") as HTMLButtonElement;
    expect(toggle.textContent).toContain("Resume");
    expect(toggle.getAttribute("aria-pressed")).toBe("false");
  });

  it("does not offer Resume for a non-quiet inactive session", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "indeterminate" }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("unknown");
    expect(status?.textContent).toBe("Session unknown");
    expect(container.querySelector(".session-toggle")).toBeNull();
    expect(container.querySelector(".status-action-btn")?.textContent).toBe("Inspect");
  });

  it("renders Live with Take over for a live session", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "live", jump_pane: "pane-1" }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("live");
    expect(status?.textContent).toContain("Live");
    expect(container.querySelector(".take-over-btn")?.textContent).toBe("Take over");
    expect(container.querySelector(".jump-btn")).not.toBeNull();
  });

  it("renders Waiting for event for a held card and Resume only when quiet", () => {
    const quiet = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "quiet",
        hold_reason: { reason: "parked", label: "parked", summary: "parked on an event" },
      }),
    );
    const status = quiet.container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("waiting");
    expect(status?.textContent).toContain("Waiting for event");
    expect(quiet.container.querySelector(".session-toggle")?.textContent).toContain("Resume");

    const nonQuiet = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "indeterminate",
        hold_reason: { reason: "parked", label: "parked", summary: "parked on an event" },
      }),
    );
    expect(nonQuiet.container.querySelector(".session-toggle")).toBeNull();
  });

  it("renders Needs your input with Review for a waiting-on-operator verdict", () => {
    const { container } = renderCard(
      makeCard({ flagged_state: { state: "waiting-on-operator", known: true } }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("needs-input");
    expect(status?.textContent).toBe("◆ Needs your input");
    expect(container.querySelector(".status-action-btn")?.textContent).toBe("Review");
  });

  it("renders Broken with Inspect for a broken verdict", () => {
    const { container } = renderCard(makeCard({ flagged_state: { state: "broken", known: true } }));
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("broken");
    expect(status?.textContent).toBe("Broken · session failed");
    expect(container.querySelector(".status-action-btn")?.textContent).toBe("Inspect");
  });

  it("renders Transcript missing with no primary action", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "transcript_missing" }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("transcript-missing");
    expect(status?.textContent).toBe("Transcript missing");
    expect(container.querySelector(".session-toggle")).toBeNull();
    expect(container.querySelector(".status-action-btn")).toBeNull();
  });

  it("renders Blocked with the blocker link and no primary action", () => {
    const { container } = renderCard(makeCard({ blockers: ["API migration"] }));
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("blocked");
    expect(container.querySelector(".card-exception")?.textContent).toContain("Blocked by API migration");
    expect(container.querySelector(".session-toggle")).toBeNull();
  });

  it("renders the mismatch in words without hover for requested-run-not-live", () => {
    const { container } = renderCard(
      makeCard({ running: true, running_set: true, session_state: "none" }),
    );
    const exception = container.querySelector(".card-exception-mismatch");
    expect(exception?.textContent).toBe("Should be running · not live");
    expect(container.querySelector(".session-toggle")?.getAttribute("aria-pressed")).toBe("true");
  });

  it("renders the stop-requested mismatch with Live and Manage", () => {
    const { container } = renderCard(
      makeCard({ running: false, running_set: true, session_state: "live" }),
    );
    expect(container.querySelector(".card-exception-mismatch")?.textContent).toBe(
      "Stop requested · session still live",
    );
    expect(container.querySelector("[data-operational-status]")?.getAttribute("data-status-key")).toBe("live");
    expect(container.querySelector(".take-over-btn")?.textContent).toBe("Manage");
  });

  it("renders Starting with no primary action while a launch is in flight", () => {
    const { container } = renderCard(
      makeCard({ claude_session_started: "2026-12-21T10:00:00Z" }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("starting");
    expect(status?.textContent).toContain("Starting");
    expect(container.querySelector(".session-toggle")).toBeNull();
  });

  it("renders Done on a terminal card", () => {
    const { container } = renderCard(
      makeCard({ status: "completed", running: true, running_set: true, session_state: "live" }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("done");
    expect(container.querySelector(".session-toggle")).toBeNull();
    expect(container.querySelector(".take-over-btn")).toBeNull();
  });

  it("replaces the raw badge cluster: none of the old selectors render", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "quiet", running: true, running_set: true }),
    );
    for (const sel of [
      ".wanted-state",
      ".session-state",
      ".pending-marker",
      ".live-badge",
      ".starting-badge",
      ".activity-age",
    ]) {
      expect(container.querySelector(sel), sel).toBeNull();
    }
    const statusRow = container.querySelector(".card-status-row")?.textContent ?? "";
    for (const token of ["quiet", "pending", "running", "not set", "none"]) {
      expect(statusRow).not.toContain(token);
    }
  });
});

describe("Card diagnostic popover", () => {
  it("opens on the status click and shows the six labelled rows", () => {
    const { container } = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "quiet",
        running: true,
        running_set: true,
        mode: "headless",
        activity_date: "2026-12-21T10:00:00Z",
        hold_reason: { reason: "parked", label: "parked", summary: "parked on an event" },
      }),
    );
    expect(container.querySelector(".operational-popover")).toBeNull();
    fireEvent.click(container.querySelector("[data-operational-status]") as HTMLElement);
    const popover = container.querySelector(".operational-popover");
    expect(popover).not.toBeNull();
    const labels = Array.from(popover!.querySelectorAll(".operational-popover-label")).map((el) => el.textContent);
    expect(labels).toEqual(["Requested", "Observed", "Last activity", "Mode", "Wait reason", "Transcript"]);
    const text = popover!.textContent ?? "";
    expect(text).toContain("running");
    expect(text).toContain("quiet");
    expect(text).toContain("headless");
    expect(text).toContain("parked on an event");
    expect(text).toContain("present");
  });
});

describe("Card anatomy and progressive disclosure", () => {
  it("renders the four regions in order: title, context, exception, status", () => {
    const { container } = renderCard(makeCard({ blockers: ["API migration"] }));
    const card = container.querySelector(".task-card") as HTMLElement;
    const order = Array.from(card.children).map((el) => el.className);
    expect(order[0]).toContain("card-title-region");
    expect(order[1]).toContain("card-context");
    expect(order[2]).toContain("card-exception");
    expect(order[3]).toContain("card-status-row");
  });

  it("moves the Obsidian arrow into the title actions", () => {
    const { container } = renderCard(
      makeCard({ obsidian_url: "obsidian://open?vault=private-personal&file=x.md" }),
    );
    expect(container.querySelector(".card-title-region .obsidian-handoff")).not.toBeNull();
    expect(container.querySelector(".card-context .obsidian-handoff")).toBeNull();
  });

  it("hides low-value metadata by default and reveals it with Show metadata", () => {
    const { container } = renderCard(
      makeCard({ flag: false, assignee: "bborbe", mode: "headless", running: false, running_set: true }),
      { currentUser: "bborbe" },
    );
    const text = container.textContent ?? "";
    expect(text).not.toContain("not set");
    expect(text).not.toContain("none");
    expect(text).not.toContain("headless");
    expect(container.querySelector(".assignee-badge")).toBeNull();
    expect(container.querySelector(".flag-btn.flagged")).toBeNull();
    expect(container.querySelector(".metadata-extra")).toBeNull();

    fireEvent.click(container.querySelector(".metadata-toggle") as HTMLElement);
    const revealed = container.querySelector(".metadata-extra")?.textContent ?? "";
    expect(revealed).toContain("headless");
    expect(revealed).toContain("stopped");
    expect(revealed).toContain("bborbe");
    expect(revealed).toContain("unflagged");
  });

  it("keeps the non-default mode and assignee visible without the toggle", () => {
    const { container } = renderCard(
      makeCard({ assignee: "someone-else", mode: "interactive" }),
      { currentUser: "bborbe" },
    );
    expect(container.querySelector(".assignee-badge")?.textContent).toContain("someone-else");
    expect(container.querySelector(".mode-badge")?.textContent).toContain("interactive");
  });
});

describe("Card semantic classes and controls", () => {
  it("emphasises P1 only and keeps P2 neutral", () => {
    const p1 = renderCard(makeCard({ priority: 1 }));
    expect(p1.container.querySelector(".priority-chip")?.className).toContain("priority-p1");
    const p2 = renderCard(makeCard({ priority: 2 }));
    expect(p2.container.querySelector(".priority-chip")?.className).not.toContain("priority-p1");
  });

  it("renders semantic tones per status", () => {
    const live = renderCard(makeCard({ claude_session_id: sessionID, session_state: "live" }));
    expect(live.container.querySelector("[data-operational-status]")?.getAttribute("data-tone")).toBe("live");
    const needs = renderCard(makeCard({ flagged_state: { state: "waiting-on-operator", known: true } }));
    expect(needs.container.querySelector("[data-operational-status]")?.getAttribute("data-tone")).toBe("needs");
    const wait = renderCard(
      makeCard({ hold_reason: { reason: "parked", label: "parked", summary: "parked on an event" } }),
    );
    expect(wait.container.querySelector("[data-operational-status]")?.getAttribute("data-tone")).toBe("wait");
  });

  it("calls onToggleSession from the session toggle", () => {
    const onToggleSession = vi.fn();
    const { container } = render(
      <Card
        kind="task"
        card={makeCard()}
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

describe("Card flagged-state marker", () => {
  it("renders the broken marker", () => {
    const { container } = renderCard(makeCard({ flagged_state: { state: "broken", known: true } }));
    expect(container.querySelector(".flagged-state-broken")).not.toBeNull();
    expect(container.querySelector(".flagged-state-label")?.textContent).toBe("broken");
  });

  it("renders no marker for a running state", () => {
    const { container } = renderCard(makeCard({ flagged_state: { state: "running", known: true } }));
    expect(container.querySelector(".flagged-state")).toBeNull();
  });

  it("renders no marker on an unflagged card", () => {
    const { container } = renderCard(
      makeCard({ flag: false, flagged_state: { state: "broken", known: true } }),
    );
    expect(container.querySelector(".flagged-state")).toBeNull();
  });
});

describe("Card priority chip", () => {
  it("renders no chip when priority is zero", () => {
    const { container } = renderCard(makeCard({ priority: 0 }));
    expect(container.querySelector(".priority-chip")).toBeNull();
  });

  it("renders the chip when priority is set", () => {
    const { container } = renderCard(makeCard({ priority: 2 }));
    expect(container.querySelector(".priority-chip")?.textContent).toBe("P2");
  });
});
