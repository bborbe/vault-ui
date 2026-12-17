import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { StopResponse } from "../api";
import StopControl, { refusalLabel, refusalToken, resetStopResults } from "./StopControl";

function answer(result: string, detail = ""): StopResponse {
  return { vault: "v", kind: "task", name: "T", session_id: "s1", result, detail, steps: [] };
}

describe("StopControl", () => {
  it("shows Stop while the session is live", () => {
    render(<StopControl onStop={vi.fn()} onForceStop={vi.fn()} />);
    expect(screen.getByRole("button", { name: /Stop/ })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Force Close" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Close" })).toBeNull();
  });

  it("disappears once the session is closed", async () => {
    const onStop = vi.fn().mockResolvedValue(answer("closed"));
    const { container } = render(<StopControl onStop={onStop} onForceStop={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await waitFor(() => expect(container.textContent).toBe(""));
    expect(onStop).toHaveBeenCalledTimes(1);
  });

  it("disappears when there was no live session (stopped)", async () => {
    const { container } = render(
      <StopControl onStop={vi.fn().mockResolvedValue(answer("stopped"))} onForceStop={vi.fn()} />,
    );
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await waitFor(() => expect(container.textContent).toBe(""));
  });

  it("becomes Force Close while the graceful stop is in flight and kills on the second press", async () => {
    let resolveStop: (value: StopResponse) => void = () => {};
    const onStop = vi.fn().mockReturnValue(
      new Promise<StopResponse>((r) => {
        resolveStop = r;
      }),
    );
    const onForceStop = vi.fn().mockResolvedValue(answer("closed"));
    const { container } = render(
      <StopControl onStop={onStop} onForceStop={onForceStop} />,
    );
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));

    const force = await screen.findByRole("button", { name: "Force Close" });
    expect((force as HTMLButtonElement).disabled).toBe(false);
    expect(screen.getByText("⏹ closing…")).toBeTruthy();

    fireEvent.click(force);
    await waitFor(() => expect(container.textContent).toBe(""));
    expect(onStop).toHaveBeenCalledTimes(1);
    expect(onForceStop).toHaveBeenCalledTimes(1);

    // The late graceful answer must not resurrect the control.
    resolveStop(answer("refused:busy-target", "session is busy"));
  });

  it("shows the refusal token in words and Force Close, which kills without a retry", async () => {
    const onStop = vi
      .fn()
      .mockResolvedValueOnce(answer("refused:dirty-worktree", "3 files modified"));
    const onForceStop = vi.fn().mockResolvedValueOnce(answer("closed"));
    const { container } = render(
      <StopControl onStop={onStop} onForceStop={onForceStop} />,
    );
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));

    await screen.findByText(/worktree has uncommitted changes/);
    expect(screen.getByText(/⏹ not closed:/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^⏹ Stop$/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Close" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Force Close" }));
    await waitFor(() => expect(container.textContent).toBe(""));
    expect(onStop).toHaveBeenCalledTimes(1);
    expect(onForceStop).toHaveBeenCalledTimes(1);
  });

  it("shows a force refusal in words and keeps Force Close for another try", async () => {
    const onStop = vi.fn().mockResolvedValue(answer("refused:busy-target"));
    const onForceStop = vi
      .fn()
      .mockResolvedValueOnce(answer("refused:identity-unproven", "pid cannot be proven"))
      .mockResolvedValueOnce(answer("closed"));
    const { container } = render(
      <StopControl onStop={onStop} onForceStop={onForceStop} />,
    );
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Force Close" }));

    await screen.findByText(/session identity could not be proven/);
    fireEvent.click(screen.getByRole("button", { name: "Force Close" }));
    await waitFor(() => expect(container.textContent).toBe(""));
    expect(onForceStop).toHaveBeenCalledTimes(2);
  });

  it("keeps a refusal when the card remounts after the board refresh", async () => {
    resetStopResults();
    const onStop = vi.fn().mockResolvedValue(answer("refused:gate-held", "unanswered review"));
    const first = render(<StopControl stopKey="v|goal|G" onStop={onStop} onForceStop={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await screen.findByText(/a gate is held/);
    first.unmount();

    render(<StopControl stopKey="v|goal|G" onStop={onStop} onForceStop={vi.fn()} />);
    expect(screen.getByText(/⏹ not closed: a gate is held/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Force Close" })).toBeTruthy();
    expect(onStop).toHaveBeenCalledTimes(1);
  });

  it("shows a fresh Stop for a closed row that goes live again", async () => {
    resetStopResults();
    const onStop = vi.fn().mockResolvedValue(answer("closed"));
    const first = render(<StopControl stopKey="v|task|T" onStop={onStop} onForceStop={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await waitFor(() => expect(first.container.textContent).toBe(""));
    first.unmount();

    render(<StopControl stopKey="v|task|T" onStop={onStop} onForceStop={vi.fn()} />);
    expect(screen.getByRole("button", { name: /^⏹ Stop$/ })).toBeTruthy();
  });

  it("ignores a second Stop click while the graceful stop is pending", async () => {
    let resolve: (value: StopResponse) => void = () => {};
    const onStop = vi.fn().mockReturnValue(
      new Promise<StopResponse>((r) => {
        resolve = r;
      }),
    );
    const { container } = render(<StopControl onStop={onStop} onForceStop={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));

    await screen.findByRole("button", { name: "Force Close" });
    expect(screen.queryByRole("button", { name: /^⏹ Stop$/ })).toBeNull();
    expect(onStop).toHaveBeenCalledTimes(1);

    resolve(answer("closed"));
    await waitFor(() => expect(container.textContent).toBe(""));
  });

  it("disables Force Close while the force call is pending", async () => {
    let resolveForce: (value: StopResponse) => void = () => {};
    const onForceStop = vi.fn().mockReturnValue(
      new Promise<StopResponse>((r) => {
        resolveForce = r;
      }),
    );
    const { container } = render(
      <StopControl
        onStop={vi.fn().mockResolvedValue(answer("refused:busy-target"))}
        onForceStop={onForceStop}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Force Close" }));

    const forcing = await screen.findByRole("button", { name: "Force Closing…" });
    expect((forcing as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(forcing);
    expect(onForceStop).toHaveBeenCalledTimes(1);

    resolveForce(answer("closed"));
    await waitFor(() => expect(container.textContent).toBe(""));
  });

  it("keeps the refusal state and offers Force Close when the graceful call fails", async () => {
    const onStop = vi.fn().mockRejectedValue(new Error("claude-wrapper unreachable"));
    render(<StopControl onStop={onStop} onForceStop={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await screen.findByText(/claude-wrapper unreachable/);
    expect(screen.getByRole("button", { name: "Force Close" })).toBeTruthy();
  });
});

describe("StopControl on a flagged card", () => {
  it("carries the reopen warning as the Stop button's tooltip, not as a visible line", () => {
    render(<StopControl stopKey="v|task|T" flagged onStop={vi.fn()} onForceStop={vi.fn()} />);
    const stop = screen.getByRole("button", { name: /^⏹ Stop$/ });
    expect(stop.getAttribute("title")).toBe("Stop reopens this flagged row on the next tick");
    expect(screen.queryByText(/Stop reopens this flagged row/)).toBeNull();
  });

  it("keeps the plain tooltip on an unflagged card", () => {
    render(<StopControl stopKey="v|task|T" onStop={vi.fn()} onForceStop={vi.fn()} />);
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
    render(<StopControl stopKey="v|task|T" stopped onStop={vi.fn()} onForceStop={vi.fn()} />);
    expect(screen.getByText("⏹ stopped")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Close" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^⏹ Stop$/ })).toBeNull();
  });

  it("starts the two-step flow on Close and disappears once closed", async () => {
    resetStopResults();
    const onStop = vi.fn().mockResolvedValue(answer("closed"));
    const { container } = render(
      <StopControl stopKey="v|task|T" stopped onStop={onStop} onForceStop={vi.fn()} />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await waitFor(() => expect(container.textContent).toBe(""));
    expect(onStop).toHaveBeenCalledTimes(1);
  });

  it("shows a refused Close in words with Force Close rather than the bare stopped chip", async () => {
    resetStopResults();
    const onStop = vi.fn().mockResolvedValue(answer("refused:gate-held", "unanswered review"));
    render(<StopControl stopKey="v|task|T" stopped onStop={onStop} onForceStop={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await screen.findByText(/⏹ not closed: a gate is held/);
    expect(screen.getByRole("button", { name: "Force Close" })).toBeTruthy();
    expect(screen.queryByText("⏹ stopped")).toBeNull();
  });

  it("shows the plain Stop when the page is not stopped", () => {
    resetStopResults();
    render(<StopControl stopKey="v|task|T" stopped={false} onStop={vi.fn()} onForceStop={vi.fn()} />);
    expect(screen.getByRole("button", { name: /^⏹ Stop$/ })).toBeTruthy();
    expect(screen.queryByText("⏹ stopped")).toBeNull();
  });
});
