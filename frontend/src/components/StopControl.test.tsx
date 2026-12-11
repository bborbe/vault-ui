import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { StopResponse } from "../api";
import StopControl, { refusalLabel, refusalToken, resetStopResults } from "./StopControl";

function answer(result: string, detail = ""): StopResponse {
  return { vault: "v", kind: "task", name: "T", session_id: "s1", result, detail, steps: [] };
}

describe("StopControl", () => {
  it("shows Stop while the session is live", () => {
    render(<StopControl onStop={vi.fn()} />);
    expect(screen.getByRole("button", { name: /Stop/ })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Close" })).toBeNull();
  });

  it("disappears once the session is closed", async () => {
    const onStop = vi.fn().mockResolvedValue(answer("closed"));
    const { container } = render(<StopControl onStop={onStop} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await waitFor(() => expect(container.textContent).toBe(""));
    expect(onStop).toHaveBeenCalledTimes(1);
  });

  it("disappears when there was no live session (stopped)", async () => {
    const { container } = render(<StopControl onStop={vi.fn().mockResolvedValue(answer("stopped"))} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await waitFor(() => expect(container.textContent).toBe(""));
  });

  it("shows the refusal token in words and a Close button that asks again", async () => {
    const onStop = vi
      .fn()
      .mockResolvedValueOnce(answer("refused:dirty-worktree", "3 files modified"))
      .mockResolvedValueOnce(answer("closed"));
    const { container } = render(<StopControl onStop={onStop} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));

    await screen.findByText(/worktree has uncommitted changes/);
    expect(screen.getByText(/⏹ not closed:/)).toBeTruthy();
    expect(screen.queryByText(/⏹ stopped/)).toBeNull();
    expect(screen.queryByRole("button", { name: /^⏹ Stop$/ })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await waitFor(() => expect(container.textContent).toBe(""));
    expect(onStop).toHaveBeenCalledTimes(2);
  });

  it("keeps a refusal when the card remounts after the board refresh", async () => {
    resetStopResults();
    const onStop = vi.fn().mockResolvedValue(answer("refused:gate-held", "unanswered review"));
    const first = render(<StopControl stopKey="v|goal|G" onStop={onStop} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await screen.findByText(/a gate is held/);
    first.unmount();

    render(<StopControl stopKey="v|goal|G" onStop={onStop} />);
    expect(screen.getByText(/⏹ not closed: a gate is held/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Close" })).toBeTruthy();
    expect(onStop).toHaveBeenCalledTimes(1);
  });

  it("shows a fresh Stop for a closed row that goes live again", async () => {
    resetStopResults();
    const onStop = vi.fn().mockResolvedValue(answer("closed"));
    const first = render(<StopControl stopKey="v|task|T" onStop={onStop} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await waitFor(() => expect(first.container.textContent).toBe(""));
    first.unmount();

    render(<StopControl stopKey="v|task|T" onStop={onStop} />);
    expect(screen.getByRole("button", { name: /^⏹ Stop$/ })).toBeTruthy();
  });

  it("shows a disabled Stopping… button while pending and ignores a second click", async () => {
    let resolve: (value: StopResponse) => void = () => {};
    const onStop = vi.fn().mockReturnValue(
      new Promise<StopResponse>((r) => {
        resolve = r;
      }),
    );
    const { container } = render(<StopControl onStop={onStop} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));

    const busy = await screen.findByRole("button", { name: "Stopping…" });
    expect((busy as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(busy);
    fireEvent.click(busy);
    expect(onStop).toHaveBeenCalledTimes(1);

    resolve(answer("closed"));
    await waitFor(() => expect(container.textContent).toBe(""));
  });

  it("disables Close while a retry is pending", async () => {
    let resolve: (value: StopResponse) => void = () => {};
    const onStop = vi
      .fn()
      .mockResolvedValueOnce(answer("refused:busy-target"))
      .mockReturnValueOnce(
        new Promise<StopResponse>((r) => {
          resolve = r;
        }),
      );
    const { container } = render(<StopControl onStop={onStop} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Close" }));

    const busy = await screen.findByRole("button", { name: "Stopping…" });
    expect((busy as HTMLButtonElement).disabled).toBe(true);
    expect(screen.queryByRole("button", { name: "Close" })).toBeNull();
    fireEvent.click(busy);
    expect(onStop).toHaveBeenCalledTimes(2);

    resolve(answer("closed"));
    await waitFor(() => expect(container.textContent).toBe(""));
  });

  it("keeps the refusal state and offers Close again when the call fails", async () => {
    const onStop = vi.fn().mockRejectedValue(new Error("claude-wrapper unreachable"));
    render(<StopControl onStop={onStop} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await screen.findByText(/claude-wrapper unreachable/);
    expect(screen.getByRole("button", { name: "Close" })).toBeTruthy();
  });
});

describe("StopControl on a flagged card", () => {
  it("carries the reopen warning as the Stop button's tooltip, not as a visible line", () => {
    render(<StopControl stopKey="v|task|T" flagged onStop={vi.fn()} />);
    const stop = screen.getByRole("button", { name: /^⏹ Stop$/ });
    expect(stop.getAttribute("title")).toBe("Stop reopens this flagged row on the next tick");
    expect(screen.queryByText(/Stop reopens this flagged row/)).toBeNull();
  });

  it("keeps the plain tooltip on an unflagged card", () => {
    render(<StopControl stopKey="v|task|T" onStop={vi.fn()} />);
    const stop = screen.getByRole("button", { name: /^⏹ Stop$/ });
    expect(stop.getAttribute("title")).toBe("Stop this session and close it");
  });
});

describe("refusal helpers", () => {
  it("extracts the token only from a refusal", () => {
    expect(refusalToken("refused:held-session")).toBe("held-session");
    expect(refusalToken("closed")).toBeNull();
  });

  it("falls back to a spaced token for an unknown refusal", () => {
    expect(refusalLabel("new-thing")).toBe("new thing");
  });
});

describe("StopControl on a stopped page", () => {
  it("shows ⏹ stopped and Close with no answer of its own, as after a reload", () => {
    resetStopResults();
    render(<StopControl stopKey="v|task|T" stopped onStop={vi.fn()} />);
    expect(screen.getByText("⏹ stopped")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Close" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^⏹ Stop$/ })).toBeNull();
  });

  it("asks the idempotent Stop again on Close and disappears once closed", async () => {
    resetStopResults();
    const onStop = vi.fn().mockResolvedValue(answer("closed"));
    const { container } = render(<StopControl stopKey="v|task|T" stopped onStop={onStop} />);
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await waitFor(() => expect(container.textContent).toBe(""));
    expect(onStop).toHaveBeenCalledTimes(1);
  });

  it("shows a refused Close in words rather than the bare stopped chip", async () => {
    resetStopResults();
    const onStop = vi.fn().mockResolvedValue(answer("refused:gate-held", "unanswered review"));
    render(<StopControl stopKey="v|task|T" stopped onStop={onStop} />);
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await screen.findByText(/⏹ not closed: a gate is held/);
    expect(screen.queryByText("⏹ stopped")).toBeNull();
  });

  it("shows the plain Stop when the page is not stopped", () => {
    resetStopResults();
    render(<StopControl stopKey="v|task|T" stopped={false} onStop={vi.fn()} />);
    expect(screen.getByRole("button", { name: /^⏹ Stop$/ })).toBeTruthy();
    expect(screen.queryByText("⏹ stopped")).toBeNull();
  });
});
