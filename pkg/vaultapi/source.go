// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	stderrors "errors"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
	"github.com/golang/glog"
)

// Source caches the fetched lists per vault and advances a per-vault revision
// whenever that vault's list content changes. It is both the board's
// task/goal/topic read source and its board.IndexRevisions. The cache is filled
// by the EventStream's initial load and by a resync catch-up; between those the
// stream applies pushed row changes to it, so it is the freshness model.
//
// Each vault carries two monotonic counters. The page revision covers every
// field of the vault's tasks, goals and topics except the two session-volatile
// task fields (`updated_at` and `claude_session_id`), so a page change moves it
// and the board rebuilds that vault's task snapshot. The session revision covers
// exactly those two fields, so a session-only change — a task file's mtime bump,
// which is what a live session writes — takes the board's cheap session refresh
// instead of a full rebuild. A change in one vault never moves another vault's
// counters, and the counters are keyed by the vault-api vault name the list
// reads already take.
type Source struct {
	client Client
	// readiness reads vault-api's /readiness. It is optional and nil for a
	// list-only client (every fake in tests), which leaves the per-vault
	// readiness signal empty rather than failing.
	readiness ReadinessClient
	clock     libtime.CurrentDateTimeGetter

	// completedLookback is the completed-status window the poll requests. It
	// mirrors board.LookbackHours: the board only renders a completed task that
	// closed inside this window, so fetching older completions only wastes
	// bytes.
	completedLookback time.Duration

	// refreshMu serialises whole loads (fetch + swap) across the initial load,
	// resyncs and the mutation service's Refresh callers.
	refreshMu sync.Mutex

	mu sync.RWMutex
	// revisions holds one entry per vault the source has seen, keyed by the
	// normalised vault name.
	revisions map[string]*vaultRevision
	tasks     []Task
	goals     []Goal
	topics    []Topic
	// vaults is the coverage set from the last successful tasks poll: the
	// vaults vault-api reported serving. Nil means no coverage claim (no poll
	// yet, or a server that predates the field); an empty non-nil slice means
	// it serves nothing.
	vaults []string
	loaded bool
	// unavailable records that the last full load failed. streamDown records
	// that the event stream is currently disconnected. Either one is an outage,
	// so a stream reconnect cannot clear the banner while the cache still holds
	// a failed load's last-good rows.
	unavailable bool
	starting    bool
	streamDown  bool
	// outageSince is when the current outage began: the first failure after
	// both flags were clear. It is meaningful only while one of them is set.
	outageSince time.Time
	// streamDownSince is when the stream last went from connected to
	// disconnected. It is meaningful only while streamDown is set.
	streamDownSince time.Time
	// streamUpAt is when the stream last reopened. A drop within streamSettle of
	// it continues the previous outage instead of starting a new one.
	streamUpAt time.Time
	// loading is true while poll's fetch is in flight. loadChanges records the
	// row changes applied meanwhile, so the swap can replay them over lists that
	// may have been read before those changes.
	loading     bool
	loadChanges []decodedRow
	// unavailableVaults is the last readiness read's `unavailable_vaults`: the
	// attached vaults whose index has not built. Such a vault serves no rows,
	// which reads exactly like a vault with nothing in it, so the board names it
	// instead of staying silent.
	unavailableVaults []string
	// indexingVaults is the same read's `indexing_vaults`: the attached vaults
	// whose first build is still running. Kept apart from unavailableVaults
	// because nothing is broken, so the board must not show it as a fault.
	indexingVaults []string

	// pending lays board writes vault-api has not reflected yet over the
	// cached rows the list path serves.
	pending *Overlay
}

const (
	// unavailableGrace is how long the stream must stay down before the red
	// unavailable banner reports it. Refused reconnects run about 1, 3, 7, 15 and
	// 31 s after the drop, so 35 s lets the fifth one succeed first; at 30 s an
	// outage that had already ended showed red for the last second.
	unavailableGrace = 35 * time.Second
	// degradedGrace is how long the source must stay in an outage before the
	// amber degraded banner reports it.
	degradedGrace = 10 * time.Second
	// streamSettle is how long a reopened stream must hold before its next drop
	// counts as a new outage. Without it a server that accepts the connection
	// and closes it at once would restart both windows on every reconnect, and
	// no banner would ever show.
	streamSettle = 5 * time.Second
)

// NewSource returns a Source for the vault-api client. The EventStream's initial
// load and resyncs fill it. clock supplies the `now` the completed-status
// lookback is measured from.
func NewSource(client Client, clock libtime.CurrentDateTimeGetter) *Source {
	s := &Source{
		client:            client,
		clock:             clock,
		completedLookback: 8 * time.Hour,
		revisions:         map[string]*vaultRevision{},
		pending:           NewOverlay(clock, DefaultPendingTTL),
	}
	// The readiness read is optional. Every list-only fake in tests implements
	// Client and nothing else, and a Source without a readiness client simply
	// carries no per-vault readiness signal. Production's client implements both.
	if readinessClient, ok := client.(ReadinessClient); ok {
		s.readiness = readinessClient
	}
	return s
}

// NewSourceFromData returns a Source primed with fixed data and a non-zero
// revision, without a client. It is the test seam: production uses NewSource
// and fills it through the EventStream. vaults is the coverage set: nil means
// unknown, an empty non-nil slice means the source serves nothing.
func NewSourceFromData(tasks []Task, goals []Goal, topics []Topic, vaults []string) *Source {
	clock := libtime.NewCurrentDateTime()
	s := &Source{
		clock:             clock,
		completedLookback: 8 * time.Hour,
		tasks:             tasks,
		goals:             goals,
		topics:            topics,
		vaults:            vaults,
		loaded:            true,
		revisions:         map[string]*vaultRevision{},
		pending:           NewOverlay(clock, DefaultPendingTTL),
	}
	for name, hashes := range hashVaults(tasks, goals, topics) {
		s.revisions[name] = &vaultRevision{
			pageHash:    hashes.page,
			sessionHash: hashes.session,
			page:        1,
			session:     1,
			present:     true,
		}
	}
	return s
}

// RecordPending records the fields a successful board write set on (vault,
// kind, id), so the list path keeps serving them until vault-api catches up.
// vault is the vault-api vault name, id the item's title.
func (s *Source) RecordPending(vault, kind, id string, fields PendingFields) {
	s.pending.Record(vault, kind, id, fields)
}

// PendingWrites returns the board writes vault-api has not confirmed: overlay
// entries with at least one pending field whose value differs from the raw
// cached row. A missing raw row is not reported — a false alarm is worse — and
// neither is a row that already carries every pending value. It reads the
// overlay without consuming it, and takes Source.mu before Overlay.mu.
func (s *Source) PendingWrites() []PendingWrite {
	if s.pending == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	raw := func(vault, kind, id string) (OverlayValues, bool) {
		switch kind {
		case KindTask:
			for _, t := range s.tasks {
				if matchesVault(t.Vault, vault) && t.Title == id {
					return OverlayValues{
						Flag: t.Flag, Assignee: t.Assignee, Phase: t.Phase, Status: t.Status,
						ClaudeSessionID: deref(t.ClaudeSessionID),
					}, true
				}
			}
		case KindGoal:
			for _, g := range s.goals {
				if matchesVault(g.Vault, vault) && g.Title == id {
					return OverlayValues{
						Flag: g.Flag, Assignee: g.Assignee, Phase: g.Phase, Status: g.Status,
						ClaudeSessionID: deref(g.ClaudeSessionID),
					}, true
				}
			}
		case KindTopic:
			for _, t := range s.topics {
				if matchesVault(t.Vault, vault) && t.Title == id {
					return OverlayValues{
						Flag: t.Flag, Assignee: t.Assignee, Phase: t.Phase, Status: t.Status,
						ClaudeSessionID: deref(t.ClaudeSessionID),
					}, true
				}
			}
		}
		return OverlayValues{}, false
	}
	return s.pending.PendingWrites(raw)
}

// Client returns the source's vault-api client. The page view reads its page
// and backlink data through it, so the factory can wire the page service from
// the same client the board polls with.
func (s *Source) Client() Client {
	return s.client
}

// BaseURL is the client's origin, for the startup log line. It is empty for a
// source built from data with no client (the test seam).
func (s *Source) BaseURL() string {
	if s.client == nil {
		return ""
	}
	return s.client.BaseURL()
}

// Refresh runs one full load synchronously and returns the first fetch error.
// The EventStream's initial load, resyncs and failed-load retries call it; a
// board write does not, because vault-api publishes the changed row on its
// event stream before answering the write. It is safe to call concurrently:
// the cache is only swapped under the lock, and refreshMu serialises
// overlapping loads so a stale fetch cannot overwrite a newer one.
func (s *Source) Refresh(ctx context.Context) error {
	if s.client == nil {
		return nil
	}
	return s.poll(ctx)
}

// ApplyRowChange applies one row event to the cache: a present item is upserted
// into the polled set, a deleted item is dropped, and the vault's page revision
// advances so the task-list snapshot rebuilds on its next read.
//
// The event re-derives one row. The cached slice is copied under the lock, so
// the work is O(n) in the cached row count, not O(1); it does not recompute the
// vault hashes: a later load's advanceRevisionsLocked harmlessly re-bumps on its
// stale hash, so the event's bump and the load's bump both rebuild once each
// rather than risk missing a change.
func (s *Source) ApplyRowChange(ctx context.Context, change RowChange) error {
	decoded, err := decodeRowChange(ctx, change)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applyRowLocked(decoded)
	if s.loading {
		s.loadChanges = append(s.loadChanges, decoded)
	}
	return nil
}

// decodedRow is one row change decoded before the lock: the envelope plus the
// decoded task, goal or topic it carries.
type decodedRow struct {
	change RowChange
	task   Task
	goal   Goal
	topic  Topic
}

// decodeRowChange decodes a change's item before the lock is taken, so a
// malformed frame fails without touching the cache.
func decodeRowChange(ctx context.Context, change RowChange) (decodedRow, error) {
	decoded := decodedRow{change: change}
	switch change.Kind {
	case KindTask:
		if !change.Deleted {
			if err := json.Unmarshal(change.Item, &decoded.task); err != nil {
				return decodedRow{}, errors.Wrapf(ctx, err, "decode task row seq %d", change.Seq)
			}
			// The poll projects pollTaskFields, which omits task_type, stage and
			// cluster; a full event row carries them. Zero them here so the cached
			// event row equals a projected polled row and taskPageChanged's
			// reflect.DeepEqual does not report a page change on every session-only
			// update.
			decoded.task.TaskType, decoded.task.Stage, decoded.task.Cluster = "", "", nil
		}
	case KindGoal:
		if !change.Deleted {
			if err := json.Unmarshal(change.Item, &decoded.goal); err != nil {
				return decodedRow{}, errors.Wrapf(ctx, err, "decode goal row seq %d", change.Seq)
			}
		}
	case KindTopic:
		if !change.Deleted {
			if err := json.Unmarshal(change.Item, &decoded.topic); err != nil {
				return decodedRow{}, errors.Wrapf(ctx, err, "decode topic row seq %d", change.Seq)
			}
		}
	default:
		return decodedRow{}, errors.Errorf(ctx, "unknown row kind %q", change.Kind)
	}
	return decoded, nil
}

// applyRowLocked applies one decoded row change to the cached lists and bumps
// the vault's revision. The caller holds the mutex.
func (s *Source) applyRowLocked(decoded decodedRow) {
	change := decoded.change
	pageChanged := true
	switch change.Kind {
	case KindTask:
		existing, found := findTask(s.tasks, change.Vault, change, decoded.task)
		s.tasks = dropTask(s.tasks, change.Vault, change, decoded.task)
		if !change.Deleted && s.taskInPolledSet(decoded.task) {
			s.tasks = append(s.tasks, decoded.task)
		}
		// A task change that moved only updated_at / claude_session_id takes the
		// board's cheap session refresh; bumping the page revision would rebuild
		// the whole vault's task snapshot for a session write.
		if !change.Deleted && found && !taskPageChanged(existing, decoded.task) {
			pageChanged = false
		}
	case KindGoal:
		s.goals = dropGoal(s.goals, change.Vault, change.ID)
		if !change.Deleted {
			s.goals = append(s.goals, decoded.goal)
		}
	case KindTopic:
		s.topics = dropTopic(s.topics, change.Vault, change.ID)
		if !change.Deleted {
			s.topics = append(s.topics, decoded.topic)
		}
	}
	s.bumpRevisionLocked(change.Vault, pageChanged)
}

// findTask returns the cached task the change addresses.
func findTask(tasks []Task, vault string, change RowChange, item Task) (Task, bool) {
	for _, t := range tasks {
		if matchesVault(t.Vault, vault) && taskChangeMatches(t, change, item) {
			return t, true
		}
	}
	return Task{}, false
}

// taskChangeMatches reports whether a cached task row is the one the change
// addresses. A row is identified by its path, its task_identifier id and its
// title; the envelope id is whichever of those the emitting write carried — the
// page name at create, the task_identifier once stamped — so it is compared
// against all three rather than trusted as the cache key. When both sides name
// a path, the path decides: two rows can share a title but not a path.
func taskChangeMatches(t Task, change RowChange, item Task) bool {
	for _, p := range []string{item.Path, change.Path} {
		if p == "" {
			continue
		}
		if t.Path != "" {
			return t.Path == p
		}
		break
	}
	for _, key := range []string{change.ID, item.ID, item.Title} {
		if key != "" && (t.Path == key || t.ID == key || t.Title == key) {
			return true
		}
	}
	return false
}

// taskPageChanged reports whether the page-derived fields of two task rows
// differ. The session-volatile fields are masked first, so a session-only
// move is not a page change.
func taskPageChanged(a, b Task) bool {
	a.UpdatedAt, b.UpdatedAt = "", ""
	a.ClaudeSessionID, b.ClaudeSessionID = nil, nil
	a.ClaudeSessionHost, b.ClaudeSessionHost = nil, nil
	return !reflect.DeepEqual(a, b)
}

// taskInPolledSet reports whether a task belongs in the polled cache: every
// open status, plus a completion inside the lookback window. An unparseable
// updated_at counts as in-set so a malformed timestamp does not hide a row.
// polledOpenStatuses are the task statuses the poll fetches unconditionally.
// The event path's in-set predicate reads the same list, so the two cannot drift.
var polledOpenStatuses = []string{"todo", "next", "in_progress", "hold", "backlog"}

// pollTaskFields is the vault-api `fields=` projection for the poll and
// on-demand task-list queries. It is the union of every field vault-ui's
// rendering path reads:
//
//   - pkg/vaultapi/listop.go TaskListItem: title, status, assignee, priority,
//     vault, defer_date, planned_date, due_date, claude_session_id,
//     claude_session_host, phase,
//     updated_at, completed_date, goals, flag, flag_set_by, flag_set_at,
//     stopped, stop_date, blocked_by.
//   - pkg/board/tasks.go taskPageFieldsFromSource: title, open_questions, jira,
//     mode, role, running, running_set.
//   - pkg/board/tasks.go taskStatuses and pkg/board/topics.go sourceTaskNames:
//     title, status.
//   - pkg/vaultapi/source.go TaskVolatile and its pending overlay: title,
//     updated_at, claude_session_id, claude_session_host, flag, assignee, phase, status.
//   - pkg/vaultapi/storage.go taskStorage: title, id, path.
//   - pkg/vaultapiread/task.go taskShow: title, status, phase, assignee,
//     claude_session_id, vault.
//   - pkg/vaultapi/source.go hashVaults: the whole Task (page hash masks
//     updated_at, claude_session_id and claude_session_host; session hash carries
//     title and those three).
//
// task_type, stage and cluster are excluded because no vault-ui code reads
// them: pkg/vaultapi/client.go is the only place the names appear.
const pollTaskFields = "id,title,path,status,phase,assignee,goals,flag,vault,updated_at,blocked_by,claude_session_id,claude_session_host,due_date,planned_date,defer_date,completed_date,priority,jira,mode,role,open_questions,stopped,stop_date,flag_set_by,flag_set_at,running,running_set"

func (s *Source) taskInPolledSet(t Task) bool {
	if slices.Contains(polledOpenStatuses, t.Status) {
		return true
	}
	if t.Status != "completed" {
		return false
	}
	updated, err := time.Parse(time.RFC3339, t.UpdatedAt)
	if err != nil {
		return true
	}
	return !updated.Before(s.completedSince(s.clock.Now().UTC().Time()))
}

// completedSince is the earliest update time a completed task may carry and
// still be polled. It is the earlier of now minus the lookback and the start of
// the local day: the board keeps a task whose completed_date is a bare date for
// that whole calendar day, so the poll must not drop it after the lookback
// alone — a task closed at 09:00 would otherwise vanish at 17:00.
func (s *Source) completedSince(now time.Time) time.Time {
	lookback := s.completedLookback
	if lookback == 0 {
		lookback = 8 * time.Hour
	}
	since := now.Add(-lookback)
	local := now.In(time.Local)
	startOfDay := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.Local)
	if startOfDay.Before(since) {
		return startOfDay
	}
	return since
}

// bumpRevisionLocked advances the named vault's page or session revision and
// marks the vault present. The caller holds the mutex.
func (s *Source) bumpRevisionLocked(vault string, pageChanged bool) {
	key := vaultKey(vault)
	rv, ok := s.revisions[key]
	if !ok {
		rv = &vaultRevision{}
		s.revisions[key] = rv
	}
	if pageChanged {
		rv.page++
	} else {
		rv.session++
	}
	rv.present = true
}

// dropTask returns a copy of tasks without the row the change addresses. It
// never mutates the input: a reader may hold the published slice.
func dropTask(tasks []Task, vault string, change RowChange, item Task) []Task {
	out := make([]Task, 0, len(tasks))
	for _, t := range tasks {
		if matchesVault(t.Vault, vault) && taskChangeMatches(t, change, item) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// dropGoal returns a copy of goals without the row matching vault and id.
func dropGoal(goals []Goal, vault, id string) []Goal {
	out := make([]Goal, 0, len(goals))
	for _, g := range goals {
		if matchesVault(g.Vault, vault) && goalIdentity(g) == id {
			continue
		}
		out = append(out, g)
	}
	return out
}

// dropTopic returns a copy of topics without the row matching vault and id.
func dropTopic(topics []Topic, vault, id string) []Topic {
	out := make([]Topic, 0, len(topics))
	for _, t := range topics {
		if matchesVault(t.Vault, vault) && topicIdentity(t) == id {
			continue
		}
		out = append(out, t)
	}
	return out
}

// goalIdentity is a goal's id, falling back to the title when the server
// reports no id. The event envelope's id is the same field.
func goalIdentity(g Goal) string {
	if g.ID == "" {
		return g.Title
	}
	return g.ID
}

// topicIdentity is a topic's id, falling back to the title when the server
// reports no id. The event envelope's id is the same field.
func topicIdentity(t Topic) string {
	if t.ID == "" {
		return t.Title
	}
	return t.ID
}

// poll fetches every list and advances the revision only when the content
// changed. A failed fetch keeps the last-good cache (the board serves
// last-known rows; the unavailable state is a later step) and logs the failure.
func (s *Source) poll(ctx context.Context) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	// Record the row changes applied while this load is in flight: the lists may
	// have been read before those changes, so the swap replays them.
	s.mu.Lock()
	s.loading = true
	s.loadChanges = nil
	s.mu.Unlock()

	now := s.clock.Now().UTC().Time()

	// The board shows the open statuses plus recently completed tasks. Two
	// filtered queries fetch exactly those; the unfiltered corpus is 35 MB and
	// `aborted` alone is 4.4 MB, so it is fetched on demand instead.
	reqURL := url.Values{
		"status": slices.Clone(polledOpenStatuses),
		"fields": {pollTaskFields},
	}
	glog.Infof("vault-api poll tasks: GET /api/v1/tasks?%s", reqURL.Encode())
	envelope, err := s.client.ListTaskEnvelope(ctx, reqURL)
	if err != nil {
		glog.Warningf("vault-api poll tasks: %v", err)
		s.setLoadFailed(err)
		return errors.Wrap(ctx, err, "poll tasks")
	}

	completedURL := url.Values{
		"status":        {"completed"},
		"updated_since": {s.completedSince(now).UTC().Format(time.RFC3339)},
		"fields":        {pollTaskFields},
	}
	glog.Infof("vault-api poll tasks: GET /api/v1/tasks?%s", completedURL.Encode())
	completed, err := s.client.ListTaskEnvelope(ctx, completedURL)
	if err != nil {
		glog.Warningf("vault-api poll completed tasks: %v", err)
		s.setLoadFailed(err)
		return errors.Wrap(ctx, err, "poll completed tasks")
	}

	tasks := mergeTasks(envelope.Items, completed.Items)
	vaults := envelope.Vaults
	goals, err := s.client.ListGoals(ctx)
	if err != nil {
		glog.Warningf("vault-api poll goals: %v", err)
		s.setLoadFailed(err)
		return errors.Wrap(ctx, err, "poll goals")
	}
	topics, err := s.client.ListTopics(ctx)
	if err != nil {
		glog.Warningf("vault-api poll topics: %v", err)
		s.setLoadFailed(err)
		return errors.Wrap(ctx, err, "poll topics")
	}
	hashes := hashVaults(tasks, goals, topics)

	s.mu.Lock()
	s.tasks, s.goals, s.topics = tasks, goals, topics
	s.vaults = vaults
	s.loaded = true
	s.setOutageLocked(false, s.streamDown)
	s.starting = false
	s.advanceRevisionsLocked(hashes)
	changes := s.loadChanges
	s.loading = false
	s.loadChanges = nil
	// A replayed row can be one change behind a list read after it. That is
	// brief: the stream delivers the later change next, in order.
	for _, change := range changes {
		s.applyRowLocked(change)
	}
	s.mu.Unlock()
	return nil
}

// setOutageLocked stores both failure flags and stamps the outage's start when
// the source leaves the healthy state, plus the stream-down start when the
// stream drops. A second failure during an outage keeps the first one's stamp,
// so a stream drop followed by a failed load counts as one outage, and a stream
// that drops again within streamSettle of reopening keeps the previous stamps.
// The caller holds s.mu.
func (s *Source) setOutageLocked(unavailable, streamDown bool) {
	now := s.clock.Now().Time()
	wasOutage := s.unavailable || s.streamDown
	dropped := streamDown && !s.streamDown
	flapped := dropped && !s.streamUpAt.IsZero() && now.Sub(s.streamUpAt) < streamSettle
	if !s.unavailable && !s.streamDown && (unavailable || streamDown) && !flapped {
		s.outageSince = now
	}
	if dropped && !flapped {
		s.streamDownSince = now
	}
	if s.streamDown && !streamDown {
		s.streamUpAt = now
	}
	s.unavailable = unavailable
	s.streamDown = streamDown
	// Tell the overlay about the outage edge. The Source holds s.mu and the
	// Overlay holds only its own lock and never calls back into the Source, so
	// the order is always Source.mu then Overlay.mu.
	if nowOutage := unavailable || streamDown; nowOutage != wasOutage && s.pending != nil {
		s.pending.SetOutage(nowOutage)
	}
}

// setLoadFailed records a failed full load, and whether the failure was
// vault-api still booting rather than an outage. It also drops the in-flight
// load's recorded row changes: the load failed, so there is nothing to replay
// them over.
func (s *Source) setLoadFailed(err error) {
	s.mu.Lock()
	s.setOutageLocked(true, s.streamDown)
	s.starting = IsStarting(err)
	s.loading = false
	s.loadChanges = nil
	s.mu.Unlock()
}

// Starting reports whether the source is unavailable only because vault-api is
// still building its first index — the frontend then shows "starting", not
// "unavailable".
func (s *Source) Starting() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.unavailable && s.starting
}

// RefreshReadiness reads vault-api's readiness and stores the attached vaults it
// cannot index and those it is still indexing. It reports whether either set
// changed, so the caller can wake an open board only when there is something new
// to show. A failed read keeps the previous sets: readiness is advisory while the lists still load, and
// blanking it would hide a vault that is still down.
func (s *Source) RefreshReadiness(ctx context.Context) (bool, error) {
	if s.readiness == nil {
		return false, nil
	}
	readiness, err := s.readiness.Readiness(ctx)
	if err != nil {
		return false, errors.Wrap(ctx, err, "read readiness")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Equal(s.unavailableVaults, readiness.UnavailableVaults) &&
		slices.Equal(s.indexingVaults, readiness.IndexingVaults) {
		return false, nil
	}
	s.unavailableVaults = slices.Clone(readiness.UnavailableVaults)
	s.indexingVaults = slices.Clone(readiness.IndexingVaults)
	return true, nil
}

// UnavailableVaults returns the attached vaults the last readiness read named as
// having no built index. Nil means "no claim" — no readiness read has landed, or
// the server predates the field — and must not read as "every vault is fine".
func (s *Source) UnavailableVaults() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.unavailableVaults)
}

// IndexingVaults returns the attached vaults the last readiness read named as
// still building their first index. Nil means "no claim", as in UnavailableVaults.
func (s *Source) IndexingVaults() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.indexingVaults)
}

// setStreamDown records whether the event stream is currently disconnected.
func (s *Source) setStreamDown(down bool) {
	s.mu.Lock()
	s.setOutageLocked(s.unavailable, down)
	s.mu.Unlock()
}

// loadFailed reports whether the last full load failed, ignoring the stream
// state. The EventStream's load-retry loop keys on this: a stream outage is the
// reconnect loop's concern, not this flag's.
func (s *Source) loadFailed() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.unavailable
}

// inOutage reports whether the event stream is disconnected or the last full
// load failed, from the first failure on. Recovery keys on this; the banner
// keys on Unavailable, which waits.
func (s *Source) inOutage() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.unavailable || s.streamDown
}

// bannerStateLocked computes both banner levels from one reading of the
// outage state. The caller holds s.mu (read or write).
func (s *Source) bannerStateLocked() (unavailable, degraded bool) {
	if !s.unavailable && !s.streamDown {
		return false, false
	}
	now := s.clock.Now().Time()
	// Red: never loaded (no last-known rows to serve), vault-api answering that
	// it is still booting, or a stream down for unavailableGrace. A failed load
	// with a connected stream is never red, however long it lasts.
	if !s.loaded || (s.unavailable && s.starting) ||
		(s.streamDown && now.Sub(s.streamDownSince) >= unavailableGrace) {
		return true, false
	}
	if now.Sub(s.outageSince) >= degradedGrace {
		return false, true
	}
	return false, false
}

// bannerState returns the state the board's banners render, read under one lock
// so its fields always describe the same moment.
func (s *Source) bannerState() outageState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	unavailable, degraded := s.bannerStateLocked()
	return outageState{
		unavailable: unavailable,
		degraded:    degraded,
		starting:    s.unavailable && s.starting,
	}
}

// Unavailable reports whether the frontend should show the red "vault-api
// unavailable" banner: the source is in an outage and either never loaded,
// vault-api answered that it is still booting, or the event stream has been
// down for unavailableGrace. A failed load with a connected stream is never
// red, however long it lasts: one slow list read on a loaded host recovers on
// the next retry and a red banner for it is a false alarm.
func (s *Source) Unavailable() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	unavailable, _ := s.bannerStateLocked()
	return unavailable
}

// Degraded reports whether the frontend should show the amber "vault-api slow
// or reconnecting" banner: the source has been in an outage for degradedGrace
// and is not Unavailable.
func (s *Source) Degraded() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, degraded := s.bannerStateLocked()
	return degraded
}

// IndexedVaults returns the vaults vault-api reported serving on the last
// successful poll, or nil when no poll has landed or the server predates the
// field. Nil means "no coverage claim" — it must not read as "covers nothing".
func (s *Source) IndexedVaults() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.vaults)
}

// Assignees reads the vault-scoped assignee list from vault-api and merges the
// pending board writes on top. The index it reads includes completed and aborted
// rows, so an assignee who appears only on one of those is not dropped.
//
// A 4xx StatusError means the endpoint rejected the request; retrying without the
// filter would widen a vault-scoped dropdown to every vault, so it fails closed.
// The pending union still uses the vaults passed in. A nil client (the data-only
// test seam) serves only the pending values.
func (s *Source) Assignees(ctx context.Context, vaults []string) ([]string, bool, error) {
	if s.client == nil {
		named, hasUnassigned := s.pending.PendingAssignees(vaults)
		return named, hasUnassigned, nil
	}
	list, err := s.client.ListAssignees(ctx, vaults)
	if err != nil {
		var statusErr StatusError
		if stderrors.As(err, &statusErr) {
			// A 4xx means the endpoint rejected the request; retrying unfiltered
			// would widen a vault-scoped dropdown to every vault, so fail closed.
			glog.Warningf("vault-api assignees rejected the request (status %d): %v",
				statusErr.Code, err)
		}
		return nil, false, errors.Wrap(ctx, err, "list assignees")
	}

	named := make([]string, 0, len(list.Named))
	seen := make(map[string]bool, len(list.Named))
	for _, name := range list.Named {
		if seen[name] {
			continue
		}
		seen[name] = true
		named = append(named, name)
	}
	pendingNamed, pendingUnassigned := s.pending.PendingAssignees(vaults)
	for _, name := range pendingNamed {
		if seen[name] {
			continue
		}
		seen[name] = true
		named = append(named, name)
	}
	return named, list.HasUnassigned || pendingUnassigned, nil
}

// Tasks returns the cached tasks for the named vault.
func (s *Source) Tasks(vaultName string) []Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return filterTasks(s.tasks, vaultName)
}

// TasksForStatus returns the tasks for the named vault at the given status.
// `aborted` is not in the polled set — fetching it costs 4.4 MB — so it is
// fetched on demand, filtered to the vault. Every other status is already in
// the cache. A nil client (the data-only test seam) falls back to the cache.
func (s *Source) TasksForStatus(
	ctx context.Context,
	vaultName string,
	status string,
) ([]Task, error) {
	if status != "aborted" || s.client == nil {
		return s.Tasks(vaultName), nil
	}
	envelope, err := s.client.ListTaskEnvelope(ctx, url.Values{
		"status": {status},
		"vault":  {vaultName},
		"fields": {pollTaskFields},
	})
	if err != nil {
		glog.Warningf("vault-api tasks for status %s: %v", status, err)
		return nil, errors.Wrapf(ctx, err, "list tasks for status %s", status)
	}
	return filterTasks(envelope.Items, vaultName), nil
}

// mergeTasks merges the default-status and completed-status item slices,
// deduping by vault and id (falling back to the title when id is empty). The
// default slice comes first; when both slices carry the same key the row with
// the newer `updated_at` wins, so a task reopened between the two queries is not
// rendered as completed.
func mergeTasks(defaultStatus, completed []Task) []Task {
	merged := make([]Task, 0, len(defaultStatus)+len(completed))
	index := make(map[string]int, len(defaultStatus)+len(completed))
	add := func(t Task) {
		key := taskMergeKey(t)
		if at, ok := index[key]; ok {
			if taskUpdatedAfter(t, merged[at]) {
				merged[at] = t
			}
			return
		}
		index[key] = len(merged)
		merged = append(merged, t)
	}
	for _, t := range defaultStatus {
		add(t)
	}
	for _, t := range completed {
		add(t)
	}
	return merged
}

// taskMergeKey is the dedup key for mergeTasks: the item id, falling back to
// the title when the server reports no id.
func taskMergeKey(t Task) string {
	return t.Vault + "\x00" + taskIdentity(t)
}

// taskIdentity is a task's id, falling back to the title when the server
// reports no id. The poll's merge and the event apply use the same identity.
func taskIdentity(t Task) string {
	if t.ID == "" {
		return t.Title
	}
	return t.ID
}

// taskUpdatedAfter reports whether a is strictly newer than b by `updated_at`.
// An unparseable timestamp never wins, so the default-status row is kept.
func taskUpdatedAfter(a, b Task) bool {
	at, aerr := time.Parse(time.RFC3339, a.UpdatedAt)
	bt, berr := time.Parse(time.RFC3339, b.UpdatedAt)
	if aerr != nil || berr != nil {
		return false
	}
	return at.After(bt)
}

// Goals returns the cached goals for the named vault.
func (s *Source) Goals(vaultName string) []Goal {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return filterGoals(s.goals, vaultName)
}

// Topics returns the cached topics for the named vault.
func (s *Source) Topics(vaultName string) []Topic {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return filterTopics(s.topics, vaultName)
}

// TaskVolatileFields is a task's session-volatile projection: the fields a
// session-only source move can change, with the pending-write overlay applied.
type TaskVolatileFields struct {
	Title             string
	UpdatedAt         string
	ClaudeSessionID   string
	ClaudeSessionHost string
}

// TaskVolatile returns each task's current `updated_at` and
// `claude_session_id` for the named vault, with the pending-write overlay
// applied the same way the list path applies it (NewListOperation).
//
// The board's session refresh reads these instead of the raw cached rows: a
// write records its `claude_session_id` on the overlay and deliberately does not
// refresh the source, so the overlay is the only carrier of the new value until
// the next load. A refresh that read the raw rows would revert a card the full
// build had just shown with the written session id.
func (s *Source) TaskVolatile(vaultName string) []TaskVolatileFields {
	tasks := s.Tasks(vaultName)
	out := make([]TaskVolatileFields, 0, len(tasks))
	for _, t := range tasks {
		values := s.pending.Apply(vaultName, KindTask, t.Title, OverlayValues{
			Flag: t.Flag, Assignee: t.Assignee, Phase: t.Phase, Status: t.Status,
			ClaudeSessionID: deref(t.ClaudeSessionID),
		})
		out = append(out, TaskVolatileFields{
			Title:             t.Title,
			UpdatedAt:         t.UpdatedAt,
			ClaudeSessionID:   values.ClaudeSessionID,
			ClaudeSessionHost: sessionHost(t.ClaudeSessionID, t.ClaudeSessionHost, values.ClaudeSessionID),
		})
	}
	return out
}

// Revision implements board.IndexRevisions: the named vault's page revision,
// the counter that advances when any page-derived field of that vault's tasks,
// goals or topics changes. The pending-write overlay is folded in because the
// board caches its task snapshot by this revision, so a write recorded on the
// overlay must move it or the cached pre-write rows are served. The overlay's
// contribution is read per vault, so a write to one vault moves only that
// vault's revision and does not rebuild the others' snapshots.
func (s *Source) Revision(vaultName string) uint64 {
	s.mu.RLock()
	var page uint64
	if rv, ok := s.revisions[vaultKey(vaultName)]; ok {
		page = rv.page
	}
	s.mu.RUnlock()
	return page + s.pending.Version(vaultName)
}

// PendingVersion returns the named vault's pending-write overlay version, which
// advances whenever that vault's overlaid values change — a recorded write, a
// field vault-api caught up on, or an expiry. The board folds it into its
// task-list body-cache signal vector, so a recorded write drops a held body
// before any snapshot rebuild publishes.
func (s *Source) PendingVersion(vaultName string) uint64 {
	return s.pending.Version(vaultName)
}

// SessionRevision returns the named vault's session revision, the counter that
// advances when only a task's session-derived fields (`updated_at` and
// `claude_session_id`) changed. The board feeds it into the task-list store's
// session generation, so such a change takes the cheap refresh path instead of
// a full rebuild. The pending-write overlay is not folded in here: a pending
// write already moves Revision, so it always takes the page path.
func (s *Source) SessionRevision(vaultName string) uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if rv, ok := s.revisions[vaultKey(vaultName)]; ok {
		return rv.session
	}
	return 0
}

// advanceRevisionsLocked applies one poll's per-vault hashes. It creates an
// entry for a vault seen for the first time, advances a counter when that
// vault's hash moved, and advances a vault's counters once when its items
// disappear so a reader rebuilds to empty rather than serving them forever. It
// reports whether anything advanced. The caller holds the mutex.
func (s *Source) advanceRevisionsLocked(hashes map[string]vaultHashes) bool {
	changed := false
	for name, h := range hashes {
		rv, ok := s.revisions[name]
		if !ok {
			rv = &vaultRevision{}
			s.revisions[name] = rv
		}
		if !rv.present || rv.pageHash != h.page {
			rv.pageHash = h.page
			rv.page++
			changed = true
		}
		if !rv.present || rv.sessionHash != h.session {
			rv.sessionHash = h.session
			rv.session++
			changed = true
		}
		rv.present = true
	}
	for name, rv := range s.revisions {
		if !rv.present {
			continue
		}
		if _, ok := hashes[name]; ok {
			continue
		}
		rv.present = false
		rv.page++
		rv.session++
		changed = true
	}
	return changed
}

// vaultRevision is one vault's two monotonic counters and the hashes they were
// last advanced for. present records whether the last poll still carried the
// vault, so a vault that disappears advances once rather than every poll.
type vaultRevision struct {
	pageHash    [32]byte
	sessionHash [32]byte
	page        uint64
	session     uint64
	present     bool
}

// vaultHashes is one vault's page and session content hashes.
type vaultHashes struct {
	page    [32]byte
	session [32]byte
}

// vaultLists is one vault's slice of the three lists, grouped so each vault is
// hashed on its own.
type vaultLists struct {
	tasks  []Task
	goals  []Goal
	topics []Topic
}

// hashVaults groups the three lists by vault and hashes each vault's content.
// The page hash covers every task field except the two session-volatile ones,
// plus every goal and topic field; the session hash covers only the volatile
// fields, with the task's title so a change in the task set moves it too.
func hashVaults(tasks []Task, goals []Goal, topics []Topic) map[string]vaultHashes {
	lists := map[string]*vaultLists{}
	group := func(name string) *vaultLists {
		key := vaultKey(name)
		l, ok := lists[key]
		if !ok {
			l = &vaultLists{}
			lists[key] = l
		}
		return l
	}
	for _, t := range tasks {
		l := group(t.Vault)
		l.tasks = append(l.tasks, t)
	}
	for _, g := range goals {
		l := group(g.Vault)
		l.goals = append(l.goals, g)
	}
	for _, t := range topics {
		l := group(t.Vault)
		l.topics = append(l.topics, t)
	}
	out := make(map[string]vaultHashes, len(lists))
	for name, l := range lists {
		out[name] = l.hashes()
	}
	return out
}

// hashes returns the vault's page and session hashes.
func (l *vaultLists) hashes() vaultHashes {
	pageTasks := make([]Task, len(l.tasks))
	for i, t := range l.tasks {
		t.UpdatedAt = ""
		t.ClaudeSessionID = nil
		t.ClaudeSessionHost = nil
		pageTasks[i] = t
	}
	page := hashJSON(struct {
		Tasks  []Task  `json:"tasks"`
		Goals  []Goal  `json:"goals"`
		Topics []Topic `json:"topics"`
	}{pageTasks, l.goals, l.topics})

	sessionTasks := make([]sessionTask, len(l.tasks))
	for i, t := range l.tasks {
		sessionTasks[i] = sessionTask{
			Title:             t.Title,
			UpdatedAt:         t.UpdatedAt,
			ClaudeSessionID:   t.ClaudeSessionID,
			ClaudeSessionHost: t.ClaudeSessionHost,
		}
	}
	session := hashJSON(struct {
		Tasks []sessionTask `json:"tasks"`
	}{sessionTasks})

	return vaultHashes{page: page, session: session}
}

// sessionTask is the session-volatile projection of a task: the fields a
// live session writes, plus the title so a change in the task set moves the
// session hash as well.
type sessionTask struct {
	Title             string  `json:"title"`
	UpdatedAt         string  `json:"updated_at"`
	ClaudeSessionID   *string `json:"claude_session_id"`
	ClaudeSessionHost *string `json:"claude_session_host"`
}

// vaultKey normalises a vault name for the per-vault revision maps. vault-ui's
// display name title-cases the vault-cli key while vault-api reports it raw, so
// the two differ only by case — the same comparison filterTasks makes.
func vaultKey(vaultName string) string {
	return strings.ToLower(vaultName)
}

// hashJSON hashes the JSON of v so a change in any field it carries advances
// the revision. The types hashed here marshal unconditionally; an error would
// be a programming fault, so return a zero hash and let the caller's change
// detection compare it (it differs from any prior non-zero hash).
func hashJSON(v any) [32]byte {
	payload, err := json.Marshal(v)
	if err != nil {
		return [32]byte{}
	}
	return sha256.Sum256(payload)
}

func filterTasks(all []Task, vaultName string) []Task {
	if vaultName == "" {
		return all
	}
	out := make([]Task, 0, len(all))
	for _, t := range all {
		if matchesVault(t.Vault, vaultName) {
			out = append(out, t)
		}
	}
	return out
}

func filterGoals(all []Goal, vaultName string) []Goal {
	if vaultName == "" {
		return all
	}
	out := make([]Goal, 0, len(all))
	for _, g := range all {
		if matchesVault(g.Vault, vaultName) {
			out = append(out, g)
		}
	}
	return out
}

func filterTopics(all []Topic, vaultName string) []Topic {
	if vaultName == "" {
		return all
	}
	out := make([]Topic, 0, len(all))
	for _, t := range all {
		if matchesVault(t.Vault, vaultName) {
			out = append(out, t)
		}
	}
	return out
}

// matchesVault compares a vault-api item's vault name to the board's. vault-ui
// derives its display name by title-casing the vault-cli key (or a vault_name
// override), while vault-api reports the raw vault-cli name, so the two differ
// only by case for the common vault — compare case-insensitively.
func matchesVault(itemVault, boardVault string) bool {
	return strings.EqualFold(itemVault, boardVault)
}
