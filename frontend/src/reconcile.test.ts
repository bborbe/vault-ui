import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { reconcileSession, subscribeBoard } from "./api";

class FakeEventSource {
  static current: FakeEventSource;
  private listeners = new Map<string, (event: MessageEvent) => void>();
  constructor(public url: string) {
    FakeEventSource.current = this;
  }
  addEventListener(name: string, listener: (event: MessageEvent) => void) {
    this.listeners.set(name, listener);
  }
  close() {}
  emit(name: string, data: unknown = {}) {
    this.listeners.get(name)?.(new MessageEvent(name, { data: JSON.stringify(data) }));
  }
}

describe("reconcileSession", () => {
  let bodies: Record<string, unknown>[];
  let answer: { ok: boolean; status: number; body: unknown };
  let unsubscribe: () => void;

  beforeEach(() => {
    bodies = [];
    answer = { ok: true, status: 202, body: { status: "accepted" } };
    vi.stubGlobal("EventSource", FakeEventSource);
    vi.stubGlobal("fetch", async (_url: string, init?: RequestInit) => {
      bodies.push(init?.body ? JSON.parse(String(init.body)) : {});
      return { ok: answer.ok, status: answer.status, json: async () => answer.body };
    });
    unsubscribe = subscribeBoard(() => undefined);
  });
  afterEach(() => {
    unsubscribe();
    vi.unstubAllGlobals();
  });

  const start = async (name: string, opts?: { now?: boolean }) => {
    const result = reconcileSession("tasks", name, "v", opts);
    result.catch(() => undefined);
    await Promise.resolve();
    return { result, id: bodies.at(-1)!.request_id as string };
  };

  it("resolves each call with its own event, in any order", async () => {
    FakeEventSource.current.emit("open");
    const first = await start("A");
    const second = await start("B", { now: true });
    expect(first.id).not.toBe(second.id);
    expect(bodies[1]).toMatchObject({ now: true });
    FakeEventSource.current.emit("reconcile_result", { request_id: "another board's", response: { result: "noop" } });
    FakeEventSource.current.emit("reconcile_result", { request_id: second.id, response: { result: "closed" } });
    FakeEventSource.current.emit("reconcile_result", { request_id: first.id, response: { result: "opened" } });
    await expect(first.result).resolves.toMatchObject({ result: "opened" });
    await expect(second.result).resolves.toMatchObject({ result: "closed" });
  });

  it("rejects with the reason the fleet gave no answer", async () => {
    FakeEventSource.current.emit("open");
    const call = await start("A");
    FakeEventSource.current.emit("reconcile_result", { request_id: call.id, error: "claude-wrapper unreachable" });
    await expect(call.result).rejects.toThrow("claude-wrapper unreachable");
  });

  it("rejects when the stream drops, and then waits on the request itself", async () => {
    FakeEventSource.current.emit("open");
    const call = await start("A");
    FakeEventSource.current.emit("error");
    await expect(call.result).rejects.toThrow("live connection dropped");

    answer = { ok: true, status: 200, body: { result: "opened" } };
    await expect(reconcileSession("tasks", "B", "v")).resolves.toEqual({ result: "opened" });
    expect(bodies.at(-1)).toEqual({});
  });

  it("takes a reply that already carries the result as the answer", async () => {
    FakeEventSource.current.emit("open");
    answer = { ok: true, status: 200, body: { result: "noop" } };
    await expect(reconcileSession("tasks", "A", "v")).resolves.toEqual({ result: "noop" });
  });

  it("rejects when the server refuses the request", async () => {
    FakeEventSource.current.emit("open");
    answer = { ok: false, status: 403, body: { detail: "cross-origin reconcile request rejected" } };
    await expect(reconcileSession("tasks", "A", "v")).rejects.toMatchObject({ status: 403 });
  });
});
