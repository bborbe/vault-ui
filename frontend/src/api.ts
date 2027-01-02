// The single transport seam. Every fetch lives here; a component that calls
// fetch directly is the seam leaking, and the next transport change has to hunt
// it down. Components read the model this module returns.
import type {
  AssigneesResponse,
  AssignResponse,
  GoalResponse,
  PendingWritesResponse,
  PhaseUpdateResponse,
  SessionResponse,
  StatusUpdateResponse,
  TaskResponse,
  TopicDetailResponse,
  TopicResponse,
  VaultResponse,
} from "./types";
import type { RowChange } from "./store";

export const TASKS_URL = "/api/tasks";
export const GOALS_URL = "/api/goals";
export const TOPICS_URL = "/api/topics";
export const VAULTS_URL = "/api/vaults";
export const ASSIGNEES_URL = "/api/assignees";
export const SOURCE_STATUS_URL = "/api/source-status";
export const PENDING_WRITES_URL = "/api/pending-writes";
export const CONFIG_RELOAD_URL = "/api/config/reload";
export const EVENTS_URL = "/api/events";

// PAGE_URL builds the page-content endpoint for one vault page. Each path
// segment is escaped and the slashes between them preserved.
export const PAGE_URL = (vault: string, path: string) =>
  `/api/pages/${encodeURIComponent(vault)}/${path
    .split("/")
    .map(encodeURIComponent)
    .join("/")}`;

// BoardQuery is the filter set every list endpoint accepts. Empty fields are
// omitted from the query string rather than sent blank.
export interface BoardQuery {
  vault?: string[];
  status?: string[];
  phase?: string[];
  assignee?: string[];
  goal?: string[];
  upcomingHours?: number;
  sessionLive?: boolean;
}

function queryString(query: BoardQuery): string {
  const params = new URLSearchParams();
  for (const vault of query.vault ?? []) params.append("vault", vault);
  for (const status of query.status ?? []) params.append("status", status);
  for (const phase of query.phase ?? []) params.append("phase", phase);
  for (const assignee of query.assignee ?? []) params.append("assignee", assignee);
  for (const goal of query.goal ?? []) params.append("goal", goal);
  if (query.upcomingHours !== undefined) {
    params.set("upcoming_hours", String(query.upcomingHours));
  }
  if (query.sessionLive) params.set("session_live", "true");
  const encoded = params.toString();
  return encoded === "" ? "" : `?${encoded}`;
}

// ApiError carries the HTTP status so a caller can tell a refusal apart from a
// real failure, and the server's `detail` string when the body carries one. vault-ui answers a refusal with {"detail": "..."} (writeDetail,
// pkg/handler/api_common.go), which is what tells the operator what to do next.
export class ApiError extends Error {
  status: number;
  detail?: string;

  constructor(message: string, status: number, detail?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.detail = detail;
  }
}

// errorDetail reads the {"detail": "..."} body a refusal carries. Any other
// shape — no body, non-JSON, a FastAPI 422 detail list — yields undefined, so
// the caller falls back to the status-code message instead of blanking the toast.
async function errorDetail(response: Response): Promise<string | undefined> {
  try {
    const body = (await response.json()) as { detail?: unknown };
    return typeof body.detail === "string" ? body.detail : undefined;
  } catch {
    return undefined;
  }
}

// errorText is what a caller shows the operator for a failed request: the
// server's own refusal reason when it sent one, else the transport message.
export function errorText(err: unknown): string {
  if (err instanceof ApiError && err.detail !== undefined && err.detail !== "") {
    return err.detail;
  }
  return err instanceof Error ? err.message : String(err);
}

async function getJSON<T>(url: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(url, { signal });
  if (!response.ok) {
    throw new ApiError(
      `GET ${url} failed: ${response.status}`,
      response.status,
      await errorDetail(response),
    );
  }
  return (await response.json()) as T;
}

async function sendJSON<T>(
  method: string,
  url: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(url, {
    method,
    signal,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) {
    throw new ApiError(
      `${method} ${url} failed: ${response.status}`,
      response.status,
      await errorDetail(response),
    );
  }
  // A 204 carries no body; callers that expect one use a route that returns it.
  if (response.status === 204) {
    return undefined as T;
  }
  return (await response.json()) as T;
}

export function fetchTasks(query: BoardQuery, signal?: AbortSignal) {
  return getJSON<TaskResponse[]>(`${TASKS_URL}${queryString(query)}`, signal);
}

export function fetchGoals(query: BoardQuery, signal?: AbortSignal) {
  return getJSON<GoalResponse[]>(`${GOALS_URL}${queryString(query)}`, signal);
}

export function fetchTopics(query: BoardQuery, signal?: AbortSignal) {
  return getJSON<TopicResponse[]>(`${TOPICS_URL}${queryString(query)}`, signal);
}

export function fetchTopicDetail(id: string, vault: string, signal?: AbortSignal) {
  return getJSON<TopicDetailResponse>(
    `${TOPICS_URL}/${encodeURIComponent(id)}?vault=${encodeURIComponent(vault)}`,
    signal,
  );
}

export function fetchVaults(signal?: AbortSignal) {
  return getJSON<VaultResponse[]>(VAULTS_URL, signal);
}

export function fetchAssignees(vaults: string[], signal?: AbortSignal) {
  const params = new URLSearchParams();
  for (const vault of vaults) params.append("vault", vault);
  const encoded = params.toString();
  return getJSON<AssigneesResponse>(
    `${ASSIGNEES_URL}${encoded === "" ? "" : `?${encoded}`}`,
    signal,
  );
}

// SourceStatus is the vault-api availability verdict the outage banner reads.
export interface SourceStatus {
  unavailable: boolean;
  // degraded: the source has been in an outage long enough to warn, but not
  // long enough (or not the kind) to call it unavailable.
  degraded?: boolean;
  // starting: vault-api answered its boot status — up, still indexing.
  starting?: boolean;
  // unavailable_vaults: attached vaults vault-api cannot index (a denied scan,
  // say). A list query for one answers "no rows", so the board names the vault
  // instead of showing an empty board that reads like a vault with nothing in it.
  unavailable_vaults?: string[];
  // indexing_vaults: attached vaults vault-api is still building the first index
  // of. Their rows are missing too, but nothing failed.
  indexing_vaults?: string[];
}

export function fetchSourceStatus(signal?: AbortSignal) {
  return getJSON<SourceStatus>(SOURCE_STATUS_URL, signal);
}

// PENDING_WRITES_TIMEOUT_MS bounds one pending-writes read: a hanging request
// would otherwise block the single-flight chain behind it forever.
export const PENDING_WRITES_TIMEOUT_MS = 10_000;

// fetchPendingWrites asks which board writes the server's overlay still holds
// as unconfirmed. A caught-up list row is not a confirmation when the server
// still lists the write here.
export function fetchPendingWrites(signal?: AbortSignal) {
  const controller = new AbortController();
  const onAbort = () => controller.abort();
  signal?.addEventListener("abort", onAbort, { once: true });
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      controller.abort();
      reject(new ApiError("GET /api/pending-writes timed out", 0));
    }, PENDING_WRITES_TIMEOUT_MS);
  });
  const request = getJSON<PendingWritesResponse>(PENDING_WRITES_URL, controller.signal);
  return Promise.race([request, timeout]).finally(() => {
    if (timer !== undefined) clearTimeout(timer);
    signal?.removeEventListener("abort", onAbort);
  });
}

export function reloadConfig(signal?: AbortSignal) {
  return sendJSON<unknown>("POST", CONFIG_RELOAD_URL, undefined, signal);
}

// sessionURL builds the per-kind route the board's mutations share.
function sessionURL(kind: "tasks" | "goals" | "topics", id: string, action: string, vault: string) {
  return `/api/${kind}/${encodeURIComponent(id)}/${action}?vault=${encodeURIComponent(vault)}`;
}

export function assignToMe(kind: "tasks" | "goals" | "topics", id: string, vault: string) {
  return sendJSON<AssignResponse>("PATCH", sessionURL(kind, id, "assign-to-me", vault));
}

export function updatePhase(
  kind: "tasks" | "goals" | "topics",
  itemID: string,
  phase: string,
  vault: string,
  answers?: { index: number; answer: string }[],
) {
  return sendJSON<PhaseUpdateResponse>(
    "PATCH",
    sessionURL(kind, itemID, "phase", vault),
    answers && answers.length > 0 ? { phase, answers } : { phase },
  );
}

export function updateFlag(
  kind: "tasks" | "goals" | "topics",
  id: string,
  flag: boolean,
  vault: string,
) {
  return sendJSON<{ flag: boolean }>("PATCH", sessionURL(kind, id, "flag", vault), {
    kind: kind.slice(0, -1),
    flag,
  });
}

// unflagAndStop clears the flag and writes `running: false` in one request, so
// the page never shows one change without the other.
export function unflagAndStop(kind: "tasks" | "goals" | "topics", id: string, vault: string) {
  return sendJSON<{ flag: boolean }>("PATCH", sessionURL(kind, id, "flag", vault), {
    kind: kind.slice(0, -1),
    flag: false,
    running: false,
  });
}

// RunningUpdateResponse is the 202 body of the running route: the page's wanted
// state as the queued write will put it.
export interface RunningUpdateResponse {
  status: string;
  task_id: string;
  running: boolean;
  running_set: boolean;
}

export function updateRunning(
  kind: "tasks" | "goals" | "topics",
  id: string,
  vault: string,
  running: boolean,
) {
  return sendJSON<RunningUpdateResponse>("PATCH", sessionURL(kind, id, "running", vault), {
    running,
  });
}

// RunningRead is one row's page state read directly from the running route:
// the page's `running:` frontmatter value and whether the key is on the page,
// plus the page's `mode:` value for the mode write read-back.
export interface RunningRead {
  running: boolean;
  running_set: boolean;
  mode?: string;
  /** Who set the page's flag, "" when unflagged: the read-back of a flag write. */
  flag_set_by?: string;
  /** A board write to the row is still queued: the page may predate it. */
  write_pending?: boolean;
}

// fetchRunning reads one row's page state directly from the running route, so
// a queued `running` or `mode` write can be seen landing on the page before
// the reconcile nudge is sent. The id is the write id (the vault file's name);
// a missing row answers 404, which resolves undefined.
export async function fetchRunning(
  kind: "tasks" | "goals" | "topics",
  id: string,
  vault: string,
  signal?: AbortSignal,
): Promise<RunningRead | undefined> {
  try {
    return await getJSON<RunningRead>(sessionURL(kind, id, "running", vault), signal);
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return undefined;
    throw err;
  }
}

// ModeUpdateResponse is the 202 body of the mode route: the page's wanted mode
// as the queued write will put it.
export interface ModeUpdateResponse {
  status: string;
  task_id: string;
  mode: string;
}

export function updateMode(
  kind: "tasks" | "goals" | "topics",
  id: string,
  vault: string,
  mode: "headless" | "interactive",
  run = false,
) {
  return sendJSON<ModeUpdateResponse>("PATCH", sessionURL(kind, id, "mode", vault), {
    mode,
    ...(run ? { running: true } : {}),
  });
}

// ReconcileResponse is claude-wrapper's answer to the session-toggle nudge,
// proxied by the vault-ui reconcile routes. result is `opened`, `closed`,
// `noop` or `refused:<token>`. forced is true when the request carried the
// one-shot now flag and the wrapper closed the session with no guards.
export interface ReconcileResponse {
  vault: string;
  kind: string;
  name: string;
  running: boolean;
  running_set: boolean;
  session_id: string;
  action: string;
  result: string;
  detail?: string;
  forced?: boolean;
}

// ReconcileResult is the payload of a `reconcile_result` event: the fleet's
// answer to the reconcile sent as request_id, or why there is none.
interface ReconcileResult {
  request_id: string;
  response?: ReconcileResponse;
  error?: string;
}

interface ReconcileWait {
  resolve: (response: ReconcileResponse) => void;
  reject: (err: Error) => void;
}

// reconcileWaits holds the reconciles whose answer is still to come over the
// event stream, by request id.
const reconcileWaits = new Map<string, ReconcileWait>();
// streamOpen says whether an answer could arrive that way at all.
let streamOpen = false;
let reconcileCount = 0;

function settleReconcile(result: ReconcileResult) {
  const wait = reconcileWaits.get(result.request_id);
  // Every open board gets the event; only the one that asked is waiting.
  if (!wait) return;
  reconcileWaits.delete(result.request_id);
  if (result.response) wait.resolve(result.response);
  else wait.reject(new Error(result.error || "The fleet gave no answer"));
}

// streamLost ends every wait: an event sent while the stream is down is never
// replayed, so the answer may already be gone.
function streamLost() {
  streamOpen = false;
  for (const wait of reconcileWaits.values()) {
    wait.reject(new Error("The live connection dropped before the fleet answered"));
  }
  reconcileWaits.clear();
}

// reconcileSession nudges claude-wrapper to reconcile one row and resolves with
// its answer. opts.now sends the one-shot force flag: the wrapper force-closes
// the row's session mid-turn.
//
// Starting a session can take minutes, and the browser opens only six
// connections to the board, so the request never stays open that long: the
// server answers 202 and the result follows on the event stream. Without an open
// stream there is nowhere to send it, and the request waits for the answer.
export async function reconcileSession(
  kind: "tasks" | "goals" | "topics",
  id: string,
  vault: string,
  opts?: { now?: boolean },
): Promise<ReconcileResponse> {
  const url = sessionURL(kind, id, "reconcile", vault);
  const now = opts?.now ? { now: true } : undefined;
  if (!streamOpen) return sendJSON<ReconcileResponse>("POST", url, now);
  // crypto.randomUUID is missing on a board opened over plain HTTP by host name.
  const requestID = `${Date.now()}-${++reconcileCount}-${Math.random().toString(36).slice(2)}`;
  // Registered before the request: the event can overtake the 202.
  const answer = new Promise<ReconcileResponse>((resolve, reject) => {
    reconcileWaits.set(requestID, { resolve, reject });
  });
  // The stream can drop while the POST is in flight; the await below reports it.
  answer.catch(() => undefined);
  try {
    const reply = await sendJSON<Partial<ReconcileResponse>>("POST", url, { ...now, request_id: requestID });
    // A reply that already carries the result is the answer; no event follows it.
    if (reply.result) {
      reconcileWaits.delete(requestID);
      return reply as ReconcileResponse;
    }
  } catch (err) {
    reconcileWaits.delete(requestID);
    throw err;
  }
  return answer;
}

export function updateStatus(
  kind: "tasks" | "goals" | "topics",
  id: string,
  status: string,
  vault: string,
  extra?: { reason?: string; gate_successor?: string },
) {
  return sendJSON<StatusUpdateResponse>("PATCH", sessionURL(kind, id, "status", vault), {
    status,
    ...extra,
  });
}

export function jumpToPane(kind: "tasks" | "goals" | "topics", id: string, vault: string) {
  return sendJSON<void>("POST", sessionURL(kind, id, "jump", vault));
}

// sessionTab opens (attach) or closes (detach) the WezTerm tab of a card's running
// session. The session itself keeps running either way.
export function sessionTab(
  kind: "tasks" | "goals" | "topics",
  id: string,
  action: "attach" | "detach",
  vault: string,
) {
  return sendJSON<void>("POST", sessionURL(kind, id, action, vault));
}

export function clearSession(kind: "tasks" | "goals" | "topics", id: string, vault: string) {
  return sendJSON<unknown>("DELETE", sessionURL(kind, id, "session", vault));
}

export function resumeCommand(taskID: string, vault: string, signal?: AbortSignal) {
  return getJSON<SessionResponse>(sessionURL("tasks", taskID, "resume-command", vault), signal);
}

export function executeCommand(
  kind: "tasks" | "goals" | "topics",
  id: string,
  command: string,
  vault: string,
) {
  return sendJSON<SessionResponse>(
    "POST",
    sessionURL(kind, id, "execute-command", vault),
    { command },
  );
}

// WriteFailure is the payload of a `write_failed` event: a queued write the
// server answered 202 for and the vault then refused. task_id is the item id
// for every kind.
export interface WriteFailure {
  type: "write_failed";
  task_id: string;
  item_kind: "task" | "goal" | "topic";
  vault: string;
  reason: string;
}

// subscribeBoard listens for board changes. Server-Sent Events, not a duplex
// socket: the page never streams data back, and the browser reconnects on its
// own. A `board` event is a wake-up
// ("read the board again") rather than a data frame, so one code path builds
// the model from the JSON endpoints. Three events carry data: `row_changed`, one
// applied row the browser patches into its store without a re-read, and
// `write_failed`, a refused write that leaves the file unchanged, so a re-read
// alone would keep showing the optimistic value; and `reconcile_result`, the
// fleet's answer to a reconcileSession call. jsdom (Vitest) has no
// EventSource, so the guard is load-bearing rather than defensive noise.
export function subscribeBoard(
  onChange: () => void,
  onStatus?: (connected: boolean) => void,
  onWriteFailed?: (failure: WriteFailure) => void,
  onRowChanged?: (change: RowChange) => void,
): () => void {
  if (typeof EventSource === "undefined") {
    return () => undefined;
  }
  const source = new EventSource(EVENTS_URL);
  let hasOpened = false;
  // The server emits a `board` wake-up immediately on every connect. The
  // initial load already fetched, and a reconnect re-reads in the `open`
  // handler, so the connect-time `board` is always redundant: consume it once
  // rather than paying a second full reload per connect.
  let skipConnectBoard = false;
  source.addEventListener("board", () => {
    if (skipConnectBoard) {
      skipConnectBoard = false;
      return;
    }
    onChange();
  });
  source.addEventListener("row_changed", (event) => {
    let change: RowChange;
    try {
      change = JSON.parse((event as MessageEvent<string>).data) as RowChange;
    } catch {
      return;
    }
    if (change && typeof change.id === "string") onRowChanged?.(change);
  });
  source.addEventListener("write_failed", (event) => {
    let failure: WriteFailure;
    try {
      failure = JSON.parse((event as MessageEvent<string>).data) as WriteFailure;
    } catch {
      return;
    }
    onWriteFailed?.(failure);
  });
  source.addEventListener("reconcile_result", (event) => {
    try {
      settleReconcile(JSON.parse((event as MessageEvent<string>).data) as ReconcileResult);
    } catch {
      return;
    }
  });
  source.addEventListener("open", () => {
    streamOpen = true;
    onStatus?.(true);
    // Events emitted while the stream was down are never replayed, so a
    // reconnect re-reads the board. The first connect is skipped: the initial
    // load has just fetched the same data.
    if (hasOpened) onChange();
    hasOpened = true;
    skipConnectBoard = true;
  });
  source.addEventListener("error", () => {
    streamLost();
    onStatus?.(false);
  });
  return () => {
    streamLost();
    source.close();
  };
}
