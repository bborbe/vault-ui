# Session liveness classification

## What this document is

This is the durable contract for how a card's Claude session is classified as
`live`, `quiet`, or `indeterminate` (or has no state at all). It is a sibling of
[`starting-marker-lifecycle.md`](starting-marker-lifecycle.md), which covers the
`claude_session_started` marker. The classification is ported to Go in
`pkg/session` (`ClassifySessionState`); this document describes that contract so
it survives the Python backend's removal.

## The five outcomes

| Outcome | Meaning | Signal behind it |
|---|---|---|
| `live` | A Claude session for this card is running right now; the wall must not offer Resume. | The attention store lists the session id live, **or** claude-wrapper reports the transcript was written within the five-minute window and the store has not reported the session (it applies only to a session the store has never seen), **or** claude-wrapper reports the session id running. |
| `quiet` | The session ended and Resume is safe (vault-cli's per-session flock releases on process death). | claude-wrapper reports a transcript that is older than the five-minute window, the store does not list the session, claude-wrapper does not report the session running, **and** the store answered — **or** the store answered, reports the session not live, and carries `location: local` for it (see below). |
| `indeterminate` | A session id is set but the session cannot be proven dead, so a Resume that cannot be honored must not be offered. | No transcript exists on this host (a manual terminal `/resume` in another cwd, a cloud/container session, or an entity-name session the resolver cannot match) for a session the store has never seen or reported as `pod` — **or** the attention store could not be reached. |
| `transcript_missing` | The session is proven local and stopped and no transcript exists for it on this host: a resume cannot succeed, so the card states `transcript missing` instead of rendering a disabled Resume. | claude-wrapper's typed resume evidence (see below) reports `local_process: absent`, `origin: local`, `transcript.status: missing`. |
| none | The card records no `claude_session_id` — a human task or an unmigrated page, nothing to classify. | The recorded session id is empty — regardless of what the attention store holds. |

**Typed resume evidence.** For a session the store has never answered about,
claude-wrapper's `POST /api/1.0/activity` with `include_resume_evidence: true`
answers a typed `resume` object per session id: `transcript.status`
(`found` with `mtime`, `missing`, `ambiguous`, `unknown`), `local_process`
(`live`, `starting`, `absent`, `unknown`) and `origin` (`local`, `pod`,
`unknown`). With evidence the classifier reads: a live or starting process as
`live`; an unknown process, a `pod` or unknown origin, or an ambiguous or
failed transcript search as `indeterminate`; a missing transcript for a local,
stopped session as `transcript_missing`; a found transcript as `live` within
the recency window and `quiet` otherwise. Any value outside that vocabulary
fails closed to `indeterminate`. Without evidence (an older wrapper, or a
failed read) the probe-only rules below are unchanged.

**Reasons.** Every non-live outcome names a `session_reason` on the wire
(`pod`, `location_unknown`, `process_unknown`, `transcript_ambiguous`,
`transcript_search_failed`, `transcript_not_found`, `transcript_missing`,
`store_unreachable`, `malformed_id`, `evidence_unrecognised`); the card shows
it on the disabled Resume's tooltip instead of a generic unknown.

A `completed` or `aborted` row is classified from the in-memory live sets alone:
its session is over, so it never consults the transcript and reads `live` only
when the store or a resume process still lists it. The board skips the
transcript probe for these rows on every path, so their outcome does not depend
on which build produced them.

## Signal order (checked first to last)

Classification evaluates the three signals in a fixed order. The first that
fires decides the outcome.

1. **No session id → none.** Checked before anything else; an empty id is
   `none` even when the store lists sessions. A card with several recorded ids
   is `none` only when every one of them is empty.
2. **Attention store → live.** The store (the attention-controller's
   `GET /api/1.0/session-heartbeat`, read through `pkg/heartbeat`) reports the
   session ids that are live right now, and computes the liveness window itself.
   It is the signal transcript recency cannot give, because an open-but-idle
   session stops writing its transcript while its process stays up. The store is
   authoritative and is checked before the transcript lookup, so an
   alive-but-idle worker reads `live` rather than `quiet`, and a store-live
   session whose transcript is not on this host reads `live` rather than
   `indeterminate`. This is deliberately **not** a read of the harness session
   registry: that directory only sees sessions started on this host, and the
   store is the single source every reader shares. The same store
   read also carries each row's `location` (e.g. `local`, `pod`), which the
   wall's live badge displays. For a live row it is presentation only. For a
   store-seen row the store does **not** list live, it is a classification
   input: `local` proves a local resume can reach the session, so the row reads
   `quiet`; `pod` or an absent location keeps `indeterminate`. The signal order
   above is unchanged — the location refines signal #4, it does not add a
   signal.
3. **claude-wrapper liveness → live.** claude-wrapper's
   `GET /api/1.0/liveness` reports whether the session id is running; a
   `liveness: "live"` entry makes the session `live` before any transcript is
   read. This replaces the old `ps` cross-check for a live `--resume` /
   `--session-id` process. The wrapper does not distinguish a resumed process
   from a launched one, and that distinction was deliberately dropped.
   It is checked **before** the transcript on purpose: a running session is
   proof of life whatever its transcript says, and the wrapper's activity
   endpoint answers `transcript_mtime: null` for a session whose transcript sits
   in a project directory other than the session's own cwd — so reading the
   transcript first made a live session `indeterminate` and the wall offered a
   Resume on it. This signal stays unconditional, including for a session the
   store has reported not live.
4. **Transcript recency within the five-minute window → live, for a session the
   store has not reported.** The transcript mtime comes only from claude-wrapper's
   `GET /api/1.0/activity` (`last_activity`), one request per refresh for the
   whole session set; vault-ui holds no
   harness path and runs no local transcript scan, so a session the wrapper cannot
   resolve has no transcript signal at all. A nil or empty `last_activity` is
   "no transcript on this host". Only the recency half of this signal —
   the `live` return for a transcript written within the window — is skipped
   when the store has reported the session (its id is in the store's seen set)
   and is not listing it live: the store is authoritative in both directions
   once it has answered about a session it has seen, so recency must not
   override a "not live" answer. **When that store-seen session's row carries
   `location: local`, the store's answer is final and the session reads `quiet`
   without the probe being consulted at all** — the probe could only add
   recency, which the store has already overridden. This matters because the
   probe resolves nothing for a session claude-wrapper never ran: the activity
   endpoint answers 404 for an id with no harness-registry entry, and the
   registry entry exists only while the process runs. Requiring a probe value
   there made `quiet` unreachable for every dead local session and disabled
   Resume on their cards (measured 2026-12-11: 43 of 52 session-bearing goals
   `indeterminate`, 0 `quiet`). The missing-transcript `indeterminate` return
   stays in force for a session the store has **never seen**. A store-seen row
   the store reports not live reads `quiet` only when its location is `local`;
   a `pod` or absent location reads `indeterminate` whatever the transcript
   says — a local `claude --resume` cannot reach it, and a transcript on this
   host (fresh or stale) must not enable Resume. A store-seen `local` session
   with a stale transcript falls through to `quiet` — **unless the store could
   not be reached** (see below). For a session the store has never seen,
   recency remains the only signal and applies exactly as before.

## The session id on a card

A card records one Claude session id, `claude_session_id`: on a task it names the
session working it, on a goal or topic the manager serving it. There is no second
id to combine, so that single id's outcome **is** the card's outcome, read with the
signal order above: `live` > `indeterminate` > `quiet` > `none`.

A goal page and a topic page record the same field and are classified the same
way. A page that records no `claude_session_id` — a human task, or a page the
migration has not reached yet — is `none`, and the card serialises `null`.

`location` comes from the id when its outcome is `live`. If it is live but the store
reports no location — because it was classified live by the wrapper liveness read
or by transcript recency rather than by the store — `location` is null.

`claude_session_started` still reads its own page marker, and `activity_date`
derives from `claude_session_id` alone.

## An unreachable store is "cannot tell", not "dead"

A store that answers is authoritative in both directions: every id it lists
`live` is live, and every id it does not list is not live, so a Resume is safe.
A store that **cannot be reached** answers neither. It must never be read as
"nothing is live", because a session that is live but idle — stale transcript,
no `--resume` process — would then read `quiet` and the wall would offer a
Resume it cannot honor.

So the live-id read reports reachability alongside the ids, and an unreachable
store makes signal #2 "cannot tell" instead of "no live sessions":

- The last known ids are **kept**, not cleared, so a session already known live
  never flips to Resume.
- A session that would otherwise read `quiet` reads `indeterminate` instead.

The two failure modes are distinct and are not conflated: a `404` from the
single-session form means the session has **never posted**, which is an answer
("not live"), whereas a transport failure is silence ("cannot tell").

## Cached inputs

The classification inputs are now read from a process-wide, timer-refreshed
session snapshot (`pkg/sessionsnapshot`), not from the request path. The live
session ids — read from the attention store through `pkg/sessionstate`, which
polls it on the rescan interval — the wrapper's live ids (one
`GET /api/1.0/liveness` read per refresh), and the transcript mtimes (from
`GET /api/1.0/activity`, one batched read per refresh covering the registry,
live and store-seen ids; a session outside that set falls back to one lazy
request), are cached with a timestamp and refreshed on a fixed interval of at
least 60 s (`SessionRefreshInterval`). A cached verdict never outlives its
refresh window: once a later refresh has been published, the cached value is
discarded and probed again.

The wrapper liveness read is signal #3 in the fixed order above, ahead of the
transcript probe; the four outcomes and the five-minute window are unchanged.
Only the source of the inputs changes; the signal-order and outcome tables are
authoritative as written.

## The task-file mtime is never a liveness signal

The task file's mtime moves when a human edits the file and says nothing about
whether a Claude session runs. It is used only for the **activity date**
(`ComputeActivityDate`, the newer of the task-file mtime and the transcript
mtime), never for liveness. A fresh task-file mtime does not make a session
`live`.

## Frozen values

The five-minute liveness window is a frozen value carried from the Python
`LIVE_WINDOW`. The Go port exposes it as `session.DefaultLiveWindow`; the
identifier may differ from the Python name, but the value (five minutes) is the
contract. The transcript-recency window is the only tunable here, and no config
knob exists for it.
