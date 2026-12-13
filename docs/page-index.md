# Page index

`pkg/pageindex` is vault-ui's thin adapter over vault-cli's `pkg/index`, which
keeps each vault folder's page **metadata** in memory so a list read can be
answered without opening a vault file. The engine — snapshots, stat-diff
refresh, per-file write marks, the change log and the bolt store — lives in
vault-cli (its own `docs/page-index.md` is the full contract); the adapter wires
in vault-ui's glog warnings, its prometheus counters (unchanged metric names)
and the fixed store path. The index implements vault-cli's
`storage.PageStorage`, so vault-cli's list operation runs on it unchanged, and
single page files are read through vault-cli's `storage.PageStorage.ReadPage`,
so one parse path and one symlink-out-of-vault guard serve both.

The index never holds a page body:

- `ListPages` returns pages whose frontmatter, name, path and modification time
  equal vault-cli's folder listing, with `Content` always empty.
- `ListEntries` serves the same snapshot as entries, each carrying the page's
  pre-parsed Open Questions; this is where the board's `open_questions` comes
  from, on the full task list and on a row patch alike.
- `ReadPage` reads the full page from disk on demand and never caches it.

One immutable snapshot is held per key — a vault root plus a vault-relative
pages dir. A published snapshot is never mutated; concurrent readers share the
same `*domain.Page` pointers read-only.

## Task-list snapshot

The board holds one immutable **task-list snapshot** per page-index key — the
same key, a vault root plus its tasks folder. It is a second published snapshot,
derived from the page snapshot and the session snapshot; it is never a field on
`domain.Page` and is never mutated after publication. `GET /api/tasks` serves it.
`GET /api/assignees` no longer does: it reads vault-api's vault-scoped
`GET /api/v1/assignees`, whose index includes completed and aborted rows the
filtered task poll does not hold, and merges the pending-write overlay.

- **Rebuild triggers.** A key's task-list snapshot is rebuilt when the page
  index's revision for that key moves (a publication or a mark) or when a new
  session snapshot is available (the session refresh). A rebuild that started
  before an invalidation does not clear it: the build records the revision and
  the generation it saw at build start, so a racing invalidation leaves the entry
  dirty and the next read rebuilds.
- **Row patch.** A rebuild may re-derive a bounded set of rows instead of all of
  them. When only the page revision moved, the page index can name the pages
  whose parsed form changed — a per-file write mark, a single-file watcher read,
  or a stat-diff's re-reads and drops — and the rebuild re-derives exactly those
  rows from the pages the index already holds. It performs no vault list, no
  vault-wide page scan and no process spawn; the one page-index read it makes
  resolves any pending write mark, which is the same resolution the full
  rebuild's list walk performs. A page with no row already published is derived
  from the page the index already holds — its item from the changed-set list and
  its session fields from the same in-memory precompute the full build uses — and
  spliced in, so it does not force a full rebuild either.
- **Cross-row dependencies.** `blockers` and `blocked` are cross-row derived: a
  row's own `BlockedBy` list is filtered through the status cache, so one row's
  badge depends on another row's status. A patch therefore re-derives
  `blockers`/`blocked` not only for the changed page's own row but for every held
  row that names a changed page in its `BlockedBy` — completing a blocking task
  clears its dependents' badges on the next read instead of leaving them showing
  as blocked. That walk reads only the `BlockedBy` lists the held rows already
  carry and re-runs the same in-memory cache lookups the full build's blocker
  read makes, so it adds no vault list, no page scan and no process spawn: the
  patch's I/O stays bounded by the changed set.
- **Session-derived fields.** A page-only patch reuses the classified session
  state and the activity date from the rows already published: those come from
  the session snapshot, and a page-only patch is taken only when the session
  generation has not moved, so they are already the current generation's. When
  the session generation moved too, the patch is followed by the session refresh
  (see *Bounded or full*), which re-derives them against the patched rows. The
  session-started marker is the exception — it derives from the launch registry
  and the status cache, both in memory and both moved by the write that marked
  the page, so the patch recomputes it for the changed row at no I/O rather than
  republishing a marker the write just superseded.
- **Bounded or full.** A rebuild that cannot bound the changed set — a
  folder-level mark (the eight synchronous sites keep theirs), a forced reload, or
  a revision the key has since advanced past — still rebuilds in full. A move of
  the page revision and the session generation at once is bounded when the changed
  set is: the key takes the row patch and then the session refresh, so neither the
  page-derived nor the session-derived fields are published stale. A both-moved
  key whose changed set is unbounded still rebuilds in full.
- **Atomic swap.** A rebuild produces a complete new row list and swaps it in
  atomically; a reader concurrent with a rebuild sees either the whole previous
  list or the whole new one, never a mixture. A row patch is no exception: it
  splices the changed rows into a copy of the published list and swaps that copy
  in by the same assignment, so a reader holding the previous list never observes
  a changed row.
- **Cold-read sharing.** Two concurrent first reads of a key with no snapshot
  share exactly one build; every waiter observes its result.
- **Failed rebuild.** A failed rebuild keeps serving the previous snapshot and
  logs the error with the key; the next event, dirty read or refresh retries. A
  fresh process starts empty and builds on demand.
- **One accepted cost.** A rebuild's own page read can resolve a pending write
  mark, which moves the revision, so a write can cost one extra rebuild on the
  next read. The extra build lists an unchanged folder and classifies from the
  cached session snapshot.
- **No new timer.** The task-list snapshot owns no timer; the only timer this
  change adds is the session refresh at ≥ 60 s.

## Task-list body cache

The board holds one rendered `GET /api/tasks` response body per (the
published-rows signals of the vaults its query selects, query), in two forms:
the identity JSON and its gzip-compressed form. Both are built once and reused.

- **What it holds.** One rendered body per (selected-vault signals, query),
  identity and gzip alike, built once and shared read-only with every reader. The
  held set is bounded at a fixed number of entries (the cache's cap) with
  least-recently-used eviction, so a client requesting many distinct queries
  cannot grow it without bound. The cap is a fixed constant, not a configuration
  key.
- **What a hit costs.** A request whose query matches a held entry is served the
  stored bytes: no row walk, no projection and no marshal. A miss is built by the
  existing path and the result is held.
- **What it is keyed by.** The published-rows signals of the vaults the query
  selects, each selected vault's pending-write overlay version, plus every query
  parameter that changes the body, including `upcoming_hours` and `session_live`.
- **When it is discarded.** A held body is discarded when the published-rows
  signal of a vault **the query selects** advances, or when a board write is
  recorded — the pending-write version moves, so the body is re-rendered through
  the read path that overlays held rows before any rebuild publishes. A rebuild
  that reproduces identical rows leaves the signal — and the held body — alone; a
  rebuild that changes a rendered row advances the signal and discards the
  affected queries' bodies. A change in a vault the query does **not** select
  discards nothing for that query. The bare query selects every configured vault,
  so a genuine change in any of them discards it, and a change to the configured
  set discards it too.
  The clock crossing the next instant at which `upcoming`, `recently_completed`
  or the recently-completed phase override can change drops the body; that
  instant is derived from the request's clock reading and its upcoming-hours
  window, not from a timer. A discarded body is never served again.
- **What it does not change.** The decoded JSON is identical to what the board
  produced before, except in the pending-write window, where the read path now
  overlays the written fields; only how it is served changes. `GET /api/assignees`
  reads vault-api's assignee endpoint (plus the pending-write overlay) rather than
  the published rows, and never touches the body cache.
- **The wire shape.** The gzip form is served with `Content-Encoding: gzip` when
  the request negotiates gzip, and the identity form otherwise. The header
  `Vary: Accept-Encoding` is set on every task-list response, so a shared cache
  cannot serve the wrong form.

## Staleness bounds

- A warm read never touches disk. `ListPages` returns the published snapshot
  without any filesystem access. A warm `/api/tasks` read likewise returns the
  published task-list rows and performs no page-storage call, no transcript probe
  and no process spawn; `/api/assignees` performs no page-storage call either,
  reading vault-api's assignee endpoint instead of the snapshot.
- An external edit becomes visible after the watcher's ~100 ms debounce plus one
  re-read of that file. An event whose path is not a single plain filename
  directly inside its folder costs one stat-diff of that folder instead.
- A missed watcher event is repaired by the rescan within `RescanInterval`
  (50 s) plus one stat-diff — under 60 s normally. If
  a listing or a read hangs, each storage call is bounded by `rebuildTimeout`
  (2 min), so the worst case is the rescan interval plus that timeout. The 60 s
  ceiling holds for every change to a file's presence, size, modification time
  or status-change time.
- Writes made through vault-ui are visible to the next read. The queued writes
  (see [optimistic writes](optimistic-writes.md)) mark one item's file from the
  queue consumer, after the file is written and immediately before their
  `Publish*Updated` frame, so a client that re-fetches on the frame never sees
  stale data; a read in the in-flight window returns the pre-write value, which
  the board's overlay hides. The eight synchronous sites — `Run*`, `TakeOver*`
  and both `execute-command` routes — keep the folder-level mark of their
  vault's tasks and goals keys, before they return, including paths that write
  before failing. `JumpTask` and `ReloadConfig` write nothing and mark nothing.
- The write-visibility rule now runs the whole chain: a synchronous or queued
  write marks the page-index key before its `Publish*Updated` frame, the mark
  moves the key's revision, and the next read of that key's task-list snapshot
  rebuilds; the rebuild's vault-cli list walk resolves the pending page mark
  before reading. A watcher event's page read likewise moves the revision before
  its frame is broadcast. No stronger bound than that is claimed.
- The page-derived task-list fields keep the bounds above. The session-derived
  fields — `session_state` and the activity date — carry the **session-refresh
  bound** instead: they come from the session snapshot, which is refreshed at a
  60 s cadence (`SessionRefreshInterval`) but only when the snapshot has been read
  since the previous refresh, so on a board that is being read they can lag
  reality by at most one refresh plus one rebuild, and an idle board refreshes
  nothing at all. This is the one place the bounds above no longer apply.
- The first read after a mark resolves it before serving: a per-file mark
  re-reads exactly the marked files, a folder-level mark runs one stat-diff, and
  every concurrent reader waits on that same work — a reader of a key with a
  pending write mark does not return until the marked files have been re-read.
  Marking a key the index has never seen is a no-op: its first read builds it
  anyway.
- An event-driven (`RefreshFile`) or rescan-driven (`Refresh`) read never blocks
  `ListPages`: a reader is served from the current snapshot immediately.
- `POST /api/cache/reload` is the forced path: it ignores fingerprints, so the
  next read of every key re-reads every file, regardless of its `vault`
  parameter. It is the only path that does.
- Topics folders are not watched. They refresh through the rescan loop and
  `POST /api/cache/reload`.
- A failed listing keeps serving the previous snapshot and logs the error with
  the key; the mark stays pending, so the next read retries.
- A process restart loads each key's stored pages and fingerprints from the
  on-disk store and resolves exactly one stat-diff before that key is served,
  reading only the files that changed while the process was down. The stored
  snapshot is never served as it was written: cold reads wait for that stat-diff
  rather than each starting their own.

## Incremental updates

- A task or goal watcher event re-reads **only the file the event names** — the
  file's base name inside the event's key folder — and lists nothing. The file's
  current on-disk state decides the outcome whatever the event type says: present
  and readable replaces or inserts its page at its filename-ordered position,
  absent or unreadable removes it. An event whose path, relative to the key's
  folder, is not a single plain filename ending in `.md` falls back to a
  stat-diff of that key. Theme and objective events, and events for an unknown
  vault, touch no key at all.
- Every file read records a fingerprint — size, modification time and
  status-change time — taken from a stat that follows symlinks, including files
  that end up excluded. A symlinked page's fingerprint therefore tracks its
  target.
- `Refresh` and the rescan loop are a **stat-diff**: list the folder, compare
  each entry's fingerprint with the one recorded at its last read, and re-read
  only the entries that differ or are new. "Differs" means inequality, not
  "newer", so a restored older timestamp counts; a rewrite that preserves both
  size and modification time is caught through the status-change time. A
  stat-diff of an unchanged folder reads nothing and keeps the identical
  snapshot slice. An excluded file is warned about once per fingerprint change,
  so an unchanged broken file is not re-logged every pass.
- An unchanged stat-diff **allocates** nothing beyond the one folder listing it
  performs to detect the change. It requires a published snapshot already
  serving the key, every listed entry's fingerprint present in the recorded set
  and equal to the one recorded for it, the listed name set equal to the
  recorded name set, and no file consumed to re-read — no pending write mark
  forced a name. Such a pass builds no new pages slice, no per-name order
  structure and no folder-sized lookup map, keeps the published snapshot and the
  recorded fingerprint set in place, still resolves the mark that triggered it,
  and publishes nothing.
- The recorded fingerprint set is index-private — read only by the pass's own
  comparison, never published to a reader — and updated in place for the K names
  a pass changes, so the set's own update allocates in proportion to K and not to
  the folder's file count. A name the listing no longer holds has its entry deleted
  from the set in that same pass, so the recorded name set never outgrows a
  listing. That bound is the set's alone: a pass with work still merges into the
  pages snapshot, which is sized to the folder and walked in lockstep with the
  listing, so a one-file change in an N-file folder still costs O(N) there.
- A new published snapshot is built only when the page set or its order actually
  moved: a read that reproduces the same pages in the same order publishes
  nothing and leaves a reader's snapshot identity unchanged.
- `MarkDirty(keys...)` marks a **folder** stale: the next read resolves it by
  that stat-diff, never by a full re-read.
- `MarkFileDirty(key, id)` marks **one file** stale, so the next read re-reads
  exactly it and lists nothing. It applies only when the id is exact: strip a
  leading `[[` and a trailing `]]` as vault-cli's lookup does, reject an empty
  name, a path separator or `..`, require the key's current snapshot to hold a
  page whose name equals it byte-for-byte, and require `<name>.md` to exist at
  mark time. Anything else — a case-different name, a case-insensitive
  filesystem, vault-cli's substring fallback — widens to a folder-level mark.
- `ForceReload()` is the operator escape hatch behind `POST /api/cache/reload`
  and the only path that ignores fingerprints: the next read of every known key
  re-reads every file. There is no periodic forced full re-parse and no
  configurable rescan interval or selectable fingerprint.

## Frame ordering

- vault-api's row stream is consumed and forwarded as `row_changed` only after
  the row is applied to the source cache; see [event-stream](event-stream.md).
- A task/goal watcher event's WebSocket frame is sent only after a read that
  started after that event has been applied, so a client that re-fetches on the
  frame sees fresh data.
- Once that page-index refresh succeeds, the handler also invalidates the changed
  item in the status cache, so a status change made outside the board (for
  example a blocker completed through the vault CLI) is reflected without a
  restart. Theme and objective events, and events for an unknown vault, leave
  the cache untouched.
- A file's page in a published snapshot always comes from the most recently started
  read of that file; reads of different files never drop each other's results. A
  folder no longer keeps a single in-flight rebuild and a queued follow-up:
  per-file reads are independent, so a burst of events for different files runs
  its reads concurrently, and each event's frame is sent only after a snapshot
  containing a read started after that event has been published.
- There is no ordering guarantee across folders beyond vault-cli's own per-file
  delivery.
- Theme and objective frames are unchanged. Frames originating from routes are
  unchanged in content; the nine queued writes' frames are published by the
  vault's queue consumer after the file is written (see
  [optimistic writes](optimistic-writes.md)).
- The rescan never sends frames.
- The task-list snapshot does not change this: it is derived from the page
  snapshot, so a task/goal watcher frame is still sent only after a read that
  started after that event has been applied, and the next `/api/tasks` read
  rebuilds on the revision that read moved.

## Key derivation

A key is `NewKey(vault path, folder)`, which applies `filepath.Clean` to both
parts so equivalent paths produce identical keys.

- The read side derives the key from the board vault's `Path` plus
  `TasksFolder`, `GoalsFolder` or `TopicsFolder` — exactly the values vault-cli's
  `ListOperation` passes to `ListPages`.
- The event side is `pkg/watchrefresh`: the handler `factory.CreateWatcher`
  composes maps the watcher's vault name to the configured vault-cli vault and
  uses its `Path` plus `GetTasksDir()` or `GetGoalsDir()`.
- Both sides come from the same vault-cli config entry: `vaultconfig.BuildVaultConfig`
  sets `TasksFolder = TasksDir` (never empty) and `GoalsFolder = GetGoalsDir()`,
  so the two derivations match.
- A mismatch silently disables refresh — the key simply never matches and the
  folder keeps its rescan cadence. The watcher tests guard this.

## Page index store

The parsed page index is persisted on local disk as a cache, so a restart does
not have to re-parse every indexed file. The store is never a source of truth:
it is read as untrusted input, discarded on any mismatch, and never changes what
the board serves.

- **What it holds.** One entry per indexed file: the page's frontmatter and
  file metadata, its Open Questions, and the pre-read fingerprint — never the
  body (store format version 2) — size, modification time and status-change time — taken
  from the symlink-following stat before the read. A file excluded from the
  index (unreadable, unparsable, or a symlink out of the vault) stores its
  fingerprint and no page, so an unchanged excluded file is neither re-read nor
  re-warned on the next start.
- **Where it lives.** `<user cache directory>/vault-ui/page-index.bolt` — on
  darwin, under `~/Library/Caches` — never inside a vault and never inside the
  repository tree; its directory is created when absent. No configuration
  selects, relocates, disables or bounds it.
- **When it is written.** Whenever a snapshot is published, exactly the entries
  that publication changed — the files it re-read and the files that vanished —
  are written in a single transaction, outside the index mutex, so a reader
  never waits on store I/O. A failed write leaves the previous content intact
  and serving unaffected. No timer flushes the store.
- **When it is discarded.** A store that is missing, empty, damaged, unreadable,
  or written under a different store-format version or by a different vault-cli
  parser version is discarded and the key takes the full parse; it is never
  migrated. A pre-upgrade file, whose records held bodies (format 1), is
  therefore discarded on the first start, its entry buckets deleted, with a
  warning naming `store format mismatch` and the path. A discard logs one warning naming the reason and the path, and never
  changes a served response and never stops the process from starting.
- **The codec trap.** `domain.Page` embeds `FrontmatterMap`, whose only field is
  unexported, so `json.Marshal` on a `domain.Page` silently drops every
  frontmatter field and produces a page with no status, phase, goals, assignee,
  priority, dates or page_type. The store therefore encodes frontmatter through
  `FrontmatterMap.RawMap()` and rebuilds each page with `domain.NewPage`; a JSON
  codec is not an option.
