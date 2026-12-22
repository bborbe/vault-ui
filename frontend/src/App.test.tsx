import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import { fetchRunning } from "./api";
import type { TaskResponse } from "./types";

const tasks = [
  {
    id: "t-1",
    title: "Migrate the board",
    status: "in_progress",
    phase: "execution",
    vault: "private-personal",
    obsidian_url: "obsidian://open?vault=private-personal&file=25%20Tasks%2FMigrate.md",
    blocked_by: [],
    blocked: false,
    blockers: [],
    upcoming: false,
    recently_completed: false,
    goals: [],
    flag: false,
    priority: 1,
    open_questions: [],
  },
] as unknown as TaskResponse[];

// routeMock answers per endpoint so a test can fail one route without failing
// the others — the shape the banner assertions need.
function routeMock(routes: Record<string, unknown>) {
  return vi.fn().mockImplementation((url: string) => {
    for (const [prefix, body] of Object.entries(routes)) {
      if (String(url).startsWith(prefix)) {
        return Promise.resolve({ ok: true, status: 200, json: async () => body });
      }
    }
    return Promise.resolve({ ok: false, status: 404, json: async () => ({}) });
  });
}

describe("App", () => {
  beforeEach(() => {
    window.history.replaceState({}, "", "/");
    window.localStorage.clear();
  });
  afterEach(() => vi.unstubAllGlobals());

  describe("with a healthy backend", () => {
    beforeEach(() => {
      vi.stubGlobal(
        "fetch",
        routeMock({
          "/api/tasks": tasks,
          "/api/source-status": { unavailable: false },
          "/api/vaults": [{ name: "private-personal", source: true }],
          "/api/assignees": { named: ["e2e"], has_unassigned: false },
        }),
      );
    });

    it("renders the tasks the API returned, not hardcoded ones", async () => {
      render(<App />);
      expect(await screen.findByRole("link", { name: /Migrate the board/ })).toBeInTheDocument();
    });

    it("links a card's title to the in-app page view, not to Obsidian", async () => {
      render(<App />);
      const link = await screen.findByRole("link", { name: /Migrate the board/ });
      expect(link).toHaveAttribute("href", "/v/private-personal/page/25%20Tasks/Migrate.md");
      expect(link.getAttribute("href")).not.toMatch(/^obsidian:/);
    });

    it("keeps both banners hidden", async () => {
      render(<App />);
      await screen.findByRole("link", { name: /Migrate the board/ });
      expect(screen.getByTestId("vault-api-unavailable")).toHaveClass("hidden");
      expect(screen.getByTestId("vault-no-source")).toHaveClass("hidden");
    });
  });

  describe("session controls on the card", () => {
    let state = "live";
    let running = false;
    let failRunning = false;
    let mode = "headless";
    let detachable = false;
    let jumpPane: string | undefined = "7";
    const row = () => [{ ...tasks[0], claude_session_id: "s-1", session_state: state, running, running_set: true, jump_pane: jumpPane, session_type: jumpPane ? undefined : "interactive", mode, detachable }];
    let calls: string[];

    beforeEach(() => {
      calls = [];
      state = "live";
      running = false;
      failRunning = false;
      mode = "headless";
      detachable = false;
      jumpPane = "7";
      vi.stubGlobal(
        "fetch",
        vi.fn().mockImplementation((url: string, init?: RequestInit) => {
          const path = String(url);
          const method = init?.method ?? "GET";
          if (method !== "GET") calls.push(`${method} ${path.split("?")[0]} ${init?.body ?? ""}`.trim());
          if (failRunning && path.includes("/running")) {
            return Promise.resolve({ ok: false, status: 502, json: async () => ({ detail: "vault-api down" }) });
          }
          let body: unknown = {};
          if (path.includes("/running")) {
            if (method === "PATCH") {
              body = JSON.parse(String(init?.body));
              running = Boolean((body as { running?: boolean }).running);
            } else {
              body = { running, running_set: true, mode };
            }
          } else if (path.includes("/mode")) {
            body = JSON.parse(String(init?.body));
            if (method === "PATCH") mode = String((body as { mode?: string }).mode ?? mode);
          }
          else if (path.includes("/reconcile")) body = { result: "noop" };
          else if (path.startsWith("/api/tasks")) body = row();
          else if (path.startsWith("/api/vaults")) body = [{ name: "private-personal", source: true }];
          else if (path.startsWith("/api/assignees")) body = { named: [], has_unassigned: false };
          return Promise.resolve({ ok: true, status: 200, json: async () => body });
        }),
      );
    });

    const openForceClose = async () => {
      render(<App />);
      fireEvent.click(await screen.findByRole("button", { name: "Card menu" }));
      const item = screen.getByText("Force Close Session…");
      expect(item).toHaveClass("danger");
      fireEvent.click(item);
      return screen.findByRole("dialog", { name: "Force Close Session" });
    };

    it("offers Force Close in the menu only on a live session", async () => {
      state = "no session";
      render(<App />);
      fireEvent.click(await screen.findByRole("button", { name: "Card menu" }));
      expect(screen.queryByText("Force Close Session…")).toBeNull();
    });

    it("does nothing until confirmed, and nothing on cancel", async () => {
      await openForceClose();
      expect(calls).toEqual([]);
      fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
      await waitFor(() => expect(screen.queryByRole("dialog", { name: "Force Close Session" })).toBeNull());
      expect(calls).toEqual([]);
    });

    it("clears running, then nudges the reconcile with now, once confirmed", async () => {
      await openForceClose();
      fireEvent.click(screen.getByRole("button", { name: "Force Close" }));
      await waitFor(() => expect(calls).toHaveLength(2));
      expect(calls[0]).toMatch(/^PATCH .*\/running .*false/);
      expect(calls[1]).toMatch(/^POST .*\/reconcile \{"now":true\}$/);
      expect(calls.some((call) => call.includes("/force-stop"))).toBe(false);
    });

    it("still sends the force nudge when the page write fails, and says the page may reopen it", async () => {
      failRunning = true;
      await openForceClose();
      fireEvent.click(screen.getByRole("button", { name: "Force Close" }));
      await waitFor(() => expect(calls.at(-1)).toMatch(/^POST .*\/reconcile \{"now":true\}$/));
      expect(await screen.findByText(/may reopen it/)).toBeInTheDocument();
    });

    it("waits for the page to show running false before nudging the reconcile", async () => {
      const events: string[] = [];
      const readURLs: string[] = [];
      let readsAfterWrite = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn().mockImplementation((url: string, init?: RequestInit) => {
          const path = String(url);
          const method = init?.method ?? "GET";
          if (method === "PATCH" && path.includes("/running")) {
            events.push("patch");
            return Promise.resolve({
              ok: true,
              status: 202,
              json: async () => ({ status: "success", task_id: "t-1", running: false, running_set: true }),
            });
          }
          if (method === "POST" && path.includes("/reconcile")) {
            events.push("reconcile");
            return Promise.resolve({ ok: true, status: 200, json: async () => ({ result: "closed" }) });
          }
          if (method === "GET" && path.includes("/running")) {
            readsAfterWrite++;
            readURLs.push(path);
            const seen = readsAfterWrite >= 3;
            events.push(seen ? "read:false" : "read:true");
            return Promise.resolve({
              ok: true,
              status: 200,
              json: async () => ({ running: !seen, running_set: true, mode }),
            });
          }
          if (path.startsWith("/api/tasks")) {
            return Promise.resolve({ ok: true, status: 200, json: async () => row() });
          }
          if (path.startsWith("/api/vaults")) {
            return Promise.resolve({ ok: true, status: 200, json: async () => [{ name: "private-personal", source: true }] });
          }
          if (path.startsWith("/api/assignees")) {
            return Promise.resolve({ ok: true, status: 200, json: async () => ({ named: [], has_unassigned: false }) });
          }
          return Promise.resolve({ ok: true, status: 200, json: async () => ({}) });
        }),
      );
      await openForceClose();
      fireEvent.click(screen.getByRole("button", { name: "Force Close" }));
      await waitFor(() => expect(events).toContain("reconcile"), { timeout: 3000 });
      expect(events[0]).toBe("patch");
      expect(events.indexOf("read:false")).toBeGreaterThan(0);
      expect(events.indexOf("reconcile")).toBeGreaterThan(events.indexOf("read:false"));
      expect(readURLs.length).toBeGreaterThan(0);
      expect(readURLs[0]).toBe("/api/tasks/Migrate/running?vault=private-personal");
      expect(await screen.findByText("Session closed")).toBeInTheDocument();
    });

    it("sends the nudge anyway and says so when the page write never lands", async () => {
      vi.useFakeTimers();
      try {
        const events: string[] = [];
        vi.stubGlobal(
          "fetch",
          vi.fn().mockImplementation((url: string, init?: RequestInit) => {
            const path = String(url);
            const method = init?.method ?? "GET";
            if (method === "PATCH" && path.includes("/running")) {
              return Promise.resolve({
                ok: true,
                status: 202,
                json: async () => ({ status: "success", task_id: "t-1", running: false, running_set: true }),
              });
            }
            if (method === "POST" && path.includes("/reconcile")) {
              events.push("reconcile");
              return Promise.resolve({ ok: true, status: 200, json: async () => ({ result: "closed" }) });
            }
            if (method === "GET" && path.includes("/running")) {
              return Promise.resolve({
                ok: true,
                status: 200,
                json: async () => ({ running: true, running_set: true, mode }),
              });
            }
            if (path.startsWith("/api/tasks")) {
              return Promise.resolve({
                ok: true,
                status: 200,
                json: async () => row().map((r) => ({ ...r, running: true })),
              });
            }
            if (path.startsWith("/api/vaults")) {
              return Promise.resolve({ ok: true, status: 200, json: async () => [{ name: "private-personal", source: true }] });
            }
            if (path.startsWith("/api/assignees")) {
              return Promise.resolve({ ok: true, status: 200, json: async () => ({ named: [], has_unassigned: false }) });
            }
            return Promise.resolve({ ok: true, status: 200, json: async () => ({}) });
          }),
        );
        render(<App />);
        await act(async () => {
          await vi.advanceTimersByTimeAsync(0);
        });
        fireEvent.click(screen.getByRole("button", { name: "Card menu" }));
        fireEvent.click(screen.getByText("Force Close Session…"));
        fireEvent.click(screen.getByRole("button", { name: "Force Close" }));
        await act(async () => {
          await vi.advanceTimersByTimeAsync(9000);
        });
        expect(events).toEqual(["reconcile"]);
        expect(screen.getByText(/did not land in time/)).toBeInTheDocument();
      } finally {
        vi.useRealTimers();
      }
    });

    it.each([
      ["live", true, "Stop", false],
      ["live", false, "Stop", false],
      ["no session", true, "Stop", false],
      ["no session", false, "Start", true],
      ["closing", false, "Stop", false],
    ])("on a %s session wanted %s, %s writes running %s and reconciles", async (session, wanted, label, next) => {
      state = session;
      running = wanted;
      render(<App />);
      fireEvent.click(await screen.findByRole("button", { name: label }));
      await waitFor(() => expect(calls).toHaveLength(2));
      expect(calls[0]).toMatch(/^PATCH .*\/running/);
      expect(calls[0]).toContain(`{"running":${next}}`);
      expect(calls[1]).toMatch(/^POST .*\/reconcile/);
    });

    it("switches the mode from the card's mode control: writes mode, then reconciles", async () => {
      state = "no session";
      render(<App />);
      fireEvent.click(await screen.findByRole("button", { name: "headless" }));
      await waitFor(() => expect(calls).toHaveLength(2));
      expect(calls[0]).toMatch(/^PATCH .*\/mode/);
      expect(calls[0]).toContain(`{"mode":"interactive"}`);
      expect(calls[1]).toMatch(/^POST .*\/reconcile/);
    });

    it("waits for the page to show the new mode before nudging the reconcile", async () => {
      state = "quiet";
      const events: string[] = [];
      let readsAfterWrite = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn().mockImplementation((url: string, init?: RequestInit) => {
          const path = String(url);
          const method = init?.method ?? "GET";
          if (method === "PATCH" && path.includes("/mode")) {
            events.push("patch");
            return Promise.resolve({
              ok: true,
              status: 202,
              json: async () => ({ status: "success", task_id: "t-1", mode: "interactive" }),
            });
          }
          if (method === "POST" && path.includes("/reconcile")) {
            events.push("reconcile");
            return Promise.resolve({ ok: true, status: 200, json: async () => ({ result: "noop" }) });
          }
          if (method === "GET" && path.includes("/running")) {
            readsAfterWrite++;
            const seen = readsAfterWrite >= 3;
            events.push(seen ? "read:interactive" : "read:headless");
            return Promise.resolve({
              ok: true,
              status: 200,
              json: async () => ({ running, running_set: true, mode: seen ? "interactive" : "headless" }),
            });
          }
          if (path.startsWith("/api/tasks")) {
            return Promise.resolve({ ok: true, status: 200, json: async () => row() });
          }
          if (path.startsWith("/api/vaults")) {
            return Promise.resolve({ ok: true, status: 200, json: async () => [{ name: "private-personal", source: true }] });
          }
          if (path.startsWith("/api/assignees")) {
            return Promise.resolve({ ok: true, status: 200, json: async () => ({ named: [], has_unassigned: false }) });
          }
          return Promise.resolve({ ok: true, status: 200, json: async () => ({}) });
        }),
      );
      render(<App />);
      fireEvent.click(await screen.findByRole("button", { name: "headless" }));
      await waitFor(() => expect(events).toContain("reconcile"), { timeout: 3000 });
      expect(events[0]).toBe("patch");
      expect(events.indexOf("read:interactive")).toBeGreaterThan(0);
      expect(events.indexOf("reconcile")).toBeGreaterThan(events.indexOf("read:interactive"));
    });

    it("waits for the page to show the new running value before nudging the reconcile", async () => {
      state = "quiet";
      const events: string[] = [];
      let readsAfterWrite = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn().mockImplementation((url: string, init?: RequestInit) => {
          const path = String(url);
          const method = init?.method ?? "GET";
          if (method === "PATCH" && path.includes("/running")) {
            events.push("patch");
            return Promise.resolve({
              ok: true,
              status: 202,
              json: async () => ({ status: "success", task_id: "t-1", running: true, running_set: true }),
            });
          }
          if (method === "POST" && path.includes("/reconcile")) {
            events.push("reconcile");
            return Promise.resolve({ ok: true, status: 200, json: async () => ({ result: "opened" }) });
          }
          if (method === "GET" && path.includes("/running")) {
            readsAfterWrite++;
            const seen = readsAfterWrite >= 3;
            events.push(seen ? "read:true" : "read:false");
            return Promise.resolve({
              ok: true,
              status: 200,
              json: async () => ({ running: seen, running_set: true, mode }),
            });
          }
          if (path.startsWith("/api/tasks")) {
            return Promise.resolve({ ok: true, status: 200, json: async () => row() });
          }
          if (path.startsWith("/api/vaults")) {
            return Promise.resolve({ ok: true, status: 200, json: async () => [{ name: "private-personal", source: true }] });
          }
          if (path.startsWith("/api/assignees")) {
            return Promise.resolve({ ok: true, status: 200, json: async () => ({ named: [], has_unassigned: false }) });
          }
          return Promise.resolve({ ok: true, status: 200, json: async () => ({}) });
        }),
      );
      render(<App />);
      fireEvent.click(await screen.findByRole("button", { name: "Start" }));
      await waitFor(() => expect(events).toContain("reconcile"), { timeout: 3000 });
      expect(events[0]).toBe("patch");
      expect(events.indexOf("read:true")).toBeGreaterThan(0);
      expect(events.indexOf("reconcile")).toBeGreaterThan(events.indexOf("read:true"));
    });

    it("opens the session details from the Live status and never takes over", async () => {
      render(<App />);
      fireEvent.click(await screen.findByTitle(/Session is live/));
      expect(document.querySelectorAll(".operational-popover")).toHaveLength(1);
      expect(calls).toEqual([]);
    });

    it("shows and hides a card's metadata from its menu, without a request", async () => {
      render(<App />);
      const pick = async (label: string) => {
        fireEvent.click(await screen.findByRole("button", { name: "Card menu" }));
        fireEvent.click(screen.getByText(label));
      };
      await pick("Show Metadata");
      expect(document.querySelector(".metadata-extra")?.textContent).toContain("requested: stopped");
      await pick("Hide Metadata");
      expect(document.querySelector(".metadata-extra")).toBeNull();
      expect(calls).toEqual([]);
    });

    it("detaches and reattaches the session of the shown page", async () => {
      detachable = true;
      const { unmount } = render(<App />);
      fireEvent.click(await screen.findByRole("button", { name: "Detach" }));
      expect(await screen.findByText("Tab closed. The session keeps running.")).toBeTruthy();
      expect(calls).toEqual([expect.stringMatching(/^POST \/api\/tasks\/[^/]+\/detach$/)]);
      unmount();

      calls = [];
      jumpPane = undefined;
      render(<App />);
      fireEvent.click(await screen.findByRole("button", { name: "Reattach" }));
      expect(await screen.findByText("The session is open in a terminal tab")).toBeTruthy();
      expect(calls).toEqual([expect.stringMatching(/^POST \/api\/tasks\/[^/]+\/attach$/)]);
    });

    it("jumps to the pane", async () => {
      render(<App />);
      fireEvent.click(await screen.findByRole("button", { name: /Jump to this session/ }));
      await waitFor(() => expect(calls).toHaveLength(1));
      expect(calls[0]).toMatch(/^POST .*\/jump/);
    });
  });

  describe("with a failing task endpoint", () => {
    beforeEach(() => {
      vi.stubGlobal(
        "fetch",
        vi.fn().mockResolvedValue({ ok: false, status: 500, json: async () => ({}) }),
      );
    });

    it("shows an error instead of a blank page when the API fails", async () => {
      render(<App />);
      expect(await screen.findByText(/Could not read the board/)).toBeInTheDocument();
    });
  });

  describe("with a failing vaults endpoint", () => {
    beforeEach(() => {
      vi.stubGlobal(
        "fetch",
        vi.fn().mockImplementation((url: string) => {
          if (String(url).startsWith("/api/vaults")) {
            return Promise.resolve({ ok: false, status: 500, json: async () => ({}) });
          }
          if (String(url).startsWith("/api/tasks")) {
            return Promise.resolve({ ok: true, status: 200, json: async () => tasks });
          }
          return Promise.resolve({ ok: true, status: 200, json: async () => ({}) });
        }),
      );
    });

    it("still loads the board when /api/vaults fails", async () => {
      render(<App />);
      // The load gate opens on the failure path, so a broken vault list cannot
      // leave the view permanently blank.
      expect(
        await screen.findByRole("link", { name: /Migrate the board/ }),
      ).toBeInTheDocument();
    });
  });

  describe("when a synchronous write is refused", () => {
    // A refusal answered on the request path carries {"detail": "..."} — the
    // body writeDetail builds (pkg/handler/api_common.go). The board must show
    // it, because the detail is what names the next action.
    function refuseWith(json: () => Promise<unknown>) {
      const routes = routeMock({
        "/api/tasks": tasks,
        "/api/source-status": { unavailable: false },
        "/api/vaults": [{ name: "private-personal", source: true }],
        "/api/assignees": { named: [], has_unassigned: false },
      });
      vi.stubGlobal(
        "fetch",
        vi.fn().mockImplementation((url: string, init?: RequestInit) => {
          if (init?.method === "PATCH") {
            return Promise.resolve({ ok: false, status: 409, json });
          }
          return routes(url);
        }),
      );
    }

    it("renders the server's detail, not only the status code", async () => {
      refuseWith(async () => ({
        detail:
          'approval_required: refusing status transition "next" -> "in_progress" while phase is "todo"',
      }));
      render(<App />);
      fireEvent.click(await screen.findByTitle(/^Flag/));
      expect(
        await screen.findByText(/approval_required: refusing status transition/),
      ).toHaveClass("toast", "error");
    });

    it("falls back to the status-code message when the body is not JSON", async () => {
      refuseWith(async () => {
        throw new SyntaxError("Unexpected token < in JSON");
      });
      render(<App />);
      fireEvent.click(await screen.findByTitle(/^Flag/));
      expect(
        await screen.findByText("PATCH /api/tasks/Migrate/flag?vault=private-personal failed: 409"),
      ).toHaveClass("toast", "error");
    });
  });

  describe("when the server refuses a queued write", () => {
    // FakeEventSource stands in for the stream jsdom lacks; the test emits
    // events by name, exactly as the server's `event:` line names them.
    class FakeEventSource {
      static current: FakeEventSource | null = null;
      private listeners = new Map<string, ((event: MessageEvent) => void)[]>();
      constructor(public url: string) {
        FakeEventSource.current = this;
      }
      addEventListener(name: string, listener: (event: MessageEvent) => void) {
        this.listeners.set(name, [...(this.listeners.get(name) ?? []), listener]);
      }
      close() {}
      emit(name: string, data = "{}") {
        act(() => {
          (this.listeners.get(name) ?? []).forEach((listener) =>
            listener(new MessageEvent(name, { data })),
          );
        });
      }
    }

    beforeEach(() => {
      FakeEventSource.current = null;
      vi.stubGlobal("EventSource", FakeEventSource);
      const routes = routeMock({
        // The file never changes: every read returns the unflagged card.
        "/api/tasks": tasks,
        "/api/source-status": { unavailable: false },
        "/api/vaults": [{ name: "private-personal", source: true }],
        "/api/assignees": { named: [], has_unassigned: false },
      });
      vi.stubGlobal(
        "fetch",
        vi.fn().mockImplementation((url: string, init?: RequestInit) => {
          if (init?.method === "PATCH") {
            return Promise.resolve({
              ok: true,
              status: 202,
              json: async () => ({ status: "success", task_id: "t-1", flag: true }),
            });
          }
          return routes(url);
        }),
      );
    });

    it("drops the pending overlay, re-reads and shows the reason", async () => {
      render(<App />);
      fireEvent.click(await screen.findByTitle(/^Flag/));
      expect(await screen.findByTitle(/^Unflag/)).toBeInTheDocument();

      // A write's own `board` wake-up must not re-read: its `row_changed` is
      // the update, and the optimistic value stays on the card meanwhile.
      const taskReads = () =>
        vi
          .mocked(fetch)
          .mock.calls.filter(
            ([url, init]) => String(url).startsWith("/api/tasks?") && init?.method !== "PATCH",
          ).length;
      const readsBefore = taskReads();
      FakeEventSource.current!.emit("board");
      await act(async () => undefined);
      expect(taskReads()).toBe(readsBefore);
      expect(screen.getByTitle(/^Unflag/)).toBeInTheDocument();

      FakeEventSource.current!.emit(
        "write_failed",
        JSON.stringify({
          type: "write_failed",
          task_id: "t-1",
          item_kind: "task",
          vault: "private-personal",
          reason: "refusing to set flag",
        }),
      );
      expect(await screen.findByTitle(/^Flag/)).toBeInTheDocument();
      expect(screen.getByText(/refusing to set flag/)).toHaveClass("toast", "error");
    });

    it("discards the 202's value when the refusal arrives before it", async () => {
      // The queue refuses the write before the browser has handled the 202,
      // so the refusal finds no pending entry yet.
      let answer202: () => void = () => undefined;
      const reads = vi.mocked(fetch).getMockImplementation()!;
      vi.mocked(fetch).mockImplementation((url, init) => {
        if (init?.method === "PATCH") {
          return new Promise((resolve) => {
            answer202 = () =>
              resolve({
                ok: true,
                status: 202,
                json: async () => ({ status: "success", task_id: "t-1", flag: true }),
              } as Response);
          });
        }
        return reads(url, init);
      });

      render(<App />);
      fireEvent.click(await screen.findByTitle(/^Flag/));
      FakeEventSource.current!.emit(
        "write_failed",
        JSON.stringify({
          type: "write_failed",
          task_id: "t-1",
          item_kind: "task",
          vault: "private-personal",
          reason: "refusing to set flag",
        }),
      );
      await act(async () => answer202());
      await act(async () => undefined);

      expect(screen.getByTitle(/^Flag/)).toBeInTheDocument();
      expect(screen.queryByTitle(/^Unflag/)).not.toBeInTheDocument();
    });

    it("skips the connect-time board wake-up", async () => {
      render(<App />);
      await screen.findByTitle(/^Flag/);
      const taskReads = () =>
        vi
          .mocked(fetch)
          .mock.calls.filter(
            ([url, init]) => String(url).startsWith("/api/tasks?") && init?.method !== "PATCH",
          ).length;
      const before = taskReads();

      // The server emits `open` then a `board` wake-up on every connect; the
      // initial load already fetched, so that first board must not re-read.
      FakeEventSource.current!.emit("open");
      FakeEventSource.current!.emit("board");
      await act(async () => undefined);
      expect(taskReads()).toBe(before);

      // A later wake-up on the same connection still re-reads.
      FakeEventSource.current!.emit("board");
      await waitFor(() => expect(taskReads()).toBeGreaterThan(before));
    });

    it("counts the write on its own 202 until its agreeing echo arrives", async () => {
      render(<App />);
      fireEvent.click(await screen.findByTitle(/^Flag/));
      expect(await screen.findByTitle(/^Unflag/)).toBeInTheDocument();
      // The 202 queues the write; the badge counts it until the file's own
      // row_changed reports the written value.
      expect(await screen.findByTestId("sync-badge")).toHaveTextContent("1");

      FakeEventSource.current!.emit(
        "row_changed",
        JSON.stringify({
          seq: 4,
          vault: "private-personal",
          kind: "task",
          id: "t-1",
          path: "25 Tasks/Migrate.md",
          deleted: false,
          item: {
            id: "t-1",
            title: "Migrate the board",
            status: "in_progress",
            phase: "execution",
            vault: "private-personal",
            flag: true,
          },
        }),
      );
      await waitFor(() => expect(screen.queryByTestId("sync-badge")).toBeNull());
    });

    // A flag write whose echo arrives after the overlay's 30 s TTL but before
    // the 60 s linger ran out.
    const lateEcho = async (flag: boolean) => {
      render(<App />);
      fireEvent.click(await screen.findByTitle(/^Flag/));
      expect(await screen.findByTestId("sync-badge")).toHaveTextContent("1");
      await act(async () => {
        await vi.advanceTimersByTimeAsync(35000);
      });
      expect(screen.getByTestId("sync-badge")).toHaveTextContent("1");
      await act(async () => {
        FakeEventSource.current!.emit(
          "row_changed",
          JSON.stringify({
            seq: 4,
            vault: "private-personal",
            kind: "task",
            id: "t-1",
            path: "25 Tasks/Migrate.md",
            deleted: false,
            item: {
              id: "t-1",
              title: "Migrate the board",
              status: "in_progress",
              phase: "execution",
              vault: "private-personal",
              flag,
            },
          }),
        );
      });
    };

    it("clears the badge when the agreeing echo arrives after the overlay expired", async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true });
      try {
        await lateEcho(true);
        expect(screen.queryByTestId("sync-badge")).toBeNull();
      } finally {
        vi.useRealTimers();
      }
    });

    it("keeps the badge on a disagreeing late echo until the linger runs out", async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true });
      try {
        await lateEcho(false);
        expect(screen.getByTestId("sync-badge")).toHaveTextContent("1");
        await act(async () => {
          await vi.advanceTimersByTimeAsync(60000);
        });
        expect(screen.queryByTestId("sync-badge")).toBeNull();
      } finally {
        vi.useRealTimers();
      }
    });

    it("sends the page's file name on the write, not its UUID", async () => {
      render(<App />);
      fireEvent.click(await screen.findByTitle(/^Flag/));
      await screen.findByTitle(/^Unflag/);

      const patch = vi.mocked(fetch).mock.calls.find(([, init]) => init?.method === "PATCH");
      // The card's obsidian_url names `25 Tasks/Migrate.md`, so the route
      // carries `Migrate` — a name vault-cli resolves with one stat, where the
      // `t-1` UUID would miss and read every file in the folder.
      expect(String(patch?.[0])).toContain("/api/tasks/Migrate/flag");
    });

    it("keeps the operator's value when a stale row_changed arrives for it", async () => {
      render(<App />);
      fireEvent.click(await screen.findByTitle(/^Flag/));
      expect(await screen.findByTitle(/^Unflag/)).toBeInTheDocument();

      const frame = (flag: boolean, seq: number) =>
        JSON.stringify({
          seq,
          vault: "private-personal",
          kind: "task",
          id: "t-1",
          path: "25 Tasks/Migrate.md",
          deleted: false,
          item: {
            id: "t-1",
            title: "Migrate the board",
            status: "in_progress",
            phase: "execution",
            vault: "private-personal",
            flag,
          },
        });

      // An echo from an earlier write: the file it read still held flag=false.
      FakeEventSource.current!.emit("row_changed", frame(false, 3));
      await act(async () => undefined);
      expect(screen.getByTitle(/^Unflag/)).toBeInTheDocument();

      // The agreeing frame ends the overlay and the server's row wins.
      FakeEventSource.current!.emit("row_changed", frame(true, 4));
      await act(async () => undefined);
      expect(screen.getByTitle(/^Unflag/)).toBeInTheDocument();
    });

    it("patches one row from a row_changed without re-reading the view", async () => {
      render(<App />);
      await screen.findByRole("link", { name: /Migrate the board/ });
      const taskReads = () =>
        vi
          .mocked(fetch)
          .mock.calls.filter(
            ([url, init]) => String(url).startsWith("/api/tasks?") && init?.method !== "PATCH",
          ).length;
      const before = taskReads();

      FakeEventSource.current!.emit(
        "row_changed",
        JSON.stringify({
          seq: 2,
          vault: "private-personal",
          kind: "task",
          id: "t-1",
          path: "25 Tasks/Migrate.md",
          deleted: false,
          item: {
            id: "t-1",
            title: "Migrated the board",
            status: "in_progress",
            phase: "execution",
            vault: "private-personal",
          },
        }),
      );

      expect(
        await screen.findByRole("link", { name: /Migrated the board/ }),
      ).toBeInTheDocument();
      expect(taskReads()).toBe(before);
    });

    it("removes a row from a deleted row_changed without re-reading the view", async () => {
      render(<App />);
      await screen.findByRole("link", { name: /Migrate the board/ });
      const taskReads = () =>
        vi
          .mocked(fetch)
          .mock.calls.filter(
            ([url, init]) => String(url).startsWith("/api/tasks?") && init?.method !== "PATCH",
          ).length;
      const before = taskReads();

      FakeEventSource.current!.emit(
        "row_changed",
        JSON.stringify({
          seq: 4,
          vault: "private-personal",
          kind: "task",
          id: "t-1",
          path: "25 Tasks/Migrate.md",
          deleted: true,
        }),
      );

      await waitFor(() =>
        expect(screen.queryByRole("link", { name: /Migrate the board/ })).not.toBeInTheDocument(),
      );
      expect(taskReads()).toBe(before);
    });

    it("moves a renamed row to its new name from a delete and an insert, without re-reading", async () => {
      render(<App />);
      await screen.findByRole("link", { name: /Migrate the board/ });
      const taskReads = () =>
        vi
          .mocked(fetch)
          .mock.calls.filter(
            ([url, init]) => String(url).startsWith("/api/tasks?") && init?.method !== "PATCH",
          ).length;
      const before = taskReads();

      // vault-api reports a rename as a delete of the old path plus an insert
      // of the new one, so the store must drop the old row and add the new
      // name without a re-read.
      FakeEventSource.current!.emit(
        "row_changed",
        JSON.stringify({
          seq: 5,
          vault: "private-personal",
          kind: "task",
          id: "t-1",
          path: "25 Tasks/Migrate.md",
          deleted: true,
        }),
      );
      FakeEventSource.current!.emit(
        "row_changed",
        JSON.stringify({
          seq: 6,
          vault: "private-personal",
          kind: "task",
          id: "Migrated the board",
          path: "25 Tasks/Migrated the board.md",
          deleted: false,
          item: {
            id: "Migrated the board",
            title: "Migrated the board",
            status: "in_progress",
            phase: "execution",
            vault: "private-personal",
          },
        }),
      );

      expect(
        await screen.findByRole("link", { name: /Migrated the board/ }),
      ).toBeInTheDocument();
      expect(screen.queryByRole("link", { name: /Migrate the board/ })).not.toBeInTheDocument();
      expect(taskReads()).toBe(before);
    });

    it("keeps the row's DOM node identity across an optimistic flag write and its echo", async () => {
      render(<App />);
      const initial = (await screen.findByRole("link", { name: /Migrate the board/ })).closest(
        ".task-card",
      ) as HTMLElement;

      fireEvent.click(await screen.findByTitle(/^Flag/));
      expect(await screen.findByTitle(/^Unflag/)).toBeInTheDocument();
      const afterOptimistic = (await screen.findByRole("link", { name: /Migrate the board/ })).closest(
        ".task-card",
      ) as HTMLElement;

      FakeEventSource.current!.emit(
        "row_changed",
        JSON.stringify({
          seq: 3,
          vault: "private-personal",
          kind: "task",
          id: "t-1",
          path: "25 Tasks/Migrate.md",
          deleted: false,
          item: {
            id: "t-1",
            title: "Migrate the board",
            status: "in_progress",
            phase: "execution",
            flag: true,
            vault: "private-personal",
            updated_at: "2026-12-03T12:00:00Z",
          },
        }),
      );
      await act(async () => undefined);

      const afterEcho = (await screen.findByRole("link", { name: /Migrate the board/ })).closest(
        ".task-card",
      ) as HTMLElement;
      expect(afterEcho).toBe(afterOptimistic);
      expect(afterEcho).toBe(initial);
      expect(screen.getByTitle(/^Unflag/)).toBeInTheDocument();
    });

    it("waits for the persisted selection before the first load", async () => {
      window.localStorage.setItem("selectedVaults", JSON.stringify(["private-personal"]));
      render(<App />);
      await screen.findByTitle(/^Flag/);
      const reads = vi
        .mocked(fetch)
        .mock.calls.filter(
          ([url, init]) => String(url).startsWith("/api/tasks?") && init?.method !== "PATCH",
        )
        .map(([url]) => String(url));
      // One load, and it already carries the restored selection rather than
      // fetching once empty and again after the restore.
      expect(reads).toHaveLength(1);
      expect(reads[0]).toContain("vault=private-personal");
    });
  });

  describe("with vault-api down", () => {
    beforeEach(() => {
      vi.stubGlobal(
        "fetch",
        routeMock({
          "/api/tasks": tasks,
          "/api/source-status": { unavailable: true },
          "/api/vaults": [{ name: "private-personal", source: true }],
          "/api/assignees": { named: [], has_unassigned: false },
        }),
      );
    });

    it("raises the outage banner and still renders the last-known board", async () => {
      render(<App />);
      await screen.findByRole("link", { name: /Migrate the board/ });
      expect(screen.getByTestId("vault-api-unavailable")).not.toHaveClass("hidden");
      expect(screen.getByTestId("vault-api-starting")).toHaveClass("hidden");
    });
  });

  describe("with vault-api starting", () => {
    beforeEach(() => {
      vi.stubGlobal(
        "fetch",
        routeMock({
          "/api/tasks": tasks,
          "/api/source-status": { unavailable: true, starting: true },
          "/api/vaults": [{ name: "private-personal", source: true }],
          "/api/assignees": { named: [], has_unassigned: false },
        }),
      );
    });

    it("shows the starting banner instead of the outage banner", async () => {
      render(<App />);
      await screen.findByRole("link", { name: /Migrate the board/ });
      expect(screen.getByTestId("vault-api-starting")).not.toHaveClass("hidden");
      expect(screen.getByTestId("vault-api-unavailable")).toHaveClass("hidden");
    });
  });

  describe("when vault-api cannot read a vault", () => {
    // FakeEventSource stands in for the stream jsdom lacks, so a spec can emit
    // the `board` wake-up a changed readiness set produces.
    class FakeEventSource {
      static current: FakeEventSource | null = null;
      private listeners = new Map<string, ((event: MessageEvent) => void)[]>();
      constructor(public url: string) {
        FakeEventSource.current = this;
      }
      addEventListener(name: string, listener: (event: MessageEvent) => void) {
        this.listeners.set(name, [...(this.listeners.get(name) ?? []), listener]);
      }
      close() {}
      emit(name: string, data = "{}") {
        act(() => {
          (this.listeners.get(name) ?? []).forEach((listener) =>
            listener(new MessageEvent(name, { data })),
          );
        });
      }
    }

    let sourceStatus: { unavailable: boolean; unavailable_vaults?: string[] };

    beforeEach(() => {
      FakeEventSource.current = null;
      vi.stubGlobal("EventSource", FakeEventSource);
      sourceStatus = { unavailable: false, unavailable_vaults: ["seibert-personal"] };
      vi.stubGlobal(
        "fetch",
        vi.fn().mockImplementation((url: string) => {
          const target = String(url);
          const body = target.startsWith("/api/source-status")
            ? sourceStatus
            : target.startsWith("/api/tasks")
              ? tasks
              : target.startsWith("/api/vaults")
                ? [{ name: "private-personal", source: true }]
                : target.startsWith("/api/assignees")
                  ? { named: [], has_unassigned: false }
                  : {};
          return Promise.resolve({ ok: true, status: 200, json: async () => body });
        }),
      );
    });

    it("names the vault, then clears once it drops out of unavailable_vaults", async () => {
      render(<App />);
      await screen.findByRole("link", { name: /Migrate the board/ });

      const banner = screen.getByTestId("vault-api-vault-unavailable");
      expect(banner).not.toHaveClass("hidden");
      expect(banner).toHaveTextContent("seibert-personal");
      // The board itself is up, so the outage banner must stay hidden.
      expect(screen.getByTestId("vault-api-unavailable")).toHaveClass("hidden");

      sourceStatus = { unavailable: false, unavailable_vaults: [] };
      FakeEventSource.current!.emit("board");

      await waitFor(() =>
        expect(screen.getByTestId("vault-api-vault-unavailable")).toHaveClass("hidden"),
      );
    });
  });
});

describe("dragging a goal card", () => {
  it("PATCHes the goal's own phase route, and the card is draggable", async () => {
    window.history.replaceState({}, "", "/?view=goals");
    const goals = [
      {
        id: "g-1",
        title: "Ship the goal",
        status: "in_progress",
        phase: "todo",
        vault: "private-personal",
        obsidian_url: "obsidian://open?vault=private-personal&file=24%20Goals%2FShip.md",
        blocked_by: [],
        blocked: false,
        blockers: [],
        upcoming: false,
        recently_completed: false,
        goals: [],
        flag: false,
        priority: 1,
        open_questions: [],
      },
    ];
    const calls: { url: string; method: string }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((url: string, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        calls.push({ url: String(url), method });
        const body = (value: unknown) =>
          Promise.resolve({ ok: true, status: 202, json: async () => value });
        if (String(url).startsWith("/api/goals") && method === "PATCH") {
          return body({ status: "success", phase: "execution" });
        }
        if (String(url).startsWith("/api/goals")) return body(goals);
        if (String(url).startsWith("/api/tasks")) return body([]);
        if (String(url).startsWith("/api/topics")) return body([]);
        if (String(url).startsWith("/api/source-status")) return body({ unavailable: false });
        if (String(url).startsWith("/api/vaults")) return body([{ name: "private-personal", source: true }]);
        if (String(url).startsWith("/api/assignees")) return body({ named: [], has_unassigned: false });
        return Promise.resolve({ ok: false, status: 404, json: async () => ({}) });
      }),
    );

    render(<App />);
    const title = await screen.findByRole("link", { name: /Ship the goal/ });
    const cardEl = title.closest(".task-card") as HTMLElement;
    expect(cardEl).not.toBeNull();
    expect(cardEl.getAttribute("draggable")).toBe("true");

    const column = document.querySelector('.kanban-column[data-phase="execution"] .cards') as HTMLElement;
    expect(column).not.toBeNull();
    fireEvent.drop(column, {
      dataTransfer: {
        getData: (key: string) => (key === "text/plain" ? "g-1" : "private-personal"),
      },
    });

    await waitFor(() => {
      expect(
        calls.some((call) => call.method === "PATCH" && call.url.startsWith("/api/goals/Ship/phase")),
      ).toBe(true);
    });
    expect(calls.some((call) => call.url.startsWith("/api/tasks/Ship/phase"))).toBe(false);
  });
});

describe("rejecting a drop the board cannot honour", () => {
  it("does not PATCH when the drop lands on the unnamed-phase lane", async () => {
    window.history.replaceState({}, "", "/?view=goals");
    const goals = [
      {
        id: "g-1",
        title: "Ship the goal",
        status: "in_progress",
        phase: "todo",
        vault: "private-personal",
        obsidian_url: "obsidian://open?vault=private-personal&file=24%20Goals%2FShip.md",
        blocked_by: [],
        blocked: false,
        blockers: [],
        upcoming: false,
        recently_completed: false,
        goals: [],
        flag: false,
        priority: 1,
        open_questions: [],
      },
    ];
    const patches: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((url: string, init?: RequestInit) => {
        if ((init?.method ?? "GET") === "PATCH") patches.push(String(url));
        const body = (value: unknown) =>
          Promise.resolve({ ok: true, status: 202, json: async () => value });
        if (String(url).startsWith("/api/goals")) return body(goals);
        if (String(url).startsWith("/api/tasks")) return body([]);
        if (String(url).startsWith("/api/topics")) return body([]);
        if (String(url).startsWith("/api/source-status")) return body({ unavailable: false });
        if (String(url).startsWith("/api/vaults")) return body([{ name: "private-personal", source: true }]);
        if (String(url).startsWith("/api/assignees")) return body({ named: [], has_unassigned: false });
        return Promise.resolve({ ok: false, status: 404, json: async () => ({}) });
      }),
    );

    render(<App />);
    await screen.findByRole("link", { name: /Ship the goal/ });

    // The goal has no recognised phase, so the "—" lane is rendered and holds
    // the card. "unknown" is not a phase the vault accepts.
    const unknown = document.querySelector('.kanban-column[data-phase="unknown"] .cards') as HTMLElement;
    expect(unknown).not.toBeNull();
    fireEvent.drop(unknown, {
      dataTransfer: { getData: (key: string) => (key === "text/plain" ? "g-1" : "private-personal") },
    });
    expect(patches).toHaveLength(0);
  });
});

describe("the sync badge", () => {
  it("counts the accepted write and lists it while its echo is outstanding", async () => {
    window.history.replaceState({}, "", "/");
    window.localStorage.clear();
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((url: string, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        const body = (value: unknown) =>
          Promise.resolve({ ok: true, status: 202, json: async () => value });
        if (String(url).startsWith("/api/tasks/Migrate/flag") && method === "PATCH") {
          return body({ flag: true });
        }
        if (String(url).startsWith("/api/tasks")) return body(tasks);
        if (String(url).startsWith("/api/source-status")) return body({ unavailable: false });
        if (String(url).startsWith("/api/vaults")) return body([{ name: "private-personal", source: true }]);
        if (String(url).startsWith("/api/assignees")) return body({ named: [], has_unassigned: false });
        return Promise.resolve({ ok: false, status: 404, json: async () => ({}) });
      }),
    );

    render(<App />);
    const title = await screen.findByRole("link", { name: /Migrate the board/ });
    expect(screen.queryByTestId("sync-badge")).toBeNull();

    const flagButton = (title.closest(".task-card") as HTMLElement).querySelector(".flag-btn") as HTMLElement;
    fireEvent.click(flagButton);

    // The 202 queues the write: the badge counts it and the hover list names
    // the card and field until the file's own echo lands.
    const badge = await screen.findByTestId("sync-badge");
    expect(badge).toHaveTextContent("1");
    expect(badge).toHaveClass("sync-ok");

    fireEvent.mouseEnter(badge.parentElement as HTMLElement);
    const list = await screen.findByTestId("sync-list");
    expect(list).toHaveTextContent("Migrate the board");
    expect(list).toHaveTextContent("flag → true");
    expect(list).toHaveTextContent("waiting");
  });
});

describe("switching views", () => {
  // FakeEventSource stands in for the stream jsdom lacks, so a spec can emit a
  // `board` wake-up while a load is in flight.
  class FakeEventSource {
    static current: FakeEventSource | null = null;
    private listeners = new Map<string, ((event: MessageEvent) => void)[]>();
    constructor(public url: string) {
      FakeEventSource.current = this;
    }
    addEventListener(name: string, listener: (event: MessageEvent) => void) {
      this.listeners.set(name, [...(this.listeners.get(name) ?? []), listener]);
    }
    close() {}
    emit(name: string, data = "{}") {
      act(() => {
        (this.listeners.get(name) ?? []).forEach((listener) =>
          listener(new MessageEvent(name, { data })),
        );
      });
    }
  }

  const goals = [
    {
      id: "g-1",
      title: "Ship the goal",
      status: "in_progress",
      phase: "execution",
      vault: "private-personal",
      obsidian_url: "obsidian://open?vault=private-personal&file=24%20Goals%2FShip.md",
      blocked_by: [],
      blocked: false,
      blockers: [],
      upcoming: false,
      recently_completed: false,
      goals: [],
      flag: false,
      priority: 1,
      open_questions: [],
    },
  ];

  beforeEach(() => {
    window.history.replaceState({}, "", "/");
    window.localStorage.clear();
    FakeEventSource.current = null;
    vi.stubGlobal("EventSource", FakeEventSource);
  });
  afterEach(() => vi.unstubAllGlobals());

  // boardRoutes answers every endpoint except /api/goals, which the spec drives
  // through goalsResponse so the loading window is deterministic.
  function boardRoutes(goalsResponse: () => Promise<unknown>) {
    return vi.fn().mockImplementation((url: string) => {
      const target = String(url);
      const body = (value: unknown) =>
        Promise.resolve({ ok: true, status: 200, json: async () => value });
      if (target.startsWith("/api/goals")) {
        return goalsResponse().then((value) => ({ ok: true, status: 200, json: async () => value }));
      }
      if (target.startsWith("/api/tasks")) return body(tasks);
      if (target.startsWith("/api/source-status")) return body({ unavailable: false });
      if (target.startsWith("/api/vaults")) return body([{ name: "private-personal", source: true }]);
      if (target.startsWith("/api/assignees")) return body({ named: [], has_unassigned: false });
      return Promise.resolve({ ok: false, status: 404, json: async () => ({}) });
    });
  }

  it("shows Loading instead of the previous view's cards while Goals loads", async () => {
    let resolveGoals: (value: unknown) => void = () => undefined;
    vi.stubGlobal(
      "fetch",
      boardRoutes(() =>
        new Promise((resolve) => {
          resolveGoals = resolve;
        }),
      ),
    );

    render(<App />);
    expect(await screen.findByRole("link", { name: /Migrate the board/ })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Goals" }));

    // The task card must leave at once — not stay on screen re-classed as a
    // goal card until /api/goals resolves.
    expect(screen.queryByRole("link", { name: /Migrate the board/ })).not.toBeInTheDocument();
    expect(screen.getByText("Loading…")).toBeInTheDocument();

    await act(async () => resolveGoals(goals));
    expect(await screen.findByRole("link", { name: /Ship the goal/ })).toBeInTheDocument();
  });

  it("lands the in-flight load when a board wake-up arrives and reloads once after", async () => {
    const goalAnswers: ((value: unknown) => void)[] = [];
    vi.stubGlobal(
      "fetch",
      boardRoutes(
        () =>
          new Promise((resolve) => {
            goalAnswers.push((value) => resolve(value));
          }),
      ),
    );

    render(<App />);
    await screen.findByRole("link", { name: /Migrate the board/ });

    fireEvent.click(screen.getByRole("button", { name: "Goals" }));
    await waitFor(() => expect(goalAnswers).toHaveLength(1));

    // A wake-up during the in-flight load must not start a second request that
    // would make the loadSeq guard drop the in-flight response.
    FakeEventSource.current!.emit("board");
    await act(async () => undefined);
    expect(goalAnswers).toHaveLength(1);

    // The in-flight response lands...
    await act(async () => goalAnswers[0](goals));
    expect(await screen.findByRole("link", { name: /Ship the goal/ })).toBeInTheDocument();

    // ...and the wake-up produces exactly one follow-up reload.
    await waitFor(() => expect(goalAnswers).toHaveLength(2));
  });
});

describe("fetchRunning", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("reads the direct running route and resolves undefined on 404", async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({ running: true, running_set: true, mode: "headless" }),
    });
    vi.stubGlobal("fetch", fetchMock);
    await expect(fetchRunning("tasks", "Migrate", "private-personal")).resolves.toEqual({
      running: true,
      running_set: true,
      mode: "headless",
    });
    expect(fetchMock.mock.calls[0][0]).toBe("/api/tasks/Migrate/running?vault=private-personal");

    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue({ ok: false, status: 404, json: async () => ({ detail: "not found" }) }),
    );
    await expect(fetchRunning("tasks", "Migrate", "private-personal")).resolves.toBeUndefined();
  });

  it("rejects a non-404 failure", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue({ ok: false, status: 502, json: async () => ({ detail: "down" }) }),
    );
    await expect(fetchRunning("tasks", "Migrate", "private-personal")).rejects.toThrow();
  });
});
