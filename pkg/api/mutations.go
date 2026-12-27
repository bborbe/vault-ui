// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package api

import "github.com/bborbe/vault/pkg/domain"

// UpdateFlagRequest is the body of PATCH /api/{tasks,goals,topics}/{id}/flag.
// Kind names the entity family the route addresses ("task", "goal" or
// "topic"); the handler fills it from the route, and an empty Kind means
// "task" so a pre-change client keeps working. The flag defaults to true when
// the body omits it, matching the Python `flag: bool = True` model, so a nil
// Flag means "true".
//
// Running is set only by "Unflag and stop": `{"flag": false, "running": false}`
// clears the flag and writes `running: false` in one page write. Every other
// combination is refused, because a flag write on its own never carries it:
// vault-api sets `running: true` with an operator flag, and clearing the flag
// alone leaves `running` untouched.
type UpdateFlagRequest struct {
	Kind    string `json:"kind"`
	Flag    *bool  `json:"flag"`
	Running *bool  `json:"running,omitempty"`
}

// UpdateRunningRequest is the body of PATCH /api/{tasks,goals,topics}/{id}/running:
// the page's wanted state — "a session should be alive on this page". Kind names
// the entity family the route addresses; the handler fills it from the route, and
// an empty Kind means "task". Running defaults to true when the body omits it, so
// a nil Running means "true".
type UpdateRunningRequest struct {
	Kind    string `json:"kind"`
	Running *bool  `json:"running"`
}

// UpdateModeRequest is the body of PATCH /api/{tasks,goals,topics}/{id}/mode:
// the page's wanted mode — "headless" or "interactive". Kind names the entity
// family the route addresses; the handler fills it from the route, and an empty
// Kind means "task". Running is sent by a switch of a live session on a page
// that does not say whether it should run: `running: true` then lands in the
// same page write, unless the page has a `running` key by then. False is refused.
type UpdateModeRequest struct {
	Kind    string `json:"kind"`
	Mode    string `json:"mode"`
	Running *bool  `json:"running"`
}

// UpdatePhaseRequest is the body of PATCH /api/tasks/{id}/phase. Answers is a
// Go-only field carrying the operator's answers to the task's Open Questions
// section; it is recorded only by the todo → planning move, which is the
// approval. A missing or null key decodes to a nil slice, so an empty Answers
// keeps the pre-existing behaviour exactly.
type UpdatePhaseRequest struct {
	Phase         string              `json:"phase"`
	Reason        *string             `json:"reason"`
	GateSuccessor *string             `json:"gate_successor"`
	Answers       []domain.OpenAnswer `json:"answers"`
}

// UpdateStatusRequest is the body of PATCH /api/tasks/{id}/status and
// PATCH /api/goals/{id}/status. Status is enum-validated by the handler before
// any vault operation runs.
type UpdateStatusRequest struct {
	Status        string  `json:"status"`
	Reason        *string `json:"reason"`
	GateSuccessor *string `json:"gate_successor"`
}

// UpdateSessionRequest is the body of PATCH /api/tasks/{id}/session.
type UpdateSessionRequest struct {
	ClaudeSessionID string `json:"claude_session_id"`
}

// ExecuteCommandRequest is the body of the task and goal execute-command routes.
type ExecuteCommandRequest struct {
	Command       string  `json:"command"`
	Reason        *string `json:"reason"`
	GateSuccessor *string `json:"gate_successor"`
}

// SessionResponse is the session payload the board renders. The first
// four fields are always present; the trailing five are nullable and serialize
// as JSON null when unset (no omitempty, so every key is emitted).
type SessionResponse struct {
	SessionID       string  `json:"session_id"`
	Command         string  `json:"command"`
	WorkingDir      string  `json:"working_dir"`
	TaskTitle       string  `json:"task_title"`
	ExecutedCommand *string `json:"executed_command"`
	Success         *bool   `json:"success"`
	Error           *string `json:"error"`
	Response        *string `json:"response"`
	Terminated      *bool   `json:"terminated"`
}

// AssignResponse is the shared success payload of the assign-to-me routes.
type AssignResponse struct {
	Status   string `json:"status"`
	TaskID   string `json:"task_id,omitempty"`
	GoalID   string `json:"goal_id,omitempty"`
	TopicID  string `json:"topic_id,omitempty"`
	Assignee string `json:"assignee"`
}

// StatusUpdateResponse is the success payload of the status routes.
type StatusUpdateResponse struct {
	Status    string `json:"status"`
	TaskID    string `json:"task_id,omitempty"`
	GoalID    string `json:"goal_id,omitempty"`
	TopicID   string `json:"topic_id,omitempty"`
	NewStatus string `json:"new_status"`
}

// PhaseUpdateResponse is the success payload of the phase route.
type PhaseUpdateResponse struct {
	Status string `json:"status"`
	TaskID string `json:"task_id"`
	Phase  string `json:"phase"`
}

// FlagUpdateResponse is the success payload of the flag route.
type FlagUpdateResponse struct {
	Status string `json:"status"`
	TaskID string `json:"task_id"`
	Flag   bool   `json:"flag"`
}

// RunningUpdateResponse is the success payload of the running route. RunningSet
// is always true: the write puts the `running` key on the page.
type RunningUpdateResponse struct {
	Status     string `json:"status"`
	TaskID     string `json:"task_id"`
	Running    bool   `json:"running"`
	RunningSet bool   `json:"running_set"`
}

// ModeUpdateResponse is the success payload of the mode route: the wanted mode
// the queued write will put on the page.
type ModeUpdateResponse struct {
	Status string `json:"status"`
	TaskID string `json:"task_id"`
	Mode   string `json:"mode"`
}

// GoalCommandResponse is the success payload of POST /api/goals/{id}/execute-command.
type GoalCommandResponse struct {
	Status  string `json:"status"`
	GoalID  string `json:"goal_id"`
	Command string `json:"command"`
}

// TopicCommandResponse is the success payload of POST /api/topics/{id}/execute-command.
type TopicCommandResponse struct {
	Status  string `json:"status"`
	TopicID string `json:"topic_id"`
	Command string `json:"command"`
}

// SessionClearResponse is the success payload of the session DELETE routes.
type SessionClearResponse struct {
	Status  string `json:"status"`
	TaskID  string `json:"task_id,omitempty"`
	GoalID  string `json:"goal_id,omitempty"`
	TopicID string `json:"topic_id,omitempty"`
}

// SessionSetResponse is the success payload of PATCH /api/tasks/{id}/session.
type SessionSetResponse struct {
	Status          string `json:"status"`
	TaskID          string `json:"task_id"`
	ClaudeSessionID string `json:"claude_session_id"`
}

// CacheReloadResponse is the body of POST /api/cache/reload.
type CacheReloadResponse struct {
	Reloaded []string       `json:"reloaded"`
	Counts   map[string]int `json:"counts"`
}

// ConfigReloadResponse is the body of POST /api/config/reload.
type ConfigReloadResponse struct {
	Vaults   []string `json:"vaults"`
	Watchers []string `json:"watchers"`
}
