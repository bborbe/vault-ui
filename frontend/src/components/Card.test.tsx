import { fireEvent, render, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import Card, { type CardActions } from "./Card";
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

  it("renders Ready for a no session state with no session id", () => {
    const { container } = renderCard(makeCard({ session_state: "no session" }));
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("ready");
    expect(status?.textContent).toBe("Ready");
    const toggle = container.querySelector(".session-toggle") as HTMLButtonElement;
    expect(toggle.textContent).toContain("Start");
  });

  it("renders Closing as a live session with Stop, Jump and the live tooltip, no Start", () => {
    const { container } = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "closing",
        jump_pane: "pane-1",
        session_type: "interactive",
        mode: "headless",
      }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("closing");
    expect(status?.getAttribute("data-tone")).toBe("live");
    expect(status?.textContent).toBe("● Closing…");
    expect(status?.getAttribute("title")).toContain("Session is live");
    const toggle = container.querySelector(".session-toggle") as HTMLButtonElement;
    expect(toggle.textContent).toBe("Stop");
    expect(container.querySelector(".jump-btn")).not.toBeNull();
    expect(container.querySelector(".mode-badge")?.textContent).toBe("interactive");
    expect(container.querySelector(".mode-badge")?.classList.contains("session-type-interactive")).toBe(true);
    expect(container.querySelector(".session-toggle")?.textContent).not.toContain("Start");
  });

  it("renders Session unknown for an unknown session state", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "unknown" }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("unknown");
    expect(status?.textContent).toBe("Session unknown");
  });

  it("renders Starting for the wrapper starting state", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "starting" }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("starting");
    expect(status?.textContent).toContain("Starting");
  });

  it("renders Live with Jump for a live session", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "live", jump_pane: "pane-1" }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("live");
    expect(status?.textContent).toContain("Live");
    expect(container.querySelector(".jump-btn")).not.toBeNull();
  });

  it("renders Waiting for event for a held card", () => {
    const { container } = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "no session",
        hold_reason: { reason: "parked", label: "parked", summary: "parked on an event" },
      }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("waiting");
    expect(status?.textContent).toContain("Waiting for event");
  });

  it("renders Needs your input for a waiting-on-operator verdict", () => {
    const { container } = renderCard(
      makeCard({ flagged_state: { state: "waiting-on-operator", known: true } }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("needs-input");
    expect(status?.textContent).toBe("◆ Needs your input");
  });

  it("renders Broken for a broken verdict", () => {
    const { container } = renderCard(makeCard({ flagged_state: { state: "broken", known: true } }));
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("broken");
    expect(status?.textContent).toBe("Broken · session failed");
  });

  it("renders Blocked with the blocker link", () => {
    const { container } = renderCard(makeCard({ blockers: ["API migration"] }));
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("blocked");
    expect(container.querySelector(".card-exception")?.textContent).toContain("Blocked by API migration");
  });

  it("renders the mismatch in words without hover for requested-run-not-live", () => {
    const { container } = renderCard(
      makeCard({ running: true, running_set: true, session_state: "no session" }),
    );
    const exception = container.querySelector(".card-exception-mismatch");
    expect(exception?.textContent).toBe("Should be running · not live");
    expect(container.querySelector(".session-toggle")?.getAttribute("aria-pressed")).toBe("true");
  });

  it("renders the stop-requested mismatch with Live", () => {
    const { container } = renderCard(
      makeCard({ running: false, running_set: true, session_state: "live" }),
    );
    expect(container.querySelector(".card-exception-mismatch")?.textContent).toBe(
      "Stop requested · session still live",
    );
    expect(container.querySelector("[data-operational-status]")?.getAttribute("data-status-key")).toBe("live");
  });

  it("renders Starting while a launch is in flight", () => {
    const { container } = renderCard(
      makeCard({ session_state: "starting", claude_session_started: "2026-12-21T10:00:00Z" }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("starting");
    expect(status?.textContent).toContain("Starting");
  });

  it("renders Done on a terminal card", () => {
    const { container } = renderCard(
      makeCard({ status: "completed", running: true, running_set: true, session_state: "live" }),
    );
    const status = container.querySelector("[data-operational-status]");
    expect(status?.getAttribute("data-status-key")).toBe("done");
    expect(container.querySelector(".session-toggle")).toBeNull();
  });

  it("replaces the raw badge cluster: none of the old selectors render", () => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "no session", running: true, running_set: true }),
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
    for (const token of ["closing", "pending", "running", "not set", "none"]) {
      expect(statusRow).not.toContain(token);
    }
  });
});

describe("Card diagnostic popover", () => {
  it("opens on the status click and shows the labelled rows", () => {
    const { container } = renderCard(
      makeCard({
        claude_session_id: sessionID,
        session_state: "closing",
        running: true,
        running_set: true,
        mode: "headless",
        activity_date: "2026-12-21T10:00:00Z",
        hold_reason: { reason: "parked", label: "parked", summary: "parked on an event" },
      }),
    );
    expect(document.querySelector(".operational-popover")).toBeNull();
    fireEvent.click(container.querySelector("[data-operational-status]") as HTMLElement);
    const popover = document.querySelector(".operational-popover");
    expect(popover).not.toBeNull();
    const labels = Array.from(popover!.querySelectorAll(".operational-popover-label")).map((el) => el.textContent);
    expect(labels).toEqual(["Requested", "Observed", "Last activity", "Mode", "Wait reason", "Transcript", "Session host"]);
    const text = popover!.textContent ?? "";
    expect(text).toContain("running");
    expect(text).toContain("closing");
    expect(text).toContain("headless");
    expect(text).toContain("parked on an event");
    expect(text).toContain("present");
  });
});

describe("Card session host", () => {
  const details = (overrides: Record<string, unknown>) => {
    const { container } = renderCard(makeCard(overrides));
    const status = container.querySelector("[data-operational-status]") as HTMLElement;
    fireEvent.click(status);
    const rows = Array.from(document.querySelectorAll(".operational-popover-row"));
    const row = rows.find((el) => el.querySelector(".operational-popover-label")?.textContent === "Session host");
    return { title: status.getAttribute("title"), row: row?.querySelector(".operational-popover-value")?.textContent };
  };

  it("names the host that created the session", () => {
    const { title, row } = details({ claude_session_id: sessionID, claude_session_host: "k8s/nukedev" });
    expect(title).toBe("Session details · session host: k8s/nukedev");
    expect(row).toBe("k8s/nukedev");
  });

  it("names the host on a live session too", () => {
    const { title } = details({ claude_session_id: sessionID, claude_session_host: "burn", session_state: "live" });
    expect(title).toContain("Session is live");
    expect(title).toContain("session host: burn");
  });

  it("says the host is unknown when the page names none", () => {
    const { title, row } = details({ claude_session_id: sessionID });
    expect(title).toBe("Session details · session host: unknown");
    expect(row).toBe("unknown");
  });

  it("names no host on a card without a session", () => {
    const { title, row } = details({});
    expect(title).toBe("Session details");
    expect(row).toBe("—");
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

  it("hides low-value metadata by default and reveals it when asked", () => {
    const { container } = renderCard(
      makeCard({ flag: false, assignee: "bborbe", running: false, running_set: true }),
    );
    const text = container.textContent ?? "";
    expect(text).not.toContain("not set");
    expect(text).not.toContain("none");
    expect(container.querySelector(".flag-btn.flagged")).toBeNull();
    expect(container.querySelector(".metadata-extra")).toBeNull();
    // The assignee is ordinary metadata and stays visible; only the low-value
    // values (inactive stopped, unflagged) wait for the toggle.
    expect(container.querySelector(".assignee-badge")?.textContent).toContain("bborbe");

    const open = renderCard(
      makeCard({ flag: false, assignee: "bborbe", running: false, running_set: true }),
      { showMetadata: true },
    );
    const revealed = open.container.querySelector(".metadata-extra")?.textContent ?? "";
    expect(revealed).toContain("stopped");
    expect(revealed).toContain("bborbe");
    expect(revealed).toContain("unflagged");
  });

  it.each([
    ["headless with no pane", { session_type: "headless" }, "headless", "session-type-headless"],
    ["interactive in a tab", { session_type: "interactive", jump_pane: "7" }, "interactive", "session-type-interactive"],
    ["interactive with no tab", { session_type: "interactive" }, "interactive · no tab", "session-type-interactive"],
    ["interactive, told by its pane alone", { jump_pane: "7" }, "interactive", "session-type-interactive"],
  ])("shows what a live session really is, not the page's mode: %s", (_name, fields, text, cls) => {
    for (const mode of ["headless", "interactive", undefined]) {
      const { container, unmount } = renderCard(makeCard({ session_state: "live", mode, ...fields }));
      const badge = container.querySelector(".mode-badge");
      expect(badge?.textContent).toBe(text);
      expect(badge?.classList.contains(cls)).toBe(true);
      expect(container.querySelector(".jump-btn") !== null).toBe("jump_pane" in fields);
      unmount();
    }
  });

  it("shows the page's mode while no session is live", () => {
    for (const mode of ["headless", "interactive"]) {
      const { container, unmount } = renderCard(makeCard({ mode, session_type: "interactive" }));
      expect(container.querySelector(".mode-badge")?.textContent).toBe(mode);
      expect(container.querySelector(".mode-badge.session-type")).toBeNull();
      unmount();
    }
    expect(renderCard(makeCard()).container.querySelector(".mode-badge")).toBeNull();
  });

  it("keeps the assignee and the mode visible without the toggle", () => {
    const { container } = renderCard(
      makeCard({ assignee: "someone-else", mode: "interactive" }),
    );
    expect(container.querySelector(".assignee-badge")?.textContent).toContain("someone-else");
    expect(container.querySelector(".mode-badge")?.textContent).toContain("interactive");
  });
});

describe("Card flag and session button", () => {
  const show = (kind: "task" | "goal" | "topic", fields: Record<string, unknown>) => {
    const onToggleSession = vi.fn();
    const card = makeCard({ running: false, running_set: true, ...fields });
    const { container } = renderCard(card, { kind, actions: { ...actions, onToggleSession } });
    return { button: container.querySelector(".session-toggle") as HTMLButtonElement, onToggleSession, card };
  };

  for (const kind of ["task", "goal", "topic"] as const) {
    it(`offers Unflag and stop on an operator-flagged ${kind}, whatever the page says`, () => {
      for (const flag_set_by of ["operator", "legacy"]) {
        const { button, onToggleSession, card } = show(kind, { flag_set_by });
        expect(button.textContent).toBe("Unflag and stop");
        expect(button.getAttribute("data-running")).toBe("running");
        expect(button.getAttribute("aria-pressed")).toBe("true");
        button.click();
        expect(onToggleSession).toHaveBeenCalledWith(kind, card, false);
      }
    });

    it(`keeps Start and Stop on an agent-flagged ${kind}`, () => {
      for (const flag_set_by of ["agent", ""]) {
        const stopped = show(kind, { flag_set_by }).button;
        expect(stopped.textContent).toBe("Start");
        expect(stopped.getAttribute("data-running")).toBe("stopped");
        expect(show(kind, { flag_set_by, running: true }).button.textContent).toBe("Stop");
      }
    });
  }
});

describe("Card dates, flag and hold", () => {
  const now = new Date("2026-12-21T12:00:00Z");
  const show = (fields: Record<string, unknown>) =>
    renderCard(makeCard({ flag: false, ...fields }), { now }).container;

  it.each([
    ["planned", { planned_date: "2026-12-21" }, "Planned today", "date-chip-plan"],
    ["due", { due_date: "2026-12-21" }, "Due today", "date-chip-due"],
    ["overdue", { due_date: "2026-12-19" }, "Overdue 2 days", "date-chip-over"],
    ["due later", { due_date: "2026-12-24" }, "Due Thu 24 Dec", "date-chip-other"],
  ])("writes the date, with and without a flag: %s", (_name, fields, text, cls) => {
    for (const flag of [false, true]) {
      const card = show({ ...fields, flag });
      const chip = card.querySelector(".date-chip");
      expect(chip?.textContent).toBe(text);
      expect(chip?.classList.contains(cls)).toBe(true);
      expect(card.querySelector(".task-card")?.classList.contains("flagged")).toBe(flag);
      expect(card.querySelector(".flag-btn")?.classList.contains("flagged")).toBe(flag);
    }
  });

  it.each([
    ["overdue", { due_date: "2026-12-19", planned_date: "2026-12-21" }, "urgency-overdue"],
    ["due today", { due_date: "2026-12-21", planned_date: "2026-12-21" }, "urgency-today"],
    ["planned today", { planned_date: "2026-12-21" }, "urgency-scheduled"],
    ["planned before", { planned_date: "2026-12-15" }, "urgency-scheduled"],
    ["planned later", { planned_date: "2026-12-23" }, null],
  ])("gives the card the one edge of its most urgent date: %s", (_name, fields, cls) => {
    const card = show(fields).querySelector(".task-card") as HTMLElement;
    expect([...card.classList].filter((name) => name.startsWith("urgency-"))).toEqual(cls ? [cls] : []);
  });

  it("marks hold with its badge, flagged or not", () => {
    for (const flag of [false, true]) {
      const card = show({ status: "hold", flag });
      expect(card.querySelector(".on-hold .hold-badge")?.textContent).toBe("HOLD");
      expect(card.querySelector(".flag-btn")?.classList.contains("flagged")).toBe(flag);
    }
  });

  it("writes no date on a finished card", () => {
    expect(show({ due_date: "2026-12-21", status: "completed" }).querySelector(".date-chip")).toBeNull();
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

describe("Card jump on a live session", () => {
  it.each([
    ["blocked", { blockers: ["API migration"] }],
    ["needs-input", { flagged_state: { state: "waiting-on-operator", known: true } }],
    ["broken", { flagged_state: { state: "broken", known: true } }],
    ["stop requested", { running: false, running_set: true }],
  ])("stays Live with Jump whatever else the row carries: %s", (_name, overrides) => {
    const { container } = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "live", jump_pane: "pane-1", ...overrides }),
    );
    expect(container.querySelector("[data-operational-status]")?.getAttribute("data-status-key")).toBe("live");
    expect(container.querySelector(".jump-btn")).not.toBeNull();
  });
});

describe("Card hold row", () => {
  it("suppresses a not-absent hold while the session is live or closing", () => {
    for (const session_state of ["live", "closing"]) {
      const { container, unmount } = renderCard(
        makeCard({
          flag: true,
          session_state,
          hold_reason: { reason: "not-absent", label: "session present", summary: "session present" },
        }),
      );
      expect(container.querySelector(".card-exception-hold")).toBeNull();
      unmount();
    }
  });

  it("falls back to the label and links the pull request", () => {
    const { container } = renderCard(
      makeCard({
        hold_reason: { reason: "pr", label: "waits on a PR", pr_url: "https://github.com/o/r/pull/1", until: "2026-12-22" },
      }),
    );
    const row = container.querySelector(".card-exception-hold");
    expect(row?.textContent).toContain("waits on a PR");
    expect(row?.getAttribute("title")).toContain("until 2026-12-22");
    expect(row?.querySelector("a")?.getAttribute("href")).toBe("https://github.com/o/r/pull/1");
  });

  it("renders no link for a non-http pull request url", () => {
    const { container } = renderCard(
      makeCard({ hold_reason: { reason: "pr", label: "waits", pr_url: "javascript:alert(1)" } }),
    );
    expect(container.querySelector(".card-exception-hold a")).toBeNull();
  });
});

describe("Card session safety controls", () => {
  const states: [string, Record<string, unknown>][] = [
    ["no session", {}],
    ["live", { claude_session_id: sessionID, session_state: "live" }],
    ["no session bound", { claude_session_id: sessionID, session_state: "no session" }],
    ["closing", { claude_session_id: sessionID, session_state: "closing" }],
    ["unknown", { claude_session_id: sessionID, session_state: "unknown" }],
    ["starting state", { claude_session_id: sessionID, session_state: "starting" }],
    ["starting", { session_state: "starting", claude_session_started: "2026-12-21T10:00:00Z" }],
    ["blocked", { blockers: ["API migration"] }],
    ["broken", { flagged_state: { state: "broken", known: true } }],
    ["needs input", { flagged_state: { state: "waiting-on-operator", known: true } }],
    ["waiting", { hold_reason: { reason: "parked", label: "parked", summary: "x" } }],
  ];
  const wanted: [string, Record<string, unknown>, string, string][] = [
    ["unset", {}, "Start", "unset"],
    ["stopped", { running: false, running_set: true }, "Start", "stopped"],
    ["running", { running: true, running_set: true }, "Stop", "running"],
  ];

  it.each(
    states.flatMap(([state, fields]) =>
      wanted.map(([name, page, label, key]) => {
        if (key === "stopped" && (state === "live" || state === "closing")) {
          return [state, fields, name, page, "Force stop", key] as const;
        }
        const stops = label === "Stop" || state === "live" || state === "closing" || state === "starting" || state === "starting state";
        return [state, fields, name, page, stops ? "Stop" : "Start", key] as const;
      }),
    ),
  )(
    "has the one session button, Stop whenever a session runs, Force stop once a stop was requested: %s, %s wanted %s",
    (_state, fields, _wanted, page, label, key) => {
      const onToggleSession = vi.fn();
      const onForceStop = vi.fn();
      const { container } = renderCard(makeCard({ ...fields, ...page }), {
        actions: { ...actions, onToggleSession, onForceStop },
      });
      const buttons = container.querySelectorAll(".card-status-actions button");
      expect(buttons).toHaveLength(1);
      const toggle = buttons[0] as HTMLButtonElement;
      expect(toggle.textContent).toBe(label);
      expect(toggle.disabled).toBe(false);
      expect(toggle.getAttribute("data-running")).toBe(key);
      toggle.click();
      expect(toggle.getAttribute("aria-pressed")).toBe(String(label !== "Start"));
      if (label === "Force stop") {
        expect(onForceStop).toHaveBeenCalledTimes(1);
        expect(onToggleSession).not.toHaveBeenCalled();
        return;
      }
      expect(onForceStop).not.toHaveBeenCalled();
      expect(onToggleSession).toHaveBeenCalledTimes(1);
      expect(onToggleSession.mock.calls[0][2]).toBe(label === "Start");
    },
  );

  it.each(["task", "goal", "topic"] as const)("offers Force stop on a %s, and not for a double-click", (kind) => {
    const onForceStop = vi.fn();
    const card = makeCard({ session_state: "live", running: false, running_set: true });
    const { container } = renderCard(card, { kind, actions: { ...actions, onForceStop } });
    const button = container.querySelector(".session-toggle") as HTMLButtonElement;
    expect(button.textContent).toBe("Force stop");
    fireEvent.click(button, { detail: 2 });
    expect(onForceStop).not.toHaveBeenCalled();
    fireEvent.click(button, { detail: 1 });
    expect(onForceStop).toHaveBeenCalledWith(kind, card);
  });

  it("blocks the repeats of a held Enter on Force stop, not a single press", () => {
    const { container } = renderCard(makeCard({ session_state: "live", running: false, running_set: true }));
    const button = container.querySelector(".session-toggle") as HTMLButtonElement;
    // fireEvent returns false when the handler prevented the default click.
    expect(fireEvent.keyDown(button, { key: "Enter", repeat: true })).toBe(false);
    expect(fireEvent.keyDown(button, { key: "Enter" })).toBe(true);
  });

  it("keeps Stop while the guarded stop has no answer yet", () => {
    const card = makeCard({ session_state: "live", running: false, running_set: true });
    const { container } = renderCard(card, { stopping: true });
    expect(container.querySelector(".session-toggle")?.textContent).toBe("Stop");
  });

  it("opens the status details on a click and never takes over", () => {
    const onSetMode = vi.fn();
    const { container } = renderCard(
      makeCard({ session_state: "live", running: true, running_set: true, mode: "headless" }),
      { actions: { ...actions, onSetMode } },
    );
    fireEvent.click(container.querySelector("[data-operational-status]") as HTMLElement);
    expect(document.querySelectorAll(".operational-popover")).toHaveLength(1);
    expect(onSetMode).not.toHaveBeenCalled();
  });

  it("switches the wanted mode from the mode control", () => {
    const onSetMode = vi.fn();
    const { container } = renderCard(
      makeCard({ session_state: "live", running: true, running_set: true, mode: "headless" }),
      { actions: { ...actions, onSetMode } },
    );
    fireEvent.click(container.querySelector(".mode-control") as HTMLElement);
    expect(onSetMode).toHaveBeenCalledTimes(1);
    expect(onSetMode.mock.calls[0][2]).toBe("interactive");
  });

  it("marks the mode pill as a control with the switch icon, unlike the role badge", () => {
    const { container } = renderCard(makeCard({ mode: "headless", role: "agent" }));
    expect(container.querySelectorAll(".mode-control .ui-icon")).toHaveLength(2);
    expect(container.querySelectorAll(".role-badge .ui-icon")).toHaveLength(0);
  });

  const switching = { session_state: "live", running: true, running_set: true };
  it.each([
    ["headless", "interactive"],
    ["interactive", "headless"],
  ])("shows the pending switch while a live %s session is wanted %s", (session_type, mode) => {
    const { container } = renderCard(makeCard({ ...switching, session_type, mode }));
    expect(container.querySelector(".card-exception-switching")?.textContent).toBe(`switching to ${mode}…`);
  });

  it.each([
    ["the modes match", { ...switching, session_type: "headless", mode: "headless" }],
    ["no session runs", { ...switching, session_state: "no session", session_type: null, mode: "interactive" }],
    ["the session is closing", { ...switching, session_state: "closing", session_type: "headless", mode: "interactive" }],
    ["the row should not run", { ...switching, running: false, session_type: "headless", mode: "interactive" }],
    ["the page names no mode", { ...switching, session_type: "headless", mode: "" }],
    ["the session's type is unknown", { ...switching, session_type: null, mode: "interactive" }],
  ])("shows no pending switch when %s", (_, fields) => {
    const { container } = renderCard(makeCard(fields));
    expect(container.querySelector(".card-exception-switching")).toBeNull();
  });

  it("names the blocker and the mismatch on a live card", () => {
    const { container } = renderCard(
      makeCard({ session_state: "live", running: false, running_set: true, blockers: ["API migration"] }),
    );
    expect(container.querySelector(".card-exception-blocked")?.textContent).toContain("Blocked by API migration");
    expect(container.querySelector(".card-exception-mismatch")?.textContent).toBe("Stop requested · session still live");
  });

  it("offers jump only for a live session with a pane and calls onJump", () => {
    const onJump = vi.fn();
    const live = render(
      <Card
        kind="task"
        card={makeCard({ claude_session_id: sessionID, session_state: "live", jump_pane: "pane-1" })}
        actions={{ ...actions, onJump }}
        now={new Date()}
        activeAssignees={[]}
      />,
    );
    const jump = live.container.querySelector(".jump-btn") as HTMLButtonElement;
    expect(jump).not.toBeNull();
    jump.click();
    expect(onJump).toHaveBeenCalledTimes(1);

    const noPane = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "live" }),
    );
    expect(noPane.container.querySelector(".jump-btn")).toBeNull();
  });

  it("offers Detach only on a dtach session with a tab, Reattach only without one", () => {
    const live = { claude_session_id: sessionID, session_state: "live" };
    const cases: [string, Record<string, unknown>, string[]][] = [
      ["tab, dtach", { session_type: "interactive", jump_pane: "7", detachable: true }, ["Jump", "Detach"]],
      ["tab, no dtach", { session_type: "interactive", jump_pane: "7" }, ["Jump"]],
      ["no tab", { session_type: "interactive", detachable: true }, ["Reattach"]],
      ["no tab, no dtach", { session_type: "interactive" }, []],
      ["headless", { session_type: "headless" }, []],
    ];
    for (const [name, fields, want] of cases) {
      const { container, unmount } = renderCard(makeCard({ ...live, ...fields }));
      const got = [...container.querySelectorAll(".jump-btn, .session-tab-btn")].map((b) => b.textContent);
      expect(got, name).toEqual(want);
      unmount();
    }
    const done = renderCard(makeCard({ ...live, status: "completed", session_type: "interactive", detachable: true }));
    expect(done.container.querySelector(".session-tab-btn")).toBeNull();
    done.unmount();
    const idle = renderCard(makeCard({ session_state: "no session", detachable: true }));
    expect(idle.container.querySelector(".jump-btn, .session-tab-btn")).toBeNull();
  });

  it("holds the button after a click until the row changes, and frees it on a failure", async () => {
    const fields = { claude_session_id: sessionID, session_state: "live", session_type: "interactive", detachable: true };
    const onSessionTab = vi.fn().mockResolvedValue(true);
    const view = (jumpPane?: string) => (
      <Card kind="task" card={makeCard({ ...fields, jump_pane: jumpPane })} actions={{ ...actions, onSessionTab }}
        now={new Date()} activeAssignees={[]} />
    );
    const { rerender, container } = render(view("7"));
    const button = () => container.querySelector(".session-tab-btn") as HTMLButtonElement;
    fireEvent.click(button());
    fireEvent.click(button());
    await waitFor(() => expect(button().disabled).toBe(true));
    expect(onSessionTab).toHaveBeenCalledTimes(1);
    expect(onSessionTab.mock.calls[0][2]).toBe("detach");
    rerender(view());
    await waitFor(() => expect(button().disabled).toBe(false));
    expect(button().textContent).toBe("Reattach");

    onSessionTab.mockResolvedValue(false);
    fireEvent.click(button());
    await waitFor(() => expect(onSessionTab).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(button().disabled).toBe(false));
  });

  it("renders no session control on a terminal card", () => {
    const { container } = renderCard(
      makeCard({ status: "completed", running: true, running_set: true, session_state: "live" }),
    );
    expect(container.querySelector(".session-toggle")).toBeNull();
    expect(container.querySelector(".jump-btn")).toBeNull();
  });
});

describe("Card flagged-state marker variants", () => {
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

  it("renders no marker for an excluded state", () => {
    const { container } = renderCard(makeCard({ flagged_state: { state: "excluded", known: true } }));
    expect(container.querySelector(".flagged-state")).toBeNull();
  });

  it("renders state unknown when the wrapper did not answer", () => {
    const { container } = renderCard(makeCard({ flagged_state: { state: "unknown", known: false } }));
    expect(container.querySelector(".flagged-state-unknown")).not.toBeNull();
    expect(container.querySelector(".flagged-state-label")?.textContent).toBe("state unknown");
  });

  it("uses a distinct glyph for each non-running state", () => {
    const glyphs = ["broken", "waiting", "waiting-on-operator", "unknown"].map((state) => {
      const { container, unmount } = renderCard(
        makeCard({ flagged_state: { state, known: state !== "unknown" } }),
      );
      const glyph = container.querySelector(".flagged-state-glyph")?.textContent ?? "";
      unmount();
      return glyph;
    });
    expect(new Set(glyphs).size).toBe(glyphs.length);
  });
});

describe("Card icon family and controls", () => {
  it("draws every control glyph as an inline SVG and renders no emoji glyph", () => {
    const ready = renderCard(makeCard({ assignee: "bborbe", mode: "interactive", role: "human" }));
    for (const sel of [".session-toggle", ".flag-btn", ".assignee-badge"]) {
      expect(ready.container.querySelector(`${sel} svg.ui-icon`), sel).not.toBeNull();
    }
    expect(ready.container.querySelector(".session-toggle svg")?.getAttribute("stroke-width")).toBe("1.6");

    const live = renderCard(
      makeCard({ claude_session_id: sessionID, session_state: "live", jump_pane: "pane-1" }),
    );
    expect(live.container.querySelector(".jump-btn svg.ui-icon")).not.toBeNull();
    // No emoji glyph remains in the card's controls, role badge or context.
    const emoji = /[\u{1F300}-\u{1FAFF}\u{2600}-\u{26FF}\u{2700}-\u{27BF}]/u;
    for (const container of [ready.container, live.container]) {
      const controls = container.querySelector(".card-status-actions")?.textContent ?? "";
      const context = container.querySelector(".card-context")?.textContent ?? "";
      expect(emoji.test(controls), controls).toBe(false);
      expect(emoji.test(context), context).toBe(false);
    }
    expect(ready.container.querySelector(".role-badge")?.textContent).toBe("human");
  });
});

describe("Card diagnostic popover placement", () => {
  const rect = (top: number, bottom: number) =>
    ({ top, bottom, left: 40, right: 140, width: 100, height: bottom - top, x: 40, y: top }) as DOMRect;
  const open = () => {
    const { container } = renderCard(makeCard());
    const status = container.querySelector("[data-operational-status]") as HTMLElement;
    const measure = vi.spyOn(status, "getBoundingClientRect");
    return { status, measure };
  };
  const popover = () => document.querySelector(".operational-popover") as HTMLElement | null;

  it("opens below, and above when only that side has room", () => {
    const { status, measure } = open();
    measure.mockReturnValue(rect(100, 120));
    fireEvent.click(status);
    expect(popover()?.style.top).toBe("126px");
    fireEvent.click(status);
    measure.mockReturnValue(rect(window.innerHeight - 40, window.innerHeight - 20));
    fireEvent.click(status);
    expect(popover()?.style.top).toBe("");
    expect(popover()?.style.bottom).toBe("46px");
  });

  it("follows its button on scroll and closes once the button is out of view", () => {
    const { status, measure } = open();
    measure.mockReturnValue(rect(100, 120));
    fireEvent.click(status);
    measure.mockReturnValue(rect(60, 80));
    fireEvent.scroll(window);
    expect(popover()?.style.top).toBe("86px");
    measure.mockReturnValue(rect(-60, -40));
    fireEvent.scroll(window);
    expect(popover()).toBeNull();
  });

  it("stays open while its own content is scrolled", () => {
    const { status, measure } = open();
    measure.mockReturnValue(rect(100, 120));
    fireEvent.click(status);
    const box = popover() as HTMLElement;
    vi.spyOn(box, "getBoundingClientRect").mockReturnValue(rect(126, 300));
    fireEvent.scroll(box);
    expect(popover()).not.toBeNull();
  });

  it("closes when another card's status is pressed", () => {
    const first = open();
    const second = open();
    fireEvent.click(first.status);
    fireEvent.mouseDown(second.status);
    fireEvent.click(second.status);
    expect(document.querySelectorAll(".operational-popover")).toHaveLength(1);
    expect(first.status.getAttribute("aria-expanded")).toBe("false");
  });
});

describe("Card diagnostic popover dismissal", () => {
  it("closes on Escape and an outside press, and follows its button on scroll", () => {
    const { container } = renderCard(makeCard());
    const status = container.querySelector("[data-operational-status]") as HTMLElement;
    const open = () => fireEvent.click(status);

    open();
    expect(document.querySelector(".operational-popover")).not.toBeNull();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(document.querySelector(".operational-popover")).toBeNull();

    open();
    expect(document.querySelector(".operational-popover")).not.toBeNull();
    fireEvent.mouseDown(document.body);
    expect(document.querySelector(".operational-popover")).toBeNull();

    // A scroll that keeps the button visible (here: the window, whose viewport
    // still contains it) repositions the popover instead of closing it — the
    // scroll that brings a clicked card into view must not dismiss it.
    open();
    expect(document.querySelector(".operational-popover")).not.toBeNull();
    fireEvent.scroll(window);
    expect(document.querySelector(".operational-popover")).not.toBeNull();
    fireEvent.keyDown(document, { key: "Escape" });
  });
});
