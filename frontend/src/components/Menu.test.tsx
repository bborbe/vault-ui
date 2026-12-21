import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import Menu, { sessionItems } from "./Menu";

const items = (fields: Record<string, unknown>) =>
  sessionItems({ id: "t", title: "t", status: "in_progress", ...fields } as never).map((item) => item.action);

describe("sessionItems", () => {
  it.each([
    ["live", { session_state: "live", jump_pane: "1" }, ["take_over", "jump", "stop_session", "force_close"]],
    ["live without a pane", { session_state: "live" }, ["take_over", "stop_session", "force_close"]],
    ["quiet", { claude_session_id: "s", session_state: "quiet" }, ["start_session"]],
    ["quiet, wanted", { claude_session_id: "s", session_state: "quiet", running: true }, ["start_session", "stop_session"]],
    ["no session", {}, ["start_session"]],
    ["unproven session", { claude_session_id: "s", session_state: "indeterminate" }, []],
    ["missing transcript", { claude_session_id: "s", session_state: "transcript_missing" }, []],
    ["launch in flight", { claude_session_started: "2026-12-21T10:00:00Z" }, ["take_over"]],
    ["finished", { status: "completed", session_state: "quiet" }, []],
    ["finished but live", { status: "completed", session_state: "live" }, ["stop_session", "force_close"]],
  ])("offers the right controls: %s", (_name, fields, expected) => {
    expect(items(fields)).toEqual(expected);
  });

  it.each([
    ["blocked", { blockers: ["API migration"] }],
    ["needs input", { flag: true, flagged_state: { state: "waiting-on-operator", known: true } }],
    ["broken", { flag: true, flagged_state: { state: "broken", known: true } }],
  ])("is not narrowed by a status that outranks the session: %s", (_name, fields) => {
    expect(items({ ...fields, session_state: "live" })).toContain("take_over");
    expect(items({ ...fields, claude_session_id: "s", session_state: "quiet" })).toContain("start_session");
    expect(items(fields)).toContain("start_session");
  });
});

it("offers no second start while the board's own start is in flight", () => {
  const card = { id: "t", title: "t", status: "in_progress" } as never;
  expect(sessionItems(card, true)).toEqual([]);
  expect(sessionItems({ ...(card as object), session_state: "quiet" } as never, true)).toEqual([]);
});

describe("Menu keyboard", () => {
  it("focuses the first item, moves with the arrows, selects with Enter and returns focus on Escape", async () => {
    const anchor = document.body.appendChild(document.createElement("button"));
    const onSelect = vi.fn();
    const onClose = vi.fn();
    const card = { id: "t", title: "t", status: "in_progress", session_state: "live" } as never;
    render(<Menu state={{ kind: "task", card, anchor }} onSelect={onSelect} onClose={onClose} />);
    const entries = screen.getAllByRole("menuitem");
    expect(entries[0]).toHaveFocus();
    fireEvent.keyDown(entries[0], { key: "ArrowDown" });
    expect(entries[1]).toHaveFocus();
    fireEvent.keyDown(entries[1], { key: "Enter" });
    expect(onSelect).toHaveBeenCalledWith("stop_session");
    await new Promise((resolve) => window.setTimeout(resolve, 5));
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalled();
    expect(anchor).toHaveFocus();
    anchor.remove();
  });
});
