// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package api holds the wire request and response types for the vault-ui HTTP
// API. The JSON field names are the contract the frozen frontend depends on.
//
// Nullability is load-bearing: an unset field serializes as JSON null, so
// nullable fields use pointer types and nullable lists stay nil so
// encoding/json emits null rather than [].
package api

import "github.com/bborbe/vault/pkg/domain"

// VaultResponse is one configured vault.
type VaultResponse struct {
	Name         string `json:"name"`
	VaultPath    string `json:"vault_path"`
	TasksFolder  string `json:"tasks_folder"`
	ClaudeScript string `json:"claude_script"`
	// Source reports whether vault-api serves this vault: true when it appears
	// in the coverage set, false when the set is known and omits it, and null
	// when the set is unknown (no poll yet, or a server that predates the
	// field). It is a pointer precisely so "unknown" is not rendered as
	// "unserved".
	Source *bool `json:"source"`
}

// AssigneesResponse is the distinct assignee set across the selected vaults.
type AssigneesResponse struct {
	Named         []string `json:"named"`
	HasUnassigned bool     `json:"has_unassigned"`
}

// TaskResponse is the wire shape of a task card.
type TaskResponse struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Status        string  `json:"status"`
	Phase         *string `json:"phase"`
	ProjectPath   *string `json:"project_path"`
	Description   *string `json:"description"`
	ModifiedDate  *string `json:"modified_date"`
	CompletedDate *string `json:"completed_date"`
	ObsidianURL   string  `json:"obsidian_url"`
	DeferDate     *string `json:"defer_date"`
	// DeferAt is DeferDate as one RFC3339 UTC instant, null when the page carries
	// no readable date. An open board derives Upcoming and Deferred from it, so a
	// card follows a changed date and the clock without a list load.
	DeferAt         *string `json:"defer_at"`
	PlannedDate     *string `json:"planned_date"`
	DueDate         *string `json:"due_date"`
	Priority        any     `json:"priority"`
	Category        *string `json:"category"`
	Recurring       *string `json:"recurring"`
	ClaudeSessionID *string `json:"claude_session_id"`
	// ClaudeSessionHost names the machine or cluster that created
	// ClaudeSessionID; null means unknown.
	ClaudeSessionHost    *string  `json:"claude_session_host"`
	ClaudeSessionStarted *string  `json:"claude_session_started"`
	Assignee             *string  `json:"assignee"`
	BlockedBy            []string `json:"blocked_by"`
	Blocked              bool     `json:"blocked"`
	Blockers             []string `json:"blockers"`
	Upcoming             bool     `json:"upcoming"`
	// Deferred is true when the row's `defer_date` falls beyond the upcoming
	// window: the row is emitted rather than hidden and the card renders it
	// parked. It is always emitted (no omitempty), false when the row is not
	// deferred or its defer is inside the window. Upcoming and Deferred are
	// never both true.
	Deferred          bool     `json:"deferred"`
	RecentlyCompleted bool     `json:"recently_completed"`
	Vault             string   `json:"vault"`
	Goals             []string `json:"goals"`
	Flag              bool     `json:"flag"`
	// FlagSetBy is who set the flag, as the page records it: "operator" or
	// "legacy" is the operator's own flag and counts as wanted running, any other
	// value or "" does not. Always emitted, "" when the page carries none — the
	// shape vault-api's row frames use. It is never overlaid with a pending
	// write, so a reader can tell a landed flag write from a queued one.
	FlagSetBy string `json:"flag_set_by"`
	// Stopped is true while the page's Stop mark is in force: the page carries
	// `stopped:` and the operator has not flagged it again since its
	// `stop_date` (the stand-down ordering claude-supervisor applies, resolved
	// when the list item is built). Always emitted. Read from the page, so a
	// stopped-but-still-live card shows as stopped after a full page reload,
	// not only in the browser that pressed Stop.
	Stopped      bool    `json:"stopped"`
	ActivityDate *string `json:"activity_date"`
	// SessionState is claude-wrapper's per-row answer verbatim: one of
	// `no session`, `starting`, `live`, `closing` or `unknown` (null only when
	// no wrapper source is wired).
	SessionState *string `json:"session_state"`
	// SessionReason is retained for wire compatibility; the state now comes from
	// claude-wrapper's per-row endpoint, so it is always null.
	SessionReason *string `json:"session_reason"`
	// Location is retained for wire compatibility; the state now comes from
	// claude-wrapper's per-row endpoint, so it is always null.
	Location *string `json:"location"`
	// JumpPane is the WezTerm pane claude-wrapper's per-row answer reports for
	// the card (interactive live sessions only), null when empty.
	JumpPane *string `json:"jump_pane"`
	// Detachable is true when dtach holds the live session, so its tab can be
	// closed while the session keeps running. claude-wrapper decides it.
	Detachable bool `json:"detachable"`
	// SessionType is claude-wrapper's per-row session type: "headless",
	// "interactive" or null when empty. It is not Mode, which only says how the
	// next Start should open the row.
	SessionType *string `json:"session_type"`
	// SessionStateStale reports whether the cached session answer is stale: true
	// after a failed refresh that kept the last answer, false when fresh, and
	// null when the cache has no answer for the row.
	SessionStateStale *bool `json:"session_state_stale"`
	// Jira is the task page's own `jira:` frontmatter value, carried verbatim —
	// in the vaults it is as often a bare key as a full browse URL. It is Go-only
	// (see the package doc) and always emitted, null when the page carries no
	// `jira:` key, so a card can badge the task's own ticket rather than the key
	// guessed from its title.
	Jira *string `json:"jira"`
	// OpenQuestions is the task's Open Questions section, in section order. It is
	// Go-only (see the package doc) and always non-nil, so it serialises as []
	// rather than null and a task with no such section still carries the key.
	OpenQuestions []domain.OpenQuestion `json:"open_questions"`
	// Mode is the page's own `mode:` frontmatter value — the execution mode the
	// row opens with. It is carried verbatim because the field is free-form on
	// disk, and the key is always emitted (no omitempty), so a page declaring no
	// mode reads back as "mode": null rather than vanishing from the payload.
	Mode *string `json:"mode"`
	// Role is the page's own `role:` frontmatter value — who the session behind
	// the row is for: `human`, `agent` or `manager`. Null when the page declares
	// none, which is a real state (96 of the 365 open tasks in the primary vault),
	// so the key is always emitted and never defaulted: a default would report an
	// owner the page never named. It is what separates the operator's own work
	// from the fleet's, which `assignee` cannot do.
	Role *string `json:"role"`
	// HoldReason is why claude-wrapper's flagged tick holds this card instead of
	// opening it, read from the wrapper's openable endpoint. It is Go-only and
	// always emitted: null when the wrapper does not hold the row, or when the
	// wrapper cannot be reached (fail-open — the card simply shows no reason).
	HoldReason *HoldResponse `json:"hold_reason"`
	// FlaggedState is claude-wrapper's coarse verdict for the row, read from the
	// wrapper's flagged-states endpoint. It is Go-only and always emitted: null
	// when the row is unflagged or no lookup is wired. It is separate from the
	// hold: the hold is why the tick did not open the row, this is the wrapper's
	// verdict on the row.
	FlaggedState *FlaggedStateResponse `json:"flagged_state"`
	// Running is the page's own `running:` frontmatter value — what the page
	// says should run. Always emitted (no omitempty); false when the page
	// carries no `running` key, so a reader checks RunningSet to tell an
	// explicit `running: false` from an absent field.
	Running bool `json:"running"`
	// RunningSet reports whether the page carries a `running` key at all, on
	// the same terms vault-api serves it. Always emitted.
	RunningSet bool `json:"running_set"`
}

// GoalResponse is the wire shape of a goal card.
type GoalResponse struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Status *string `json:"status"`
	// Phase is the goal's own `phase:` frontmatter value, on the same terms as
	// TaskResponse.Phase: the key is always emitted and is null when the goal
	// carries none. The board groups goals into phase columns, exactly as it
	// groups tasks, so a goal without a phase lands in the "—" column.
	Phase       *string `json:"phase"`
	Priority    any     `json:"priority"`
	ObsidianURL string  `json:"obsidian_url"`
	DeferDate   *string `json:"defer_date"`
	// DeferAt is DeferDate as one RFC3339 UTC instant, null when the page carries
	// no readable date. An open board derives Upcoming and Deferred from it, so a
	// card follows a changed date and the clock without a list load.
	DeferAt         *string `json:"defer_at"`
	TargetDate      *string `json:"target_date"`
	CompletedDate   *string `json:"completed_date"`
	Vault           string  `json:"vault"`
	ClaudeSessionID *string `json:"claude_session_id"`
	// ClaudeSessionHost names the machine or cluster that created
	// ClaudeSessionID; null means unknown.
	ClaudeSessionHost    *string  `json:"claude_session_host"`
	ClaudeSessionStarted *string  `json:"claude_session_started"`
	Assignee             *string  `json:"assignee"`
	BlockedBy            []string `json:"blocked_by"`
	Blocked              bool     `json:"blocked"`
	Blockers             []string `json:"blockers"`
	Upcoming             bool     `json:"upcoming"`
	// Deferred is true when the goal's `defer_date` falls beyond the upcoming
	// window, on the same terms as TaskResponse.Deferred: always emitted, false
	// when the goal is not deferred or its defer is inside the window. Upcoming
	// and Deferred are never both true.
	Deferred     bool    `json:"deferred"`
	ActivityDate *string `json:"activity_date"`
	// SessionState is claude-wrapper's per-row answer verbatim, on the same
	// terms as TaskResponse.SessionState.
	SessionState *string `json:"session_state"`
	// SessionReason is retained for wire compatibility and is always null, on
	// the same terms as TaskResponse.SessionReason.
	SessionReason *string `json:"session_reason"`
	// Flag is the same picked-for-today marker a task carries. The key is always
	// emitted (no omitempty), so a cleared flag reads back as "flag": false
	// rather than vanishing from the payload.
	Flag bool `json:"flag"`
	// FlagSetBy is who set the flag, on the same terms as
	// TaskResponse.FlagSetBy.
	FlagSetBy string `json:"flag_set_by"`
	// Stopped is true while the goal page's Stop mark is in force, on the same
	// terms as TaskResponse.Stopped.
	Stopped bool `json:"stopped"`
	// Location is retained for wire compatibility and is always null, on the
	// same terms as TaskResponse.Location.
	Location *string `json:"location"`
	// JumpPane is the WezTerm pane claude-wrapper's per-row answer reports for
	// the goal, on the same terms as TaskResponse.JumpPane.
	JumpPane *string `json:"jump_pane"`
	// Detachable is true when dtach holds the live session, so its tab can be
	// closed while the session keeps running. claude-wrapper decides it.
	Detachable bool `json:"detachable"`
	// SessionType is claude-wrapper's per-row session type for the goal, on the
	// same terms as TaskResponse.SessionType.
	SessionType *string `json:"session_type"`
	// SessionStateStale reports whether the cached session answer is stale, on
	// the same terms as TaskResponse.SessionStateStale.
	SessionStateStale *bool `json:"session_state_stale"`
	// Mode is the goal page's own `mode:` frontmatter value, carried verbatim
	// and null when the page carries none, on the same terms as
	// TaskResponse.Mode.
	Mode *string `json:"mode"`
	// Jira is the goal page's own `jira:` frontmatter value, carried verbatim —
	// a bare key or a full browse URL — and null when the page carries none, on
	// the same terms as TaskResponse.Jira. The card badges from it and falls
	// back to the title's key, so a goal whose filename does not lead with the
	// key still shows its ticket.
	Jira *string `json:"jira"`
	// HoldReason is the wrapper's hold reason for the goal, on the same terms as
	// TaskResponse.HoldReason.
	HoldReason *HoldResponse `json:"hold_reason"`
	// FlaggedState is the wrapper's verdict for the goal, on the same terms as
	// TaskResponse.FlaggedState.
	FlaggedState *FlaggedStateResponse `json:"flagged_state"`
	// Running is the page's own `running:` frontmatter value — what the page
	// says should run. Always emitted (no omitempty); false when the page
	// carries no `running` key, so a reader checks RunningSet to tell an
	// explicit `running: false` from an absent field.
	Running bool `json:"running"`
	// RunningSet reports whether the page carries a `running` key at all, on
	// the same terms vault-api serves it. Always emitted.
	RunningSet bool `json:"running_set"`
}

// TopicResponse is the wire shape of a topic list entry.
type TopicResponse struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	// Phase is the topic's own `phase:` frontmatter value, on the same terms as
	// GoalResponse.Phase: always emitted, null when the topic carries none, and
	// the board's column discriminator for the Topics view.
	Phase *string `json:"phase"`
	// SessionState is claude-wrapper's per-row answer verbatim, on the same
	// terms as GoalResponse.SessionState.
	SessionState *string `json:"session_state"`
	// SessionReason is retained for wire compatibility and is always null, on
	// the same terms as GoalResponse.SessionReason.
	SessionReason *string `json:"session_reason"`
	// ClaudeSessionID is the topic page's own `claude_session_id` frontmatter
	// value, on the same terms as GoalResponse.ClaudeSessionID: always emitted,
	// null when the page records none. It is the id the card's Resume button
	// hands to `claude --resume`.
	ClaudeSessionID *string `json:"claude_session_id"`
	// ClaudeSessionHost is on the same terms as GoalResponse.ClaudeSessionHost.
	ClaudeSessionHost *string `json:"claude_session_host"`
	// Location is retained for wire compatibility and is always null, on the
	// same terms as GoalResponse.Location.
	Location *string `json:"location"`
	// JumpPane is the WezTerm pane claude-wrapper's per-row answer reports for
	// the topic, on the same terms as TaskResponse.JumpPane.
	JumpPane *string `json:"jump_pane"`
	// Detachable is true when dtach holds the live session, so its tab can be
	// closed while the session keeps running. claude-wrapper decides it.
	Detachable bool `json:"detachable"`
	// SessionType is claude-wrapper's per-row session type for the topic, on the
	// same terms as TaskResponse.SessionType.
	SessionType *string `json:"session_type"`
	// SessionStateStale reports whether the cached session answer is stale, on
	// the same terms as TaskResponse.SessionStateStale.
	SessionStateStale *bool `json:"session_state_stale"`
	// ClaudeSessionStarted is the durable launch marker a Start writes, on the
	// same terms as GoalResponse.ClaudeSessionStarted: always emitted, null when
	// no launch is in flight, so the card can render "Starting…" across a
	// reload.
	ClaudeSessionStarted *string `json:"claude_session_started"`
	// Flag is the same picked-for-today marker a task and a goal carry, on the
	// same terms as GoalResponse.Flag: always emitted, false when cleared.
	Flag bool `json:"flag"`
	// FlagSetBy is who set the flag, on the same terms as
	// TaskResponse.FlagSetBy.
	FlagSetBy   string `json:"flag_set_by"`
	Vault       string `json:"vault"`
	ObsidianURL string `json:"obsidian_url"`
	// Assignee is the topic page's own `assignee:` frontmatter value, on the
	// same terms as TaskResponse.Assignee: always emitted, null when the page
	// carries none.
	Assignee *string `json:"assignee"`
	// Priority is the topic page's `priority:` frontmatter value, on the same
	// terms as TaskResponse.Priority: nil for the zero value, the number
	// otherwise, so the key is always emitted and null when unset.
	Priority any `json:"priority"`
	// ActivityDate is the newer of the topic page's modified date and its
	// session transcript's mtime, on the same terms as
	// TaskResponse.ActivityDate: always emitted, null when neither signal is
	// present.
	ActivityDate *string `json:"activity_date"`
	// Jira is the topic page's own `jira:` frontmatter value, carried verbatim
	// and null when the page carries none, on the same terms as
	// TaskResponse.Jira.
	Jira *string `json:"jira"`
	// Blockers is the topic's blocked-by entries that are not completed yet, in
	// page order. It is always non-nil so an unblocked topic serialises as []
	// rather than null.
	Blockers []string `json:"blockers"`
	// Blocked is true only when Blockers is non-empty.
	Blocked bool `json:"blocked"`
	// Mode is the topic page's own `mode:` frontmatter value, carried verbatim
	// and null when the page carries none, on the same terms as
	// TaskResponse.Mode.
	Mode *string `json:"mode"`
	// DeferDate is the topic page's own `defer_date` frontmatter value, on the
	// same terms as TaskResponse.DeferDate: always emitted, null when the page
	// carries none. It is the value a deferred card shows as its date.
	DeferDate *string `json:"defer_date"`
	// DeferAt is DeferDate as one instant, on the same terms as
	// TaskResponse.DeferAt.
	DeferAt *string `json:"defer_at"`
	// CompletedDate is the topic page's `completed:` value, on the same terms as
	// GoalResponse.CompletedDate: always emitted, null when the page carries none.
	CompletedDate *string `json:"completed_date"`
	// Upcoming is true when the topic's `defer_date` falls inside the upcoming
	// window, on the same terms as TaskResponse.Upcoming: always emitted, false
	// when the topic is not deferred or its defer is in the past. A topic
	// deferred beyond the window is emitted with `deferred` true.
	Upcoming bool `json:"upcoming"`
	// Deferred is true when the topic's `defer_date` falls beyond the upcoming
	// window, on the same terms as TaskResponse.Deferred: always emitted, false
	// when the topic is not deferred or its defer is inside the window.
	Deferred bool `json:"deferred"`
	// HoldReason is the wrapper's hold reason for the topic, on the same terms as
	// TaskResponse.HoldReason.
	HoldReason *HoldResponse `json:"hold_reason"`
	// FlaggedState is the wrapper's verdict for the topic, on the same terms as
	// TaskResponse.FlaggedState.
	FlaggedState *FlaggedStateResponse `json:"flagged_state"`
	// Running is the page's own `running:` frontmatter value — what the page
	// says should run. Always emitted (no omitempty); false when the page
	// carries no `running` key, so a reader checks RunningSet to tell an
	// explicit `running: false` from an absent field.
	Running bool `json:"running"`
	// RunningSet reports whether the page carries a `running` key at all, on
	// the same terms vault-api serves it. Always emitted.
	RunningSet bool `json:"running_set"`
}

// HoldResponse is why claude-wrapper's flagged tick holds a row rather than
// opening it: the wrapper's reason code, a short human label for the badge, and
// the optional waiting_on detail the wrapper may carry. Every detail field is
// null (or empty) when the wrapper does not send it.
type HoldResponse struct {
	// Reason is the wrapper's reason code verbatim (e.g. "parked-until").
	Reason string `json:"reason"`
	// Label is the compact badge text (e.g. "⏰ parked until 14:00").
	Label string `json:"label"`
	// Summary is waiting_on.summary — the tooltip / second line.
	Summary *string `json:"summary"`
	// Since and Until are waiting_on.since / waiting_on.until (RFC3339).
	Since *string `json:"since"`
	Until *string `json:"until"`
	// CardID is the attention card the row waits on.
	CardID *string `json:"card_id"`
	// PRURL is the pull request the row waits on.
	PRURL *string `json:"pr_url"`
	// Blockers are the rows the wrapper reports blocking this one; always non-nil.
	Blockers []string `json:"blockers"`
	// SessionID is the session the row waits on.
	SessionID *string `json:"session_id"`
}

// FlaggedStateResponse is claude-wrapper's coarse verdict for a flagged row,
// read from the wrapper's flagged-states endpoint. Known is true only for the
// classified states — running, waiting, waiting-on-operator and broken. An
// excluded row carries State "excluded" with Known false so the card can
// suppress it; an unresolved row carries an empty State with Known false so the
// card can read it as unknown.
type FlaggedStateResponse struct {
	// State is the wrapper's verdict verbatim (e.g. "broken").
	State string `json:"state"`
	// Known is true only when State is one of the classified verdicts.
	Known bool `json:"known"`
}

// TopicDetailResponse is the wire shape of a single topic and the work it
// tracks.
type TopicDetailResponse struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Status      string   `json:"status"`
	Vault       string   `json:"vault"`
	ObsidianURL string   `json:"obsidian_url"`
	Goals       []string `json:"goals"`
	Tasks       []string `json:"tasks"`
	Unresolved  []string `json:"unresolved"`
}

// DetailResponse is the framework-shaped error body: {"detail": "..."}.
type DetailResponse struct {
	Detail string `json:"detail"`
}

// RunningReadResponse is one row's page state, read directly from the vault-api
// source. Mode is "" when the row carries no mode.
type RunningReadResponse struct {
	Running    bool   `json:"running"`
	RunningSet bool   `json:"running_set"`
	Mode       string `json:"mode"`
	// FlagSetBy is the page's `flag_set_by`, empty without a recorded writer. The
	// board waits for it to see a flag write land.
	FlagSetBy string `json:"flag_set_by"`
	// WritePending is true while a board write to this row is queued or being
	// applied: the values above may still be the ones from before it. Emitted
	// only when true.
	WritePending bool `json:"write_pending,omitempty"`
}

// PageResponse is the wire shape of one vault page's rendered body, served to
// the React page view. Body is the vault-markdown renderer's trusted HTML; it is
// never raw markdown.
type PageResponse struct {
	// Title is the page name without its .md suffix.
	Title string `json:"title"`
	// Body is the rendered body HTML.
	Body string `json:"body"`
	// ObsidianURL is the obsidian:// hand-off link for the page.
	ObsidianURL string `json:"obsidian_url"`
	// Backlinks are the pages that link to this one; always non-nil.
	Backlinks []PageBacklink `json:"backlinks"`
	// Hold is claude-wrapper's hold reason badge, nil when there is none.
	Hold *HoldResponse `json:"hold"`
}

// PageBacklink is one rendered backlinks entry.
type PageBacklink struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// PendingWriteResponse is one board write vault-api has not confirmed yet. The
// names match the write_failed SSE frame: task_id is the item id for every
// kind, item_kind is task, goal or topic, and vault is the display name the
// cards carry.
type PendingWriteResponse struct {
	Vault    string `json:"vault"`
	ItemKind string `json:"item_kind"`
	TaskID   string `json:"task_id"`
}

// PendingWritesResponse is the GET /api/pending-writes body. PendingWrites is
// always an array, never null.
type PendingWritesResponse struct {
	PendingWrites []PendingWriteResponse `json:"pending_writes"`
}
