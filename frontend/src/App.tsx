import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import * as api from "./api";
import Board from "./components/Board";
import Menu, { type MenuAction, type MenuState } from "./components/Menu";
import {
  ApproveModal,
  type ApproveResult,
  type Dialog,
  LoadingModal,
  ReasonModal,
  type ReasonResult,
  SessionModal,
  TakeOverModal,
  TopicModal,
  Toasts,
  type ToastMessage,
} from "./components/Dialogs";
import type { CardActions } from "./components/Card";
import SyncIndicator from "./components/SyncIndicator";
import Toolbar from "./components/Toolbar";
import { addWaiting, fail, LINGER_MS, prune, settle, type SyncEntry } from "./syncLog";
import { caughtUp, expirePending } from "./pendingWrites";
import type { Card as CardModel, CardKind, SortKey } from "./model";
import { cardKey, cardTitle, isInboxPhase, itemKey, kindLabel, matchesAssignee, matchesBoardFilters, matchesStatus, routeFor, writeID } from "./model";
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
  const [sourceStarting, setSourceStarting] = useState(false);
  const [unavailableVaults, setUnavailableVaults] = useState<string[]>([]);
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
  const [starting, setStarting] = useState<Set<string>>(new Set());
  const [now, setNow] = useState(() => new Date());
  const [syncLog, setSyncLog] = useState<SyncEntry[]>([]);
  const [syncNow, setSyncNow] = useState(() => Date.now());

  const pending = useRef(new Map<string, { fields: Record<string, unknown>; until: number }>());
  // expired holds writes whose overlay ran out before the server confirmed
  // them. Under load a write can land after the overlay's TTL; the next read
  // compares the card against these fields and settles the row if the write
  // did land, instead of leaving a landed write marked `timed out`.
  const expired = useRef(new Map<string, { fields: Record<string, unknown>; at: number }>());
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
  const cards = loaded !== null && loaded.view === state.view ? loaded.cards : null;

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

  // The clock behind the activity-age labels. Thirty seconds is enough for a
  // glanceable age and cheap enough to leave running.
  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 30000);
    return () => window.clearInterval(timer);
  }, []);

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
      for (const [key, entry] of expired.current) {
        if (current - entry.at >= LINGER_MS) {
          expired.current.delete(key);
          // The linger is where a write with no verdict finally stops claiming
          // the row. Nothing else ends it: the overlay's expiry deliberately
          // leaves the row `waiting`, and prune keeps `waiting` rows forever.
          setSyncLog((log) => settle(log, key));
        }
      }
      setSyncLog((log) => prune(log, current));
      setSyncNow(current);
    }, 1000);
    return () => window.clearInterval(timer);
  }, [syncActive]);

  // mergePending re-applies every optimistic write onto a freshly fetched list.
  // An entry the server has caught up with is dropped — checked before expiry,
  // so a write that landed late settles rather than lapsing. An expired one
  // that has not landed is dropped so it cannot stick forever.
  const mergePending = useCallback((viewKind: CardKind, list: CardModel[]) => {
    const merged = list.map((card) => ({ ...card }));
    const findCard = (key: string) => merged.find((candidate) => cardKey(viewKind, candidate) === key);
    expired.current.forEach((entry, key) => {
      const card = findCard(key);
      if (card && caughtUp(card, entry.fields)) {
        expired.current.delete(key);
        setSyncLog((log) => settle(log, key));
      }
    });
    const now = Date.now();
    pending.current.forEach((entry, key) => {
      const card = findCard(key);
      if (card && caughtUp(card, entry.fields)) {
        pending.current.delete(key);
        setSyncLog((log) => settle(log, key));
        return;
      }
      if (entry.until < now) {
        pending.current.delete(key);
        expired.current.set(key, { fields: entry.fields, at: now });
        return;
      }
      if (card) Object.assign(card, entry.fields);
    });
    return merged;
  }, []);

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
      try {
        const status = await api.fetchSourceStatus(signal);
        if (seq !== loadSeq.current) return;
        setSourceUnavailable(status.unavailable);
        setSourceStarting(Boolean(status.starting));
        setUnavailableVaults(status.unavailable_vaults ?? []);
      } catch {
        // A failing status endpoint is itself an outage; leave the banner as-is.
      }
      if (seq !== loadSeq.current) return;
      loadingRef.current = false;
      if (reloadQueuedRef.current) {
        reloadQueuedRef.current = false;
        void loadRef.current();
      }
    },
    // The filter fields are the fetch's inputs; `sort` is deliberately absent —
    // a sort change re-renders from the cards already held.
    [state.view, state.vaults, state.statuses, state.assignees, state.goals, state.liveOnly, state.upcomingHours, mergePending],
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
        if (pending.current.size > 0) return;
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
            cardKey(failure.item_kind, candidate) === failure.task_id || writeID(candidate) === failure.task_id,
        );
        const key = named ? cardKey(failure.item_kind, named) : itemKey(failure.item_kind, failure.vault, failure.task_id);
        // A refusal for a write whose overlay already expired is that write's
        // answer, not one racing ahead of a 202 — never park it in `refused`.
        if (!pending.current.delete(key) && !expired.current.delete(key)) refused.current.set(key, Date.now());
        const failedTitle = named ? cardTitle(named) : failure.task_id;
        setSyncLog((log) => fail(log, key, failedTitle, failure.reason, Date.now()));
        addToast(`Write failed: ${failure.reason}`, true);
        void loadRef.current();
      },
      (change) => {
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
          const changedKey = cardKey(change.kind, row);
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
            if (overlay) {
              pending.current.delete(changedKey);
              setSyncLog((log) => settle(log, changedKey));
            }
            expired.current.delete(changedKey);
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
                    cardKey(change.kind, candidate) === changedKey ? updated : candidate,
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
  }, [addToast]);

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
    const key = cardKey(viewKind, card);
    const refusedAt = refused.current.get(key);
    refused.current.delete(key);
    // The write this 202 queued was already refused: render nothing, the card
    // keeps the value the file still holds.
    if (refusedAt !== undefined && Date.now() - refusedAt < REFUSAL_RACE_MS) return;
    pending.current.set(key, { fields, until: Date.now() + 30000 });
    // The badge counts the write until its own echo lands: the 202 means the
    // write is accepted and queued, but the file has not been rewritten yet, so
    // the operator still has a pending action to see. The entry leaves on the
    // agreeing row_changed, a caught-up load, or the overlay's expiry — never
    // as a failure, which only a write_failed frame reports.
    if (Object.keys(fields).some((field) => WRITE_FIELDS.has(field))) {
      setSyncLog((log) => addWaiting(log, key, cardTitle(card), fields, Date.now()));
    }
    setLoaded((current) =>
      current && kindOfView(current.view) === viewKind
        ? {
            ...current,
            cards: current.cards.map((candidate) =>
              cardKey(viewKind, candidate) === key ? { ...candidate, ...fields } : candidate,
            ),
          }
        : current,
    );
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

  const markStarting = useCallback((id: string, active: boolean) => {
    setStarting((current) => {
      const next = new Set(current);
      if (active) next.add(id);
      else next.delete(id);
      return next;
    });
  }, []);

  const vaultOf = (card: CardModel) => (card as { vault: string }).vault;

  const runCard = useCallback(
    async (viewKind: CardKind, card: CardModel) => {
      const id = (card as { id: string }).id;
      const vault = vaultOf(card);
      if (id.startsWith("-")) {
        addToast("Invalid id", true);
        return;
      }
      const route = routeFor(viewKind);
      const item = card as { claude_session_id?: string; title?: string };

      // Resume short-circuit: an item that already carries a session opens the
      // hand-off modal directly.
      if (item.claude_session_id) {
        try {
          if (viewKind === "task") {
            const data = await api.resumeCommand(writeID(card), vault);
            setSession(data);
            return;
          }
          const all = await api.fetchVaults();
          const config = all.find((candidate) => candidate.name === vault);
          if (!config) throw new Error("Vault not found");
          setSession({
            session_id: item.claude_session_id,
            command: `${config.claude_script} --resume ${item.claude_session_id}`,
            working_dir: config.vault_path,
            task_title: item.title ?? "",
          });
        } catch (err) {
          addToast(api.errorText(err), true);
        }
        return;
      }

      if (viewKind === "task") setLoading(true);
      markStarting(id, true);
      try {
        // The route resolves the page by name, so the launch does not pay the
        // UUID's directory walk. `id` stays the card's own identity for the
        // Starting badge and the local state above.
        const data = await api.runSession(route, writeID(card), vault);
        markStarting(id, false);
        setLoading(false);
        optimistic(viewKind, card, {
          claude_session_id: data.session_id,
          claude_session_started: null,
        });
        setSession(data);
      } catch (err) {
        markStarting(id, false);
        setLoading(false);
        if (err instanceof api.ApiError && err.status === 409) {
          addToast("Launch ended by take-over — resume from the session modal");
          optimistic(viewKind, card, { claude_session_started: null });
          void loadRef.current();
          return;
        }
        addToast(api.errorText(err), true);
        void loadRef.current();
      }
    },
    [addToast, markStarting, optimistic],
  );

  // startNewCard replaces a card's recorded session binding (proven transcript
  // missing) with a fresh session. The expected id guards against replacing a
  // binding that changed since the card was rendered (409 → toast + reload).
  const startNewCard = useCallback(
    async (viewKind: CardKind, card: CardModel) => {
      const id = (card as { id: string }).id;
      const vault = vaultOf(card);
      const expected = (card as { claude_session_id?: string }).claude_session_id ?? "";
      if (id.startsWith("-")) {
        addToast("Invalid id", true);
        return;
      }
      markStarting(id, true);
      try {
        const data = await api.startNewSession(routeFor(viewKind), writeID(card), vault, expected);
        markStarting(id, false);
        // The pending overlay carries only frontmatter fields the server will
        // confirm (the new session id). The derived session_state/session_reason
        // are cleared locally instead: a guessed value in the overlay would be
        // re-applied over the server's truth on every load until it expires.
        optimistic(viewKind, card, {
          claude_session_id: data.session_id,
          claude_session_started: null,
        });
        setLoaded((current) =>
          current && kindOfView(current.view) === viewKind
            ? {
                ...current,
                cards: current.cards.map((candidate) =>
                  cardKey(viewKind, candidate) === cardKey(viewKind, card)
                    ? { ...candidate, session_state: undefined, session_reason: undefined }
                    : candidate,
                ),
              }
            : current,
        );
        setSession(data);
      } catch (err) {
        markStarting(id, false);
        addToast(api.errorText(err), true);
        void loadRef.current();
      }
    },
    [addToast, markStarting, optimistic],
  );

  const takeOver = useCallback(
    async (viewKind: CardKind, card: CardModel) => {
      const id = (card as { id: string }).id;
      if (id.startsWith("-")) {
        addToast("Invalid id", true);
        return;
      }
      const confirmed = await ask<boolean>({ type: "takeover" });
      if (!confirmed) return;
      try {
        const data = await api.takeOverSession(routeFor(viewKind), writeID(card), vaultOf(card));
        setSession(data);
        addToast(
          data.terminated === false
            ? "No running process found — resume with the command below"
            : "Running process terminated — resume with the command below",
        );
        optimistic(viewKind, card, { claude_session_started: null });
        void loadRef.current();
      } catch (err) {
        addToast(api.errorText(err), true);
        optimistic(viewKind, card, { claude_session_started: null });
        void loadRef.current();
      }
    },
    [addToast, ask, optimistic],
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

  // stop asks the wrapper to close the card's session. A closed or stopped
  // answer means the session is gone: the live state is dropped from the card
  // at once and the board re-read. A refusal is left to the card's StopControl,
  // which shows it and offers Close to ask again; a transport failure throws so
  // the control shows it the same way.
  const stop = useCallback(
    async (viewKind: CardKind, card: CardModel): Promise<api.StopResponse> => {
      const id = (card as { id: string }).id;
      if (id.startsWith("-")) throw new Error("Invalid id");
      const result = await api.stopSession(routeFor(viewKind), id, vaultOf(card));
      if (result.result === "closed" || result.result === "stopped") {
        optimistic(viewKind, card, { session_state: null });
        addToast(result.result === "closed" ? "Session closed" : "No live session — marked stopped");
        void loadRef.current();
      }
      return result;
    },
    [addToast, optimistic],
  );

  // forceStop is the operator's second press on Force Close: it asks the wrapper
  // to kill the card's session with no guards. A closed answer drops the live
  // state at once and re-reads the board; a refusal is left to the StopControl.
  const forceStop = useCallback(
    async (viewKind: CardKind, card: CardModel): Promise<api.StopResponse> => {
      const id = (card as { id: string }).id;
      if (id.startsWith("-")) throw new Error("Invalid id");
      const result = await api.forceStopSession(routeFor(viewKind), id, vaultOf(card));
      if (result.result === "closed" || result.result === "stopped") {
        optimistic(viewKind, card, { session_state: null });
        addToast("Session force-closed");
        void loadRef.current();
      }
      return result;
    },
    [addToast, optimistic],
  );

  const toggleFlag = useCallback(
    async (viewKind: CardKind, card: CardModel) => {
      const current = Boolean((card as { flag?: boolean }).flag);
      try {
        const result = await api.updateFlag(routeFor(viewKind), writeID(card), !current, vaultOf(card));
        optimistic(viewKind, card, { flag: result.flag });
      } catch (err) {
        addToast(api.errorText(err), true);
      }
    },
    [addToast, optimistic],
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
        case "clear_session": {
          try {
            await api.clearSession(routeFor(viewKind), writeID(card), vaultOf(card));
            optimistic(viewKind, card, { claude_session_id: null, claude_session_started: null });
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
    [addToast, ask, optimistic, patchStatus, runTaskCommand],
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
      onRun: (viewKind, card) => void runCard(viewKind, card),
      onStartNew: (viewKind, card) => void startNewCard(viewKind, card),
      onJump: (viewKind, card) => void jump(viewKind, card),
      onFlag: (viewKind, card) => void toggleFlag(viewKind, card),
      onMenu: (viewKind, card, anchor) => setMenu({ kind: viewKind, card, anchor }),
      onAssign: (viewKind, card) => void assign(viewKind, card),
      onAssigneeFilter: filterByAssignee,
      onDetail: (viewKind, card) => void openTopic(viewKind, card),
      onBlocker: navigateToBlocker,
      onTakeOver: (viewKind, card) => void takeOver(viewKind, card),
      onStop: (viewKind, card) => stop(viewKind, card),
      onForceStop: (viewKind, card) => forceStop(viewKind, card),
    }),
    [assign, filterByAssignee, forceStop, jump, navigateToBlocker, openTopic, runCard, startNewCard, stop, takeOver, toggleFlag],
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
        id="vault-api-starting"
        className={`banner banner-starting${sourceUnavailable && sourceStarting ? "" : " hidden"}`}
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
          syncSlot={<SyncIndicator log={syncLog} now={syncNow} />}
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
            starting={starting}
            activeAssignees={state.assignees}
            onDropPhase={(itemID, vault, phase) => void dropPhase(kind, itemID, vault, phase)}
          />
        )}
      </div>

      {menu && (
        <Menu
          state={menu}
          onClose={() => setMenu(null)}
          onSelect={(action) => void dispatchMenu(menu.kind, menu.card, action)}
        />
      )}

      {dialog?.type === "takeover" && <TakeOverModal onResolve={(confirmed) => resolveDialog(confirmed)} />}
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
