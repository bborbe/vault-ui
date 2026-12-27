import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import Menu from "./Menu";

const labels = (kind: "task" | "goal" | "topic", fields: Record<string, unknown>) => {
  const card = { id: "t", title: "t", status: "in_progress", ...fields } as never;
  const anchor = document.createElement("button");
  const { unmount } = render(<Menu state={{ kind, card, anchor }} onSelect={vi.fn()} onClose={vi.fn()} />);
  const found = screen.getAllByRole("menuitem").map((item) => item.textContent);
  unmount();
  return found;
};

describe("Menu entries", () => {
  it.each(["live", "closing", "no session", "unknown"])("holds the lifecycle entries and the metadata switch, whatever the session: %s", (session_state) => {
    const expected = ["Complete Task", "Defer Task", "Abort Task", "Hold Task"];
    if (session_state === "live" || session_state === "closing") expected.push("Force Close Session…");
    expected.push("Show Metadata");
    expect(labels("task", { session_state })).toEqual(expected);
    expect(labels("task", { session_state, claude_session_id: "s" })[0]).toBe("Clear Session");
    expect(labels("goal", { session_state, claude_session_id: "s" })[0]).toBe("Reset Session");
    expect(labels("topic", { session_state, status: "hold" })).toContain("Resume Topic");
  });

  it("marks Force Close Session… as the destructive menu entry on a live or closing session", () => {
    for (const session_state of ["live", "closing"]) {
      const card = { id: "t", title: "t", status: "in_progress", session_state } as never;
      const anchor = document.createElement("button");
      const { unmount } = render(
        <Menu state={{ kind: "task", card, anchor }} onSelect={vi.fn()} onClose={vi.fn()} />,
      );
      expect(screen.getByText("Force Close Session…")).toHaveClass("danger");
      unmount();
    }
  });
});

describe("Menu mode switch", () => {
  const switches = (kind: "task" | "goal" | "topic", fields: Record<string, unknown>) =>
    labels(kind, fields).filter((label) => label?.startsWith("Switch to"));

  it.each(["task", "goal", "topic"] as const)("offers the other mode on a %s card", (kind) => {
    expect(switches(kind, { mode: "headless" })).toEqual(["Switch to interactive"]);
    expect(switches(kind, { mode: "interactive" })).toEqual(["Switch to headless"]);
  });

  it("follows the running session, not the page's mode", () => {
    const live = { session_state: "live", session_type: "headless", mode: "interactive" };
    expect(switches("task", live)).toEqual(["Switch to interactive"]);
  });

  it("offers no switch on a card without a mode", () => {
    expect(switches("task", {})).toEqual([]);
  });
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
    expect(onSelect).toHaveBeenCalledWith("defer_task");
    await new Promise((resolve) => window.setTimeout(resolve, 5));
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalled();
    expect(anchor).toHaveFocus();
    anchor.remove();
  });
});
