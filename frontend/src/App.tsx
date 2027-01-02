import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import * as api from "./api";
import Board from "./components/Board";
import Menu, { type MenuAction, type MenuState } from "./components/Menu";
import {
  ApproveModal,
  type ApproveResult,
  type Dialog,
  ForceCloseModal,
  LoadingModal,
  ReasonModal,
  type ReasonResult,
  SessionModal,
  TopicModal,
  Toasts,
  type ToastMessage,
} from "./components/Dialogs";
import type { CardActions } from "./components/Card";
import SyncIndicator from "./components/SyncIndicator";
import Toolbar from "./components/Toolbar";
import { addWaiting, dismiss, fail, LINGER_MS, prune, settle, unconfirm, type SyncEntry } from "./syncLog";
import {
  caughtUp,
  expirePending,
  fileKey,
  lingerNeedsServer,
  lingerVerdict,
  pendingWriteKeys,
  settleOnPendingAnswer,
  type ExpiredWrite,
  type PendingWrite,
  type UnconfirmedWrite,
} from "./pendingWrites";
import {
  flagLanded,
  type PageWriteMatcher,
  unflagStopLanded,
  waitForMode,
  waitForPageWrite,
  waitForRunning,
  waitForRunningFalse,
} from "./pageWriteWait";
import type { Card as CardModel, CardKind, SortKey } from "./model";
import { cardKey, cardTitle, isInboxPhase, isTerminal, itemKey, kindLabel, matchesAssignee, matchesBoardFilters, matchesStatus, operatorFlagged, routeFor, switchNeedsRunning, switchTarget, withDeferMarks, writeID } from "./model";
import type { BoardState } from "./state";
import { applyRowChange, kindOfView, rowMatchesChange } from "./store";
import {
  buildSearch,
  parseSearch,
  persistVaults,
  readUpcoming,
  restoreVaults,
} from "./state";
import type {
  GoalResponse,
  SessionResponse,
  TaskResponse,
  TopicResponse,
  VaultResponse,
} from "./types";

// The phases the tasks endpoint is asked for: every column the board renders,
// including both spellings of the execution phase.
const TASK_PHASES = [
  "todo",
  "planning",
  "in_progress",
  "execution",
  "ai_review",
  "human_review",
  "done",
];

// How long a refusal that arrived before its own 202 was handled still cancels
// that 202's optimistic value. The two normally land milliseconds apart; the
// bound keeps a refusal from another tab from swallowing a later write here.
const REFUSAL_RACE_MS = 5000;

// The frontmatter fields an operator write sets. Only these are shown in the
// sync badge: the session-launch overlays are local bookkeeping, not writes the
// server confirms field-for-field.
const WRITE_FIELDS = new Set(["flag", "assignee", "status", "phase"]);

// The fields that say whether a row should run. Flag and Start/Stop write
// overlapping sets of them, so a new write keeps the ones an earlier, still
// unsettled write set: otherwise a read between the two would show the page's
// old `running` or flag again.
const WANTED_FIELDS = new Set(["flag", "flag_set_by", "running", "running_set"]);

const VIEW_KIND: Record<BoardState["view"], CardKind> = {
  tasks: "task",
  goals: "goal",
  topics: "topic",
};

function storage(): Storage | undefined {
  return typeof window === "undefined" ? undefined : window.localStorage;
}

function buildQuery(state: BoardState): api.BoardQuery {
  const query: api.BoardQuery = {
    vault: state.vaults,
    upcomingHours: state.upcomingHours,
    sessionLive: state.liveOnly,
  };
  // The topics endpoint returns every topic by design and has no status or
  // assignee parameter, so both filters are applied client-side for it.
  if (state.view !== "topics") {
    query.status = state.statuses;
    query.assignee = state.assignees;
  }
  if (state.view === "tasks") {
    query.phase = TASK_PHASES;
    query.goal = state.goals;
  }
  return query;
}

// reconcileToast names the fleet's answer to the session toggle in words.
function reconcileToast(result: api.ReconcileResponse): string {
  if (result.result.startsWith("refused:")) {
    return `Fleet refused: ${result.detail || result.result.slice("refused:".length)}`;
  }
  switch (result.result) {
    case "opened":
      return result.detail || "Session opened";
    case "closed":
      return result.detail || "Session closed";
    case "switched":
      return result.detail || "Session switched";
    default:
      return result.detail || "Nothing to do";
  }
}

// modeSwitchToast names the outcome of a mode click. The fleet's reason for doing
// nothing speaks about page fields, so it is replaced by what it means here.
function modeSwitchToast(
  result: api.ReconcileResponse,
  next: "headless" | "interactive",
  live: boolean,
): { text: string; failed: boolean } {
  if (result.result === "refused:busy-target") {
    // A busy session is not a failed switch: the fleet retries it every tick.
    return { text: `Waiting for the current turn to end, then switching to ${next}`, failed: false };
  }
  if (result.result !== "noop") {
    return { text: reconcileToast(result), failed: result.result.startsWith("refused:") };
  }
  if (!live) return { text: `The next start will be ${next}`, failed: false };
  if (result.detail?.startsWith("already live")) {
    return { text: `The session is already ${next}`, failed: false };
  }
  return { text: `The session was not switched to ${next}`, failed: true };
}

// cardFileKey names a card by its file, for everything held per card between a
// write and its outcome: a row frame replaces the card's id with vault-api's
// own and a reload puts the file name back, so the id at the click may not be
// the id at the echo or the refusal.
function cardFileKey(kind: CardKind, card: CardModel): string {
  return fileKey(kind, (card as { vault: string }).vault, writeID(card));
}

// CaughtUpCandidate is one optimistic entry a fresh list already agrees with;
// it settles only once the server's pending-write list no longer holds it.
type CaughtUpCandidate = {
  key: string;
  held: () => boolean;
  drop: () => void;
};

export default function App() {
  const [state, setState] = useState<BoardState>(() =>
    parseSearch(window.location.search, readUpcoming(storage())),
  );
  const [vaults, setVaults] = useState<VaultResponse[]>([]);
  const [assigneeOptions, setAssigneeOptions] = useState<{
    named: string[];
    hasUnassigned: boolean;
  }>({ named: [], hasUnassigned: false });
  // loaded holds the last fetched list tagged with the view it was fetched
  // for. The view toggle flips state.view before the new view's fetch lands;
  // tagging the list keeps the previous view's cards from rendering under the
  // new view's kind (task cards shown — and routed — as goals while the slow
  // /api/goals read is in flight).
  const [loaded, setLoaded] = useState<{
    view: BoardState["view"];
    cards: CardModel[];
  } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [sourceUnavailable, setSourceUnavailable] = useState(false);
  const [sourceDegraded, setSourceDegraded] = useState(false);
  const [sourceStarting, setSourceStarting] = useState(false);
  const [unavailableVaults, setUnavailableVaults] = useState<string[]>([]);
  const [indexingVaults, setIndexingVaults] = useState<string[]>([]);
  const [connected, setConnected] = useState(false);
  const [menu, setMenu] = useState<MenuState | null>(null);
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const [session, setSession] = useState<SessionResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [topic, setTopic] = useState<{
    topic: TopicResponse;
    detail: Awaited<ReturnType<typeof api.fetchTopicDetail>> | null;
    error: string | null;
  } | null>(null);
  const [toasts, setToasts] = useState<ToastMessage[]>([]);
  const [metadataOpen, setMetadataOpen] = useState<Set<string>>(new Set());
  // stopping holds the cards whose guarded stop has no answer yet, by file key,
  // each with the token of its latest stop click.
  const [stopping, setStopping] = useState<Map<string, symbol>>(new Map());
  const [now, setNow] = useState(() => new Date());
  const [syncLog, setSyncLog] = useState<SyncEntry[]>([]);
  const [syncNow, setSyncNow] = useState(() => Date.now());

  const pending = useRef(new Map<string, PendingWrite>());
  // expired holds writes whose overlay ran out before the server confirmed
  // them. Under load a write can land after the overlay's TTL; the next read
  // compares the card against these fields and settles the row if the write
  // did land, instead of leaving a landed write marked `timed out`.
  const expired = useRef(new Map<string, ExpiredWrite>());
  // unconfirmed holds writes reported as not confirmed: the card is in the
  // loaded view and still shows vault-api's value, or the server still lists
  // the write as pending. They do not expire by themselves; a row, a load, a
  // new write or a dismiss ends them.
  const unconfirmed = useRef(new Map<string, UnconfirmedWrite>());
  // The linger decision must not blame a lost write while the source is down:
  // the banner already explains the outage. Read through a ref so the interval
  // sees the live banner state.
  const sourceDownRef = useRef(false);
  // The event handlers below run outside render, so they read the live filters
  // and rows through refs the effects keep current rather than through a
  // closure the subscription effect captured once.
  const filtersRef = useRef(state);
  const loadedRef = useRef<{ view: BoardState["view"]; cards: CardModel[] } | null>(null);
  // A refusal can reach the stream before the 202 that queued the write has
  // been handled here, so there is no pending entry yet to drop. The refusal is
  // remembered by key and the 202's optimistic value is then discarded.
  const refused = useRef(new Map<string, number>());
  // Captured before any effect rewrites the address bar, so the persisted
  // vault selection is still restored on a bare load.
  const initialSearch = useRef(window.location.search);
  // The read-back each card's latest flag write is waiting on, by fileKey.
  // A refusal or a newer flag or running write on the card aborts it, so it
  // neither nudges nor reports for a write that never shows.
  const flagWaits = useRef(new Map<string, AbortController>());
  useEffect(() => {
    const waits = flagWaits.current;
    return () => waits.forEach((wait) => wait.abort());
  }, []);
  const toastID = useRef(0);
  const dialogResolve = useRef<((value: unknown) => void) | null>(null);
  const restored = useRef(false);
  // Set once the first vault fetch has had its chance to restore the persisted
  // selection. Until then the persist effect must stay quiet: it runs on mount
  // with an empty selection and would otherwise write [] over the stored one
  // before the async restore can read it.
  const hydrated = useRef(false);
  // The load gate: a separate state so the load effect re-runs once hydration
  // completes. It is not the persist guard — making that guard state would
  // re-run the persist effect on the flip, which on a deep link with no vault
  // param writes persistVaults(storage(), []) and erases the stored selection.
  const [ready, setReady] = useState(false);

  const kind = VIEW_KIND[state.view];
  // cards is the active view's rows only: a list fetched for another view
  // reads as null here, so the board shows its loading state until the new
  // view's fetch resolves.
  // Their defer marks follow the clock: `now` ticks every 30 s, and a changed list
  // is read against the current time.
  const cards = useMemo(
    () =>
      loaded !== null && loaded.view === state.view
        ? withDeferMarks(VIEW_KIND[state.view], loaded.cards, new Date(), state.upcomingHours)
        : null,
    // `now` is only the tick: the marks are read against the time of the render.
    [loaded, state.view, state.upcomingHours, now],
  );

  const addToast = useCallback((message: string, isError = false) => {
    const id = ++toastID.current;
    setToasts((current) => [...current, { id, message, error: isError }]);
    window.setTimeout(
      () => setToasts((current) => current.filter((toast) => toast.id !== id)),
      isError ? 4000 : 2000,
    );
  }, []);

  // Keep the event handlers' refs current without re-subscribing the stream.
  useEffect(() => {
    filtersRef.current = state;
  }, [state]);
  useEffect(() => {
    loadedRef.current = loaded;
  }, [loaded]);
  useEffect(() => {
    sourceDownRef.current = sourceUnavailable || sourceDegraded || sourceStarting;
  }, [sourceUnavailable, sourceDegraded, sourceStarting]);

  // The clock behind the activity-age labels. Thirty seconds is enough for a
  // glanceable age and cheap enough to leave running.
  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 30000);
    return () => window.clearInterval(timer);
  }, []);

  // requestPendingKeys asks the server which writes its overlay still holds as
  // unconfirmed. Requests are chained so at most one is in flight, and a call
  // made after a list arrived starts after any earlier request finished.
  const pendingChain = useRef<Promise<unknown>>(Promise.resolve());
  const requestPendingKeys = useCallback((): Promise<Set<string>> => {
    const next = pendingChain.current.then(() =>
      api.fetchPendingWrites().then((response) => pendingWriteKeys(response.pending_writes)),
    );
    pendingChain.current = next.catch(() => undefined);
    return next;
  }, []);

  // decideLinger asks the server about expired writes whose card agrees or is
  // not in view: one the server still lists as pending becomes unconfirmed,
  // one it no longer lists settles silently. A failed request keeps every entry
  // and restarts its linger, so the next ask is another LINGER_MS away.
  const decideLinger = useCallback(
    async (candidates: { key: string; entry: ExpiredWrite }[]) => {
      let answer: Set<string>;
      try {
        answer = await requestPendingKeys();
      } catch {
        const now = Date.now();
        for (const { key, entry } of candidates) {
          if (expired.current.get(key) === entry) entry.at = now;
        }
        return;
      }
      for (const { key, entry } of candidates) {
        if (expired.current.get(key) !== entry) continue;
        expired.current.delete(key);
        if (lingerVerdict(answer.has(key)) === "unconfirmed") {
          unconfirmed.current.set(key, { fields: entry.fields, card: entry.card });
          setSyncLog((log) => unconfirm(log, key));
        } else {
          setSyncLog((log) => settle(log, key));
        }
      }
    },
    [requestPendingKeys],
  );

  // The sync badge's clock. It runs only while the badge shows something: it
  // ages the rows, ends a write whose overlay expired and whose LINGER_MS ran
  // out with no verdict, and forgets ended rows.
  const syncActive = syncLog.length > 0;
  useEffect(() => {
    if (!syncActive) return;
    const timer = window.setInterval(() => {
      const current = Date.now();
      // An expiry re-reads the board so a write that landed late reconciles.
      if (expirePending(pending.current, expired.current, current)) {
        void loadRef.current();
      }
      if (reloadSkippedRef.current && pending.current.size === 0) {
        reloadSkippedRef.current = false;
        if (loadingRef.current) reloadQueuedRef.current = true;
        else void loadRef.current();
      }
      const ask: { key: string; entry: ExpiredWrite }[] = [];
      for (const [key, entry] of expired.current) {
        // While the source is unavailable, degraded or starting the banner
        // already explains why nothing is confirmed. Restart the linger on
        // every tick so recovery always gets a full LINGER_MS to confirm the
        // write, however short the outage was.
        if (sourceDownRef.current) {
          entry.at = current;
          continue;
        }
        if (current - entry.at < LINGER_MS) continue;
        // The linger is where a write with no verdict finally decides by
        // evidence: a card in the loaded view that still disagrees with the
        // written fields becomes unconfirmed; a card that agrees or is not in
        // view asks the server whether it still holds the write.
        const held = loadedRef.current;
        const card = held
          ? held.cards.find((candidate) => cardFileKey(VIEW_KIND[held.view], candidate) === key)
          : undefined;
        if (!lingerNeedsServer(card, entry.fields)) {
          expired.current.delete(key);
          unconfirmed.current.set(key, { fields: entry.fields, card: entry.card });
          setSyncLog((log) => unconfirm(log, key));
        } else {
          // Restart the linger while the request is in flight so the next tick
          // does not queue the same entry again.
          entry.at = current;
          ask.push({ key, entry });
        }
      }
      if (ask.length > 0) void decideLinger(ask);
      setSyncLog((log) => prune(log, current));
      setSyncNow(current);
    }, 1000);
    return () => window.clearInterval(timer);
  }, [syncActive, decideLinger]);

  // confirmCaughtUp settles the caught-up candidates the server's pending-write
  // list no longer holds, as long as the map still carries the same entry.
  // A failed request settles nothing: the entries stay.
  const confirmCaughtUp = useCallback(async (candidates: CaughtUpCandidate[]) => {
    let answer: Set<string>;
    try {
      answer = await requestPendingKeys();
    } catch {
      return;
    }
    const settled = new Set(settleOnPendingAnswer(candidates.map((candidate) => candidate.key), answer));
    for (const candidate of candidates) {
      if (!settled.has(candidate.key) || !candidate.held()) continue;
      candidate.drop();
      setSyncLog((log) => settle(log, candidate.key));
    }
  }, [requestPendingKeys]);

  // mergePending re-applies every optimistic write onto a freshly fetched list.
  // A caught-up load is not a confirmation on its own: the server's own
  // overlay answers the list with the written value, so the entry settles only
  // once the pending-write list no longer holds it — checked before expiry, so
  // a write that landed late settles rather than lapsing. An expired one that
  // has not landed is dropped so it cannot stick forever.
  const mergePending = useCallback((viewKind: CardKind, list: CardModel[]) => {
    const merged = list.map((card) => ({ ...card }));
    const findCard = (key: string) => merged.find((candidate) => cardFileKey(viewKind, candidate) === key);
    const candidates: CaughtUpCandidate[] = [];
    expired.current.forEach((entry, key) => {
      const card = findCard(key);
      if (card && caughtUp(card, entry.fields)) {
        candidates.push({
          key,
          held: () => expired.current.get(key) === entry,
          drop: () => expired.current.delete(key),
        });
      }
    });
    // An unconfirmed entry ends as soon as the server no longer holds it.
    unconfirmed.current.forEach((entry, key) => {
      const card = findCard(key);
      if (card && caughtUp(card, entry.fields)) {
        candidates.push({
          key,
          held: () => unconfirmed.current.get(key) === entry,
          drop: () => unconfirmed.current.delete(key),
        });
      }
    });
    const now = Date.now();
    pending.current.forEach((entry, key) => {
      const card = findCard(key);
      if (card && caughtUp(card, entry.fields)) {
        candidates.push({
          key,
          held: () => pending.current.get(key) === entry,
          drop: () => pending.current.delete(key),
        });
        return;
      }
      if (entry.until < now) {
        pending.current.delete(key);
        expired.current.set(key, { fields: entry.fields, at: now, card: entry.card });
        return;
      }
      if (card) Object.assign(card, entry.fields);
    });
    // Asked after the list arrived: a write recorded between the two must not
    // be missed.
    if (candidates.length > 0) void confirmCaughtUp(candidates);
    return merged;
  }, [confirmCaughtUp]);

  // loadView fetches only the active view's endpoint, so a deep link to
  // ?view=goals never touches /api/tasks.
  //
  // Every call takes a sequence number and drops its result if a newer load
  // started meanwhile. An SSE wake-up fires a load with no AbortSignal, so
  // without this a slow response for the old filters could land on top of the
  // cards a newer filter already produced.
  const loadSeq = useRef(0);
  // loadingRef is true while a loadView call is in flight. A board wake-up
  // that arrives meanwhile queues one follow-up reload instead of starting a
  // second load: the newer seq would drop the in-flight response, and a
  // stream of wake-ups would keep restarting the fetch so a slow view
  // (/api/goals) never landed.
  const loadingRef = useRef(false);
  const reloadQueuedRef = useRef(false);
  // reloadSkippedRef records a board wake-up that a pending write suppressed
  // while an older edit was still unresolved. That wake-up can be the resync
  // that confirms the older edit, so the reload is made up for later.
  const reloadSkippedRef = useRef(false);
  // readSourceStatus refreshes the banner state from /api/source-status. Its
  // own sequence counter drops an older response so a slow status read cannot
  // overwrite a newer one.
  const statusSeq = useRef(0);
  const readSourceStatus = useCallback(async (signal?: AbortSignal) => {
    const seq = ++statusSeq.current;
    try {
      const status = await api.fetchSourceStatus(signal);
      if (seq !== statusSeq.current) return;
      setSourceUnavailable(status.unavailable);
      setSourceDegraded(Boolean(status.degraded));
      setSourceStarting(Boolean(status.starting));
      setUnavailableVaults(status.unavailable_vaults ?? []);
      setIndexingVaults(status.indexing_vaults ?? []);
    } catch {
      // A failing status endpoint is itself an outage; leave the banner as-is.
    }
  }, []);
  const loadView = useCallback(
    async (signal?: AbortSignal) => {
      const seq = ++loadSeq.current;
      loadingRef.current = true;
      const viewKind = VIEW_KIND[state.view];
      try {
        const query = buildQuery(state);
        const list =
          state.view === "goals"
            ? await api.fetchGoals(query, signal)
            : state.view === "topics"
              ? await api.fetchTopics(query, signal)
              : await api.fetchTasks(query, signal);
        const filtered =
          state.view !== "topics"
            ? list
            : list.filter(
                (card) =>
                  matchesStatus(state.statuses, card as TopicResponse) &&
                  matchesAssignee(state.assignees, card as TopicResponse),
              );
        if (seq !== loadSeq.current) return;
        setLoaded({ view: state.view, cards: mergePending(viewKind, filtered as CardModel[]) });
        setError(null);
      } catch (err) {
        if (seq === loadSeq.current && (err as Error).name !== "AbortError") {
          setError(api.errorText(err));
        }
      }
      await readSourceStatus(signal);
      if (seq !== loadSeq.current) return;
      loadingRef.current = false;
      if (reloadQueuedRef.current) {
        reloadQueuedRef.current = false;
        void loadRef.current();
      }
    },
    // The filter fields are the fetch's inputs; `sort` is deliberately absent —
    // a sort change re-renders from the cards already held.
    [state.view, state.vaults, state.statuses, state.assignees, state.goals, state.liveOnly, state.upcomingHours, mergePending, readSourceStatus],
  );

  const loadRef = useRef(loadView);
  useEffect(() => {
    loadRef.current = loadView;
  }, [loadView]);

  const refreshVaults = useCallback(async () => {
    try {
      const list = await api.fetchVaults();
      setVaults(list);
      if (!restored.current && initialSearch.current === "") {
        restored.current = true;
        const restoredVaults = restoreVaults(
          storage(),
          list.map((vault) => vault.name),
        );
        if (restoredVaults.length > 0) {
          setState((current) =>
            current.vaults.length === 0 ? { ...current, vaults: restoredVaults } : current,
          );
        }
      }
      hydrated.current = true;
    } finally {
      // Open the load gate on the failure path too: a failing or hung
      // /api/vaults must not leave the board permanently unloaded. The persist
      // guard stays closed on failure, so an empty selection cannot overwrite
      // the stored one before a successful vault fetch restores it.
      setReady(true);
    }
  }, []);

  // Bootstrap: vaults and the source-status banner. Vaults gate the persisted
  // selection, so they come first.
  useEffect(() => {
    refreshVaults().catch((err: Error) => setError(err.message));
  }, [refreshVaults]);

  // Assignee options follow the selected vaults.
  useEffect(() => {
    const controller = new AbortController();
    api
      .fetchAssignees(state.vaults, controller.signal)
      .then((options) =>
        setAssigneeOptions({
          named: options.named ?? [],
          hasUnassigned: Boolean(options.has_unassigned),
        }),
      )
      .catch(() => undefined);
    return () => controller.abort();
  }, [state.vaults]);

  // The active view is re-read whenever a filter that reaches the server
  // changes. It waits for hydration: on a bare load the persisted vault
  // selection is restored only after the vault fetch, so loading before then
  // would fetch once with an empty selection and again once the restore lands.
  useEffect(() => {
    if (!ready) return;
    const controller = new AbortController();
    void loadView(controller.signal);
    return () => controller.abort();
  }, [loadView, ready]);

  // Live updates. A `row_changed` patches exactly one row in the store and
  // never re-reads. A `board` wake-up reloads only for a resync/reconnect: a
  // successful write also emits one, so reloading on it while a write is
  // pending would issue a /api/tasks read after every write. A write_failed
  // event drops the refused write's pending overlay before the re-read, so the
  // card returns to the value the file still holds.
  useEffect(() => {
    return api.subscribeBoard(
      () => {
        // Prune expired pending entries before gating: a write whose row_changed
        // never arrived must not hold the gate shut forever.
        expirePending(pending.current, expired.current, Date.now());
        if (pending.current.size > 0) {
          // A pending write suppresses the row reload, but the banner state
          // still changes during an outage and must be re-read.
          void readSourceStatus();
          if (expired.current.size > 0 || unconfirmed.current.size > 0) reloadSkippedRef.current = true;
          return;
        }
        if (loadingRef.current) {
          reloadQueuedRef.current = true;
          return;
        }
        void loadRef.current();
      },
      setConnected,
      (failure) => {
        // A mutation route carries the file name (writeID), not the row's UUID,
        // so the refusal names the file. Resolve it back to the card's key.
        const named = loadedRef.current?.cards.find(
          (candidate) =>
            (candidate as { vault: string }).vault === failure.vault &&
            (cardKey(failure.item_kind, candidate) === failure.task_id || writeID(candidate) === failure.task_id),
        );
        const key = named
          ? cardFileKey(failure.item_kind, named)
          : fileKey(failure.item_kind, failure.vault, failure.task_id);
        // A refusal for a write whose overlay already expired, or that was
        // already reported unconfirmed, is that write's answer, not one racing
        // ahead of a 202 — never park it in `refused`.
        const wasPending = pending.current.delete(key);
        const wasExpired = expired.current.delete(key);
        const wasUnconfirmed = unconfirmed.current.delete(key);
        if (!wasPending && !wasExpired && !wasUnconfirmed) refused.current.set(key, Date.now());
        flagWaits.current.get(key)?.abort();
        const failedTitle = named ? cardTitle(named) : failure.task_id;
        setSyncLog((log) => fail(log, key, failedTitle, failure.reason, Date.now()));
        addToast(`Write failed: ${failure.reason}`, true);
        void loadRef.current();
      },
      (change) => {
        // A late frame settles an entry whose card is no longer in the loaded
        // view (another view open, or the card filtered out), matched against
        // the card as clicked. A disagreeing frame changes nothing here; the
        // loaded-row path below handles its own card.
        if (!change.deleted) {
          for (const entries of [pending.current, expired.current, unconfirmed.current]) {
            for (const [key, entry] of entries) {
              if (!entry.card || !rowMatchesChange(entry.card, change)) continue;
              const updated = applyRowChange([entry.card], change)[0];
              if (!updated || !caughtUp(updated, entry.fields)) continue;
              entries.delete(key);
              setSyncLog((log) => settle(log, key));
            }
          }
        }
        const filters = filtersRef.current;
        if (change.kind !== kindOfView(filters.view)) return;
        // A frame for the active view is patched only once that view's list is
        // the loaded one; during a view switch the previous view's list is
        // still held and must not receive it.
        const held = loadedRef.current;
        if (held === null || held.view !== filters.view) return;

        // Resolve the row the change names by id + path, which is stable across
        // a vault_name override (the event's vault is raw, the row's is display).
        const row = held.cards.find((candidate) => rowMatchesChange(candidate, change));

        if (change.deleted) {
          if (row) {
            setLoaded((current) =>
              current && current.view === filters.view
                ? { ...current, cards: applyRowChange(current.cards, change) }
                : current,
            );
          }
          return;
        }

        if (row) {
          const changedKey = cardFileKey(change.kind, row);
          // A frame that disagrees with an unsettled write is that write's own
          // echo arriving late or out of order (the 202 is applied before the
          // file is written, so two quick toggles can be answered out of
          // sequence). Applying it would revert the value the operator just
          // set, so the overlay's fields win and the entry stays until an
          // agreeing frame or its TTL ends it. An `expired` entry is not
          // protected: its overlay already ran out, and the frame is the newer
          // truth.
          const overlay = pending.current.get(changedKey);
          let updated = applyRowChange([row], change)[0];
          if (overlay && !caughtUp(updated, overlay.fields)) {
            updated = { ...updated, ...overlay.fields } as CardModel;
          } else {
            // Dropping an entry must also settle its badge row: the entry is
            // what the linger clock settles from, so a row left behind would
            // read `waiting` until a page reload. A frame that disagrees with
            // an expired write keeps the entry, and the linger ends the row.
            const lapsed = expired.current.get(changedKey);
            if (overlay || (lapsed && caughtUp(updated, lapsed.fields))) {
              pending.current.delete(changedKey);
              expired.current.delete(changedKey);
              setSyncLog((log) => settle(log, changedKey));
            }
          }
          // An unconfirmed entry ends when a later row shows the written values.
          const reported = unconfirmed.current.get(changedKey);
          if (reported && caughtUp(updated, reported.fields)) {
            unconfirmed.current.delete(changedKey);
            setSyncLog((log) => settle(log, changedKey));
          }
          // Gate the row the frame would produce through the same predicate the
          // fetch uses. A row that no longer matches must leave the store, not
          // stay on screen stale.
          if (!matchesBoardFilters(updated, filters)) {
            setLoaded((current) =>
              current && current.view === filters.view
                ? { ...current, cards: applyRowChange(current.cards, { ...change, deleted: true }) }
                : current,
            );
            return;
          }
          setLoaded((current) =>
            current && current.view === filters.view
              ? {
                  ...current,
                  cards: current.cards.map((candidate) =>
                    cardFileKey(change.kind, candidate) === changedKey ? updated : candidate,
                  ),
                }
              : current,
          );
          return;
        }

        // Insert only a row the open view would have fetched.
        const inserted = applyRowChange([], change)[0];
        if (!matchesBoardFilters(inserted, filters)) return;
        setLoaded((current) =>
          current && current.view === filters.view
            ? { ...current, cards: applyRowChange(current.cards, change) }
            : current,
        );
      },
    );
  }, [addToast, readSourceStatus]);

  // Keep the address bar and the persisted controls in step with the state.
  useEffect(() => {
    const search = buildSearch(state);
    window.history.replaceState({}, "", search === "" ? window.location.pathname : search);
    if (hydrated.current) persistVaults(storage(), state.vaults);
    const store = storage();
    if (store) store.setItem("upcomingHours", String(state.upcomingHours));
  }, [state]);

  const onChange = useCallback((patch: Partial<BoardState>) => {
    setState((current) => ({ ...current, ...patch }));
  }, []);

  // optimistic renders a queued write at once and holds it as a pending
  // overlay until a read or frame agrees with it.
  const optimistic = useCallback((viewKind: CardKind, card: CardModel, fields: Record<string, unknown>) => {
    const key = cardFileKey(viewKind, card);
    const refusedAt = refused.current.get(key);
    refused.current.delete(key);
    // The write this 202 queued was already refused: render nothing, the card
    // keeps the value the file still holds.
    if (refusedAt !== undefined && Date.now() - refusedAt < REFUSAL_RACE_MS) return;
    // Carry every field an earlier unsettled write still holds, so a new edit
    // does not lose the older one behind it. The new write's value wins per
    // field; an unconfirmed entry is deliberately not a source.
    const prior = pending.current.get(key)?.fields ?? expired.current.get(key)?.fields ?? {};
    const carried = Object.entries(prior).filter(
      ([field]) => WANTED_FIELDS.has(field) || WRITE_FIELDS.has(field),
    );
    // A new write to the card replaces any unconfirmed report of an earlier
    // one, and its expired entry: the old linger must not decide this write.
    unconfirmed.current.delete(key);
    expired.current.delete(key);
    pending.current.set(key, {
      fields: { ...Object.fromEntries(carried), ...fields },
      until: Date.now() + 30000,
      card,
    });
    // The badge counts the write until its own echo lands: the 202 means the
    // write is accepted and queued, but the file has not been rewritten yet, so
    // the operator still has a pending action to see. The entry leaves on the
    // agreeing row_changed, or when a load's pending-writes answer drops it —
    // never as a failure, which only a write_failed frame reports.
    if (Object.keys(fields).some((field) => WRITE_FIELDS.has(field))) {
      const shown = Object.fromEntries(
        [...carried, ...Object.entries(fields)].filter(
          ([field]) => WRITE_FIELDS.has(field) || field === "running",
        ),
      );
      setSyncLog((log) => addWaiting(log, key, cardTitle(card), shown, Date.now()));
    }
    setLoaded((current) =>
      current && kindOfView(current.view) === viewKind
        ? {
            ...current,
            cards: current.cards.map((candidate) =>
              cardFileKey(viewKind, candidate) === key ? { ...candidate, ...fields } : candidate,
            ),
          }
        : current,
    );
  }, []);

  // dismissSync ends an unconfirmed report the operator has acknowledged.
  const dismissSync = useCallback((key: string) => {
    unconfirmed.current.delete(key);
    expired.current.delete(key);
    setSyncLog((log) => dismiss(log, key));
  }, []);

  const ask = useCallback(<T,>(next: Dialog): Promise<T> => {
    return new Promise<T>((resolve) => {
      dialogResolve.current = resolve as (value: unknown) => void;
      setDialog(next);
    });
  }, []);

  const resolveDialog = useCallback((value: unknown) => {
    const resolve = dialogResolve.current;
    dialogResolve.current = null;
    setDialog(null);
    resolve?.(value);
  }, []);

  const vaultOf = (card: CardModel) => (card as { vault: string }).vault;

  // toggleSession is the card's session toggle: it writes only the page's
  // `running` field (the wanted state, through vault-api), waits for the write
  // to land on the page, and then nudges claude-wrapper's reconcile endpoint.
  // The fleet decides whether to open, close or leave the row alone.
  const toggleSession = useCallback(
    async (viewKind: CardKind, card: CardModel, next: boolean) => {
      const id = (card as { id: string }).id;
      if (id.startsWith("-")) {
        addToast("Invalid id", true);
        return;
      }
      const route = routeFor(viewKind);
      try {
        const result = await api.updateRunning(route, writeID(card), vaultOf(card), next);
        optimistic(viewKind, card, { running: result.running, running_set: true });
        flagWaits.current.get(cardFileKey(viewKind, card))?.abort();
      } catch (err) {
        addToast(api.errorText(err), true);
        return;
      }
      await waitForRunning(
        (signal) => api.fetchRunning(route, writeID(card), vaultOf(card), signal),
        next,
      );
      try {
        const reconciled = await api.reconcileSession(route, writeID(card), vaultOf(card));
        const refused = reconciled.result.startsWith("refused:");
        addToast(reconcileToast(reconciled), refused);
      } catch (err) {
        addToast(api.errorText(err), true);
      } finally {
        await loadRef.current();
      }
    },
    [addToast, optimistic],
  );

  // forceClose kills the session without the fleet's guards. The menu entry asks
  // first; the card's Force stop button does not, being the second press already.
  // `running: false` is written first, because a page still asking for a run has
  // its session reopened by the next tick, and then the reconcile nudge carries
  // the one-shot `now` flag: the fleet force-closes the session mid-turn and
  // vault-ui decides nothing about sessions. The running route answers 202
  // before the vault file is rewritten, so the page is read back until it shows
  // `running: false` before the nudge is sent; a nudge sent before the write
  // lands reads the page as `running: true` and answers noop ("already live").
  // A failed or unconfirmed write must not keep a runaway session alive, so the
  // nudge is sent either way and the toast says so.
  const forceClose = useCallback(
    async (viewKind: CardKind, card: CardModel, confirmFirst: boolean) => {
      if (confirmFirst && !(await ask<boolean>({ type: "force_close", title: cardTitle(card) }))) return;
      const route = routeFor(viewKind);
      let writeError = "";
      try {
        const written = await api.updateRunning(route, writeID(card), vaultOf(card), false);
        optimistic(viewKind, card, { running: written.running, running_set: true });
        flagWaits.current.get(cardFileKey(viewKind, card))?.abort();
      } catch (err) {
        writeError = api.errorText(err);
      }
      let landed = false;
      if (writeError === "") {
        landed = await waitForRunningFalse((signal) =>
          api.fetchRunning(route, writeID(card), vaultOf(card), signal),
        );
      }
      try {
        const reconciled = await api.reconcileSession(route, writeID(card), vaultOf(card), { now: true });
        if (reconciled.result.startsWith("refused:")) {
          addToast(
            `Not closed: ${reconciled.detail || reconciled.result.slice("refused:".length)}`,
            true,
          );
        } else if (writeError !== "") {
          addToast(`Session closed, but the page still asks for a run and may reopen it: ${writeError}`, true);
        } else if (!landed) {
          addToast("Session closed, but the page still asks for a run and may reopen it: the page write did not land in time", true);
        } else {
          addToast("Session closed");
        }
      } catch (err) {
        addToast(api.errorText(err), true);
      } finally {
        void loadRef.current();
      }
    },
    [addToast, ask, optimistic],
  );


  // setMode is the card's mode control: it writes the page's `mode` field (the
  // wanted mode, through vault-api), with `running: true` for a live session whose
  // page does not say whether it should run, waits for the write to land on the
  // page, and then nudges claude-wrapper's reconcile endpoint. The fleet
  // switches a live session to the wanted mode; the board decides nothing.
  const setMode = useCallback(
    async (viewKind: CardKind, card: CardModel, next: "headless" | "interactive") => {
      const id = (card as { id: string }).id;
      if (id.startsWith("-")) {
        addToast("Invalid id", true);
        return;
      }
      const route = routeFor(viewKind);
      try {
        const result = await api.updateMode(
          route,
          writeID(card),
          vaultOf(card),
          next,
          switchNeedsRunning(card),
        );
        optimistic(viewKind, card, { mode: result.mode });
      } catch (err) {
        addToast(api.errorText(err), true);
        return;
      }
      await waitForMode(
        (signal) => api.fetchRunning(route, writeID(card), vaultOf(card), signal),
        next,
      );
      try {
        const reconciled = await api.reconcileSession(route, writeID(card), vaultOf(card));
        const live = (card as { session_state?: string }).session_state === "live";
        const toast = modeSwitchToast(reconciled, next, live);
        addToast(toast.text, toast.failed);
      } catch (err) {
        addToast(api.errorText(err), true);
      } finally {
        void loadRef.current();
      }
    },
    [addToast, optimistic],
  );

  const jump = useCallback(
    async (viewKind: CardKind, card: CardModel) => {
      const id = (card as { id: string }).id;
      if (id.startsWith("-")) {
        addToast("Invalid id", true);
        return;
      }
      try {
        await api.jumpToPane(routeFor(viewKind), id, vaultOf(card));
      } catch (err) {
        addToast(api.errorText(err), true);
      }
    },
    [addToast],
  );

  // sessionTab reports whether claude-wrapper opened or closed the tab, so the card
  // can hold its buttons until the board shows the new state.
  const sessionTab = useCallback(
    async (viewKind: CardKind, card: CardModel, action: "attach" | "detach") => {
      const id = writeID(card);
      if (id.startsWith("-")) {
        addToast("Invalid id", true);
        return false;
      }
      try {
        await api.sessionTab(routeFor(viewKind), id, action, vaultOf(card));
        addToast(
          action === "attach"
            ? "The session is open in a terminal tab"
            : "Tab closed. The session keeps running.",
        );
        return true;
      } catch (err) {
        addToast(api.errorText(err), true);
        return false;
      }
    },
    [addToast],
  );

  // writeFlag queues one flag write and shows it on the card. With `landed` it
  // then reads the page back until the write shows and nudges the reconcile; a
  // write that is refused, superseded or not seen in time sends no nudge.
  const writeFlag = useCallback(
    async (
      viewKind: CardKind,
      card: CardModel,
      write: () => Promise<Record<string, unknown>>,
      landed?: PageWriteMatcher,
    ) => {
      const route = routeFor(viewKind);
      const key = cardFileKey(viewKind, card);
      flagWaits.current.get(key)?.abort();
      const wait = new AbortController();
      flagWaits.current.set(key, wait);
      try {
        optimistic(viewKind, card, await write());
        if (!landed) return;
        const seen = await waitForPageWrite(
          (signal) => api.fetchRunning(route, writeID(card), vaultOf(card), signal),
          landed,
          { signal: wait.signal },
        );
        if (wait.signal.aborted) return;
        if (seen) {
          const reconciled = await api.reconcileSession(route, writeID(card), vaultOf(card));
          addToast(reconcileToast(reconciled), reconciled.result.startsWith("refused:"));
        } else {
          addToast("The page write did not land in time, so the fleet was not asked to act on it", true);
        }
        await loadRef.current();
      } catch (err) {
        addToast(api.errorText(err), true);
      } finally {
        if (flagWaits.current.get(key) === wait) flagWaits.current.delete(key);
      }
    },
    [addToast, optimistic],
  );

  // toggleFlag sets or clears the flag. Setting it is the operator's "this
  // should run": vault-api writes `running: true` with it, and the fleet is
  // nudged the way Start does. On a finished page it writes only the flag, and
  // clearing it always does: neither touches `running` or nudges.
  const toggleFlag = useCallback(
    async (viewKind: CardKind, card: CardModel) => {
      const next = !(card as { flag?: boolean }).flag;
      const runs = next && !isTerminal((card as { status?: string }).status);
      const write = async () => {
        await api.updateFlag(routeFor(viewKind), writeID(card), next, vaultOf(card));
        return {
          flag: next,
          flag_set_by: next ? "operator" : "",
          ...(runs ? { running: true, running_set: true } : {}),
        };
      };
      await writeFlag(viewKind, card, write, runs ? flagLanded : undefined);
    },
    [writeFlag],
  );

  // unflagAndStop is the Stop of an operator-flagged card: the flag alone keeps
  // the row wanted, so one page write clears it and sets `running: false`.
  const unflagAndStop = useCallback(
    async (viewKind: CardKind, card: CardModel) => {
      const write = async () => {
        await api.unflagAndStop(routeFor(viewKind), writeID(card), vaultOf(card));
        return { flag: false, flag_set_by: "", running: false, running_set: true };
      };
      await writeFlag(viewKind, card, write, unflagStopLanded);
    },
    [writeFlag],
  );

  // guardedStop runs the guarded stop and marks the card until the fleet answered
  // and the board reloaded. The page write shows `running: false` at once, so
  // without the mark the button would offer Force stop before the guarded close
  // was even asked for.
  const guardedStop = useCallback(
    async (viewKind: CardKind, card: CardModel) => {
      const key = cardFileKey(viewKind, card);
      const token = Symbol(key);
      setStopping((current) => new Map(current).set(key, token));
      try {
        await (operatorFlagged(card) ? unflagAndStop(viewKind, card) : toggleSession(viewKind, card, false));
      } finally {
        setStopping((current) => {
          if (current.get(key) !== token) return current;
          const next = new Map(current);
          next.delete(key);
          return next;
        });
      }
    },
    [toggleSession, unflagAndStop],
  );

  const assign = useCallback(
    async (viewKind: CardKind, card: CardModel) => {
      try {
        const result = await api.assignToMe(routeFor(viewKind), writeID(card), vaultOf(card));
        optimistic(viewKind, card, { assignee: result.assignee });
      } catch (err) {
        addToast(api.errorText(err), true);
      }
    },
    [addToast, optimistic],
  );

  const filterByAssignee = useCallback(
    (assignee: string) => {
      setState((current) => {
        const selected = new Set(current.assignees);
        if (selected.has(assignee)) selected.delete(assignee);
        else selected.add(assignee);
        return { ...current, assignees: Array.from(selected) };
      });
    },
    [],
  );

  // The id of the topic whose detail is being shown; cleared on close so an
  // in-flight detail response cannot reopen the modal.
  const openTopicID = useRef<string | null>(null);
  const openTopic = useCallback(
    async (viewKind: CardKind, card: CardModel) => {
      if (viewKind !== "topic") return;
      const topicCard = card as TopicResponse;
      // The detail fetch outlives the modal: closing it must not be undone by
      // a response that was already in flight, so the open id is the token.
      openTopicID.current = topicCard.id;
      setTopic({ topic: topicCard, detail: null, error: null });
      try {
        const detail = await api.fetchTopicDetail(topicCard.id, topicCard.vault);
        if (openTopicID.current !== topicCard.id) return;
        setTopic({ topic: topicCard, detail, error: null });
      } catch (err) {
        if (openTopicID.current !== topicCard.id) return;
        setTopic({ topic: topicCard, detail: null, error: api.errorText(err) });
      }
    },
    [],
  );

  const navigateToBlocker = useCallback(
    (viewKind: CardKind, name: string) => {
      document.querySelectorAll(".blocked-target").forEach((el) => el.classList.remove("blocked-target"));
      const attribute = viewKind === "goal" ? "goalId" : viewKind === "topic" ? "topicId" : "taskId";
      let found = false;
      document.querySelectorAll(".task-card").forEach((el) => {
        const dataset = (el as HTMLElement).dataset as Record<string, string | undefined>;
        if (!found && dataset[attribute] === name) {
          el.classList.add("blocked-target");
          el.scrollIntoView({ block: "center" });
          found = true;
        }
      });
      if (!found) addToast(`Blocker not on the board: ${name}`, true);
    },
    [addToast],
  );

  const patchStatus = useCallback(
    async (
      viewKind: CardKind,
      card: CardModel,
      status: string,
      message: string,
      closeOut?: ReasonResult,
    ) => {
      try {
        const result = await api.updateStatus(
          routeFor(viewKind),
          writeID(card),
          status,
          vaultOf(card),
          closeOut ? { reason: closeOut.reason, gate_successor: closeOut.gate_successor } : undefined,
        );
        addToast(message);
        optimistic(viewKind, card, { status: result.new_status });
      } catch (err) {
        addToast(api.errorText(err), true);
      }
    },
    [addToast, optimistic],
  );

  const runTaskCommand = useCallback(
    async (card: CardModel, action: "complete_task" | "defer_task") => {
      setLoading(true);
      try {
        const data = await api.executeCommand(
          "tasks",
          writeID(card),
          action === "complete_task" ? "complete-task" : "defer-task",
          vaultOf(card),
        );
        setLoading(false);
        if (!data.session_id) {
          if (!data.success || data.error) addToast(data.error || "Command failed", true);
          else {
            addToast(action === "defer_task" ? "Task deferred" : "Task completed");
            void loadRef.current();
          }
          return;
        }
        setSession(data);
      } catch (err) {
        setLoading(false);
        addToast(api.errorText(err), true);
      }
    },
    [addToast],
  );

  const dispatchMenu = useCallback(
    async (viewKind: CardKind, card: CardModel, action: MenuAction) => {
      setMenu(null);
      switch (action) {
        case "toggle_metadata": {
          const key = cardKey(viewKind, card);
          setMetadataOpen((open) => {
            const next = new Set(open);
            if (!next.delete(key)) next.add(key);
            return next;
          });
          return;
        }
        case "force_close":
          await forceClose(viewKind, card, true);
          return;
        case "switch_mode": {
          const next = switchTarget(card);
          if (next) await setMode(viewKind, card, next);
          return;
        }
        case "clear_session": {
          try {
            await api.clearSession(routeFor(viewKind), writeID(card), vaultOf(card));
            optimistic(viewKind, card, {
              claude_session_id: null,
              claude_session_host: null,
              claude_session_started: null,
            });
          } catch (err) {
            addToast(api.errorText(err), true);
          }
          return;
        }
        case "complete_goal":
        case "defer_goal": {
          try {
            await api.executeCommand(
              "goals",
              writeID(card),
              action === "complete_goal" ? "complete-goal" : "defer-goal",
              vaultOf(card),
            );
            addToast(action === "complete_goal" ? "Goal completed" : "Goal deferred to tomorrow");
            void loadRef.current();
          } catch (err) {
            addToast(api.errorText(err), true);
          }
          return;
        }
        case "complete_topic":
        case "defer_topic": {
          try {
            await api.executeCommand(
              "topics",
              writeID(card),
              action === "complete_topic" ? "complete-topic" : "defer-topic",
              vaultOf(card),
            );
            addToast(action === "complete_topic" ? "Topic completed" : "Topic deferred to tomorrow");
            void loadRef.current();
          } catch (err) {
            addToast(api.errorText(err), true);
          }
          return;
        }
        case "abort_goal":
        case "abort_topic":
        case "abort_task": {
          const verbKind = action === "abort_goal" ? "goal" : action === "abort_topic" ? "topic" : "task";
          const closeOut = await ask<ReasonResult | null>({ type: "reason", kind: verbKind, verb: "abort" });
          if (closeOut === null) return;
          await patchStatus(
            verbKind,
            card,
            "aborted",
            `${kindLabel(verbKind)} aborted`,
            closeOut,
          );
          return;
        }
        case "hold_goal":
          await patchStatus("goal", card, "hold", "Goal on hold");
          return;
        case "resume_goal":
          await patchStatus("goal", card, "in_progress", "Goal resumed");
          return;
        case "hold_topic":
          await patchStatus("topic", card, "hold", "Topic on hold");
          return;
        case "resume_topic":
          await patchStatus("topic", card, "in_progress", "Topic resumed");
          return;
        case "hold_task":
          await patchStatus("task", card, "hold", "Task on hold");
          return;
        case "resume_task":
          await patchStatus("task", card, "in_progress", "Task resumed");
          return;
        case "complete_task":
        case "defer_task":
          await runTaskCommand(card, action);
          return;
      }
    },
    [addToast, ask, forceClose, optimistic, patchStatus, runTaskCommand, setMode],
  );

  // A drop writes a phase. Dropping a todo item into Planning is the
  // operator's approval, so it asks first and may carry answers — for a task
  // only, since only a task carries open questions. The gesture is the same
  // for all three kinds; only the route and the approve command differ, and
  // the kind names both.
  const dropPhase = useCallback(
    async (kind: CardKind, itemID: string, vault: string, phase: string) => {
      const card = cards?.find(
        (candidate) => cardKey(kind, candidate) === itemKey(kind, vault, itemID),
      );
      if (!card) {
        addToast("Item not found", true);
        return;
      }
      let answers: ApproveResult["answers"] = [];
      // A card with no phase renders in Todo, so the drop is the same approval.
      // A finished card is excluded: approving it would pair a terminal status
      // with a planning phase, which the server refuses anyway.
      const cardPhase = (card as { phase?: string }).phase;
      const cardStatus = (card as { status?: string }).status;
      // Tasks only: a goal or topic with no phase is written by the plain phase
      // path, and its approve endpoint still requires a literal todo.
      const inInbox = cardPhase === "todo" || (kind === "task" && isInboxPhase(cardPhase, cardStatus));
      if (phase === "planning" && inInbox) {
        const questions = ((card as { open_questions?: { index: number; text: string }[] }).open_questions ?? []);
        const approval = await ask<ApproveResult | null>({ type: "approve", kind, questions });
        if (approval === null) return;
        answers = approval.answers;
      }
      try {
        const result = await api.updatePhase(routeFor(kind), writeID(card), phase, vaultOf(card), answers);
        optimistic(kind, card, { phase: result.phase });
      } catch (err) {
        addToast(api.errorText(err), true);
      }
    },
    [addToast, ask, cards, optimistic],
  );

  const refresh = useCallback(async () => {
    try {
      const result = (await api.reloadConfig()) as { vaults?: unknown[] };
      await refreshVaults();
      await loadRef.current();
      const options = await api.fetchAssignees(state.vaults);
      setAssigneeOptions({ named: options.named ?? [], hasUnassigned: Boolean(options.has_unassigned) });
      addToast(`Config reloaded — ${result.vaults?.length ?? 0} vaults`);
    } catch (err) {
      addToast(api.errorText(err), true);
      await loadRef.current();
    }
  }, [addToast, refreshVaults, state.vaults]);

  const actions: CardActions = useMemo(
    () => ({
      onToggleSession: (viewKind, card, run) =>
        void (run ? toggleSession(viewKind, card, true) : guardedStop(viewKind, card)),
      onForceStop: (viewKind, card) => void forceClose(viewKind, card, false),
      onJump: (viewKind, card) => void jump(viewKind, card),
      onSessionTab: sessionTab,
      onFlag: (viewKind, card) => void toggleFlag(viewKind, card),
      onMenu: (viewKind, card, anchor) => setMenu({ kind: viewKind, card, anchor }),
      onAssign: (viewKind, card) => void assign(viewKind, card),
      onAssigneeFilter: filterByAssignee,
      onDetail: (viewKind, card) => void openTopic(viewKind, card),
      onBlocker: navigateToBlocker,
      onSetMode: (viewKind, card, mode) => void setMode(viewKind, card, mode),
    }),
    [assign, filterByAssignee, forceClose, jump, navigateToBlocker, openTopic, sessionTab, setMode, guardedStop, toggleFlag, toggleSession],
  );

  const noSource =
    state.vaults.length > 0 &&
    vaults.some((vault) => state.vaults.includes(vault.name) && vault.source === false);
  const unserved = vaults
    .filter((vault) => state.vaults.includes(vault.name) && vault.source === false)
    .map((vault) => vault.name);

  // humanCount is what the Human chip shows: the rows on the board that declare
  // `role: human`. It counts the loaded list, so it moves with the vault/status
  // selection exactly as the cards do.
  const humanCount = (cards ?? []).filter(
    (card) => (card as { role?: string }).role === "human",
  ).length;

  // The role filter is applied at render, not in the fetch: the endpoint carries
  // no role parameter, and the rows are already in hand. Filtering inside the
  // fetch would make the chip a no-op until the next reload — the fetch only
  // re-runs when its own query inputs change.
  const visibleCards = useMemo(
    () => (cards ?? []).filter((card) => matchesBoardFilters(card, state)),
    [cards, state],
  );

  const closeTopic = useCallback(() => {
    openTopicID.current = null;
    setTopic(null);
  }, []);

  return (
    <>
      <div
        id="vault-api-unavailable"
        className={`banner${sourceUnavailable && !sourceStarting ? "" : " hidden"}`}
        data-testid="vault-api-unavailable"
      >
        vault-api unavailable — showing last-known data
      </div>
      <div
        id="vault-api-degraded"
        className={`banner banner-warn${sourceDegraded && !sourceUnavailable ? "" : " hidden"}`}
        data-testid="vault-api-degraded"
      >
        vault-api slow or reconnecting — showing last-known data
      </div>
      <div
        id="vault-api-starting"
        className={`banner banner-warn${sourceUnavailable && sourceStarting ? "" : " hidden"}`}
        data-testid="vault-api-starting"
      >
        vault-api starting — building its index, showing last-known data
      </div>
      <div
        id="vault-api-vault-unavailable"
        className={`banner${unavailableVaults.length > 0 ? "" : " hidden"}`}
        data-testid="vault-api-vault-unavailable"
      >
        {unavailableVaults.length === 1
          ? `vault-api cannot read vault "${unavailableVaults[0]}" — its index is unavailable`
          : `vault-api cannot read vaults ${unavailableVaults.map((name) => `"${name}"`).join(", ")} — their indexes are unavailable`}
      </div>
      <div
        id="vault-api-vault-indexing"
        className={`banner banner-info${indexingVaults.length > 0 ? "" : " hidden"}`}
        data-testid="vault-api-vault-indexing"
      >
        {indexingVaults.length === 1
          ? `Indexing vault "${indexingVaults[0]}" — its cards appear when this finishes`
          : `Indexing vaults ${indexingVaults.map((name) => `"${name}"`).join(", ")} — their cards appear when this finishes`}
      </div>
      <div id="vault-no-source" className={`banner${noSource ? "" : " hidden"}`} data-testid="vault-no-source">
        {unserved.length === 1
          ? `No source for vault "${unserved[0]}" — the board cannot serve it`
          : `No source for vaults ${unserved.map((name) => `"${name}"`).join(", ")} — the board cannot serve them`}
      </div>

      <div className="app">
        <Toolbar
          state={state}
          vaults={vaults}
          assigneeOptions={assigneeOptions}
          humanCount={humanCount}
          connected={connected}
          syncSlot={<SyncIndicator log={syncLog} now={syncNow} onDismiss={dismissSync} />}
          onChange={onChange}
          onRefresh={() => void refresh()}
        />

        {error !== null && cards === null && <p className="err">Could not read the board: {error}</p>}
        {cards === null && error === null && <p className="subtitle">Loading…</p>}
        {cards !== null && (
          <Board
            kind={kind}
            cards={visibleCards}
            sort={state.sort}
            actions={actions}
            now={now}
            metadataOpen={metadataOpen}
            isStopping={(card) => stopping.has(cardFileKey(kind, card))}
            activeAssignees={state.assignees}
            onDropPhase={(itemID, vault, phase) => void dropPhase(kind, itemID, vault, phase)}
          />
        )}
      </div>

      {menu && (
        <Menu
          state={menu}
          showsMetadata={metadataOpen.has(cardKey(menu.kind, menu.card))}
          onClose={() => setMenu(null)}
          onSelect={(action) => void dispatchMenu(menu.kind, menu.card, action)}
        />
      )}

      {dialog?.type === "force_close" && (
        <ForceCloseModal title={dialog.title} onResolve={(confirmed) => resolveDialog(confirmed)} />
      )}
      {dialog?.type === "reason" && <ReasonModal dialog={dialog} onResolve={(result) => resolveDialog(result)} />}
      {dialog?.type === "approve" && <ApproveModal dialog={dialog} onResolve={(result) => resolveDialog(result)} />}
      {session && <SessionModal session={session} onClose={() => setSession(null)} />}
      {loading && <LoadingModal onClose={() => setLoading(false)} />}
      {topic && (
        <TopicModal
          topic={topic.topic}
          detail={topic.detail}
          error={topic.error}
          onClose={closeTopic}
          onNavigate={(view) => {
            closeTopic();
            onChange({ view });
          }}
        />
      )}

      <Toasts toasts={toasts} />
    </>
  );
}

// The generated types are referenced by the fetchers' return values; keep the
// imports honest without an unused-import error.
export type BoardTypes = TaskResponse | GoalResponse | TopicResponse | CardModel | SortKey | VaultResponse;
