// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	stderrors "errors"

	"github.com/gorilla/mux"

	"github.com/bborbe/vault-cli/pkg/domain"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/mutations"
)

// statusEnum is the canonical status allowlist (UpdateStatusRequest). The order
// and text are the contract of the FastAPI 422 body.
var statusEnum = []string{"next", "in_progress", "backlog", "completed", "hold", "aborted"}

// answerDelimiter mirrors vault-cli's storage.AnswerDelimiter. It is copied
// rather than imported because vault-ui's non-test code may not import
// vault-cli's storage package. The value is the separator the answer operation
// writes between an item's question and its answer, so a drift here would let a
// delimiter-bearing answer pass validation and corrupt the item's line.
const answerDelimiter = " → **"

// requireVault reads the required `vault` query parameter, writing the FastAPI
// 422 body when it is absent.
func requireVault(resp http.ResponseWriter, req *http.Request) (string, bool) {
	if !req.URL.Query().Has("vault") {
		writeValidation(resp, []validationItem{missingQueryError("vault")})
		return "", false
	}
	return req.URL.Query().Get("vault"), true
}

// decodeBody decodes the JSON request body, writing the FastAPI 422 body on a
// malformed payload.
func decodeBody(resp http.ResponseWriter, req *http.Request, dst any) bool {
	decoder := json.NewDecoder(req.Body)
	if err := decoder.Decode(dst); err != nil {
		writeValidation(resp, []validationItem{{
			Type: "json_invalid",
			Loc:  []string{"body"},
			Msg:  "JSON decode error",
		}})
		return false
	}
	return true
}

// runSessionRequest is the optional body of the run route. An absent or empty
// body is a plain Run; a present expected_session_id selects Start new, which
// replaces the recorded binding only when it still equals that id.
type runSessionRequest struct {
	ExpectedSessionID string `json:"expected_session_id"`
}

// runSessionPayload is the raw wire shape: a pointer so an explicit empty
// expected_session_id stays distinguishable from an absent key.
type runSessionPayload struct {
	ExpectedSessionID *string `json:"expected_session_id"`
}

// maxRunBodyBytes bounds the optional run body: the only field is one session
// id, so a 64 KiB ceiling leaves ample headroom and an oversized body is
// rejected rather than truncated.
const maxRunBodyBytes = 64 << 10

// optionalRunBody decodes the optional run body. An absent or empty body is the
// zero request; an oversized body, malformed JSON, trailing data, or an
// explicit empty expected_session_id is a 422.
func optionalRunBody(resp http.ResponseWriter, req *http.Request) (runSessionRequest, bool) {
	var body runSessionRequest
	if req.Body == nil {
		return body, true
	}
	raw, readErr := io.ReadAll(io.LimitReader(req.Body, maxRunBodyBytes+1))
	if readErr != nil || len(raw) > maxRunBodyBytes {
		writeValidation(resp, []validationItem{{
			Type: "json_invalid",
			Loc:  []string{"body"},
			Msg:  "JSON decode error",
		}})
		return body, false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return body, true
	}
	var payload runSessionPayload
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&payload); err != nil {
		writeValidation(resp, []validationItem{{
			Type: "json_invalid",
			Loc:  []string{"body"},
			Msg:  "JSON decode error",
		}})
		return body, false
	}
	var trailing any
	if err := decoder.Decode(&trailing); !stderrors.Is(err, io.EOF) {
		writeValidation(resp, []validationItem{{
			Type: "json_invalid",
			Loc:  []string{"body"},
			Msg:  "JSON decode error",
		}})
		return body, false
	}
	if payload.ExpectedSessionID != nil {
		if strings.TrimSpace(*payload.ExpectedSessionID) == "" {
			writeValidation(resp, []validationItem{{
				Type: "value_error",
				Loc:  []string{"body", "expected_session_id"},
				Msg:  "expected_session_id must be a non-empty string",
			}})
			return body, false
		}
		body.ExpectedSessionID = *payload.ExpectedSessionID
	}
	return body, true
}

// validateAnswers writes the FastAPI 422 body and reports false when the
// request carries an answer the vault operation could not record. Everything it
// checks is visible in the body alone, so a plausible-looking input — a pasted
// multi-line answer, markdown bold, a blank field — is refused here instead of
// being accepted with a 202 and then failing asynchronously, which (because the
// answers are written before the approval) would also silently skip the
// approval.
//
// It is a shape check, not the operation's own bound: an index naming no item
// in the task stays the operation's refusal, surfaced as a write_failed event
// on the /api/events stream.
func validateAnswers(resp http.ResponseWriter, answers []domain.OpenAnswer) bool {
	seen := make(map[int]bool, len(answers))
	for position, answer := range answers {
		index := strconv.Itoa(answer.Index)
		indexLoc := []string{"body", "answers", strconv.Itoa(position), "index"}
		answerLoc := []string{"body", "answers", strconv.Itoa(position), "answer"}
		if answer.Index < 1 {
			writeValidation(resp, []validationItem{{
				Type:  "value_error",
				Loc:   indexLoc,
				Msg:   "question index " + index + " is not a positive position",
				Input: answer.Index,
			}})
			return false
		}
		if seen[answer.Index] {
			writeValidation(resp, []validationItem{{
				Type:  "value_error",
				Loc:   indexLoc,
				Msg:   "question " + index + " is answered more than once",
				Input: answer.Index,
			}})
			return false
		}
		seen[answer.Index] = true
		if strings.TrimSpace(answer.Answer) == "" {
			writeValidation(resp, []validationItem{{
				Type:  "value_error",
				Loc:   answerLoc,
				Msg:   "the answer to question " + index + " is empty",
				Input: answer.Answer,
			}})
			return false
		}
		if reason := unrecordableAnswerReason(answer.Answer); reason != "" {
			writeValidation(resp, []validationItem{{
				Type:  "value_error",
				Loc:   answerLoc,
				Msg:   "the answer to question " + index + " " + reason,
				Input: answer.Answer,
			}})
			return false
		}
	}
	return true
}

// unrecordableAnswerReason returns why the answer operation's one-line format
// cannot carry answer, or "" when it can.
func unrecordableAnswerReason(answer string) string {
	for _, bad := range []struct{ seq, why string }{
		{"\n", "contains a line break"},
		{"\r", "contains a line break"},
		{answerDelimiter, "contains the question/answer delimiter"},
		{"**", "contains **, which closes the emphasis it is written in"},
	} {
		if strings.Contains(answer, bad.seq) {
			return bad.why
		}
	}
	return ""
}

// writeMutationError maps a mutation error to the Python status/body contract.
func writeMutationError(resp http.ResponseWriter, err error) {
	var httpErr *mutations.HTTPError
	if stderrors.As(err, &httpErr) {
		writeDetail(resp, httpErr.Status, httpErr.Detail)
		return
	}
	writeDetail(resp, http.StatusInternalServerError, err.Error())
}

// pathVar returns the named mux path variable.
func pathVar(req *http.Request, name string) string {
	return mux.Vars(req)[name]
}

// sameOrigin reproduces _is_same_origin for the jump route.
func sameOrigin(req *http.Request) bool {
	host := req.Host
	if host == "" {
		return false
	}
	origin := req.Header.Get("Origin")
	if origin == "" {
		referer := req.Header.Get("Referer")
		if referer == "" {
			return true
		}
		parts, err := url.Parse(referer)
		if err != nil || parts.Scheme == "" || parts.Host == "" {
			return false
		}
		origin = parts.Scheme + "://" + parts.Host
	}
	parts, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return parts.Host == host
}

// validStatus reports whether value is in the status enum.
func validStatus(value string) bool {
	for _, allowed := range statusEnum {
		if value == allowed {
			return true
		}
	}
	return false
}

// writeStatusEnumError writes the FastAPI literal_error body for a bad status.
func writeStatusEnumError(resp http.ResponseWriter, value string) {
	expected := "'" + strings.Join(statusEnum[:len(statusEnum)-1], "', '") +
		"' or '" + statusEnum[len(statusEnum)-1] + "'"
	writeValidation(resp, []validationItem{{
		Type:  "literal_error",
		Loc:   []string{"body", "status"},
		Msg:   "Input should be " + expected,
		Input: value,
		Ctx:   map[string]any{"expected": expected},
	}})
}

// NewRunTaskHandler returns the POST /api/tasks/{task_id}/run handler.
func NewRunTaskHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		body, ok := optionalRunBody(resp, req)
		if !ok {
			return
		}
		var result api.SessionResponse
		var err error
		if body.ExpectedSessionID != "" {
			result, err = m.StartNewTask(
				req.Context(), vault, pathVar(req, "task_id"), body.ExpectedSessionID,
			)
		} else {
			result, err = m.RunTask(req.Context(), vault, pathVar(req, "task_id"))
		}
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewJumpTaskHandler returns the POST /api/tasks/{task_id}/jump handler.
func NewJumpTaskHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		if err := m.JumpTask(
			req.Context(), vault, pathVar(req, "task_id"), sameOrigin(req),
		); err != nil {
			writeMutationError(resp, err)
			return
		}
		resp.WriteHeader(http.StatusNoContent)
	})
}

// NewJumpGoalHandler returns the POST /api/goals/{goal_id}/jump handler.
func NewJumpGoalHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		if err := m.JumpGoal(
			req.Context(), vault, pathVar(req, "goal_id"), sameOrigin(req),
		); err != nil {
			writeMutationError(resp, err)
			return
		}
		resp.WriteHeader(http.StatusNoContent)
	})
}

// NewJumpTopicHandler returns the POST /api/topics/{topic_id}/jump handler.
func NewJumpTopicHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		if err := m.JumpTopic(
			req.Context(), vault, pathVar(req, "topic_id"), sameOrigin(req),
		); err != nil {
			writeMutationError(resp, err)
			return
		}
		resp.WriteHeader(http.StatusNoContent)
	})
}

// NewTakeOverTaskHandler returns the POST /api/tasks/{task_id}/take-over handler.
func NewTakeOverTaskHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := m.TakeOverTask(req.Context(), vault, pathVar(req, "task_id"))
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewResumeTaskCommandHandler returns the GET /api/tasks/{task_id}/resume-command
// handler. It reads, never mutates, and answers 200 with the resolved command.
func NewResumeTaskCommandHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := m.ResumeTaskCommand(req.Context(), vault, pathVar(req, "task_id"))
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewRunGoalHandler returns the POST /api/goals/{goal_id}/run handler.
func NewRunGoalHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		body, ok := optionalRunBody(resp, req)
		if !ok {
			return
		}
		var result api.SessionResponse
		var err error
		if body.ExpectedSessionID != "" {
			result, err = m.StartNewGoal(
				req.Context(), vault, pathVar(req, "goal_id"), body.ExpectedSessionID,
			)
		} else {
			result, err = m.RunGoal(req.Context(), vault, pathVar(req, "goal_id"))
		}
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewTakeOverGoalHandler returns the POST /api/goals/{goal_id}/take-over handler.
func NewTakeOverGoalHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := m.TakeOverGoal(req.Context(), vault, pathVar(req, "goal_id"))
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewRunTopicHandler returns the POST /api/topics/{topic_id}/run handler.
func NewRunTopicHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		body, ok := optionalRunBody(resp, req)
		if !ok {
			return
		}
		var result api.SessionResponse
		var err error
		if body.ExpectedSessionID != "" {
			result, err = m.StartNewTopic(
				req.Context(), vault, pathVar(req, "topic_id"), body.ExpectedSessionID,
			)
		} else {
			result, err = m.RunTopic(req.Context(), vault, pathVar(req, "topic_id"))
		}
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewTakeOverTopicHandler returns the POST /api/topics/{topic_id}/take-over handler.
func NewTakeOverTopicHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := m.TakeOverTopic(req.Context(), vault, pathVar(req, "topic_id"))
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewExecuteTaskCommandHandler returns the POST /api/tasks/{task_id}/execute-command handler.
func NewExecuteTaskCommandHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		var body api.ExecuteCommandRequest
		if !decodeBody(resp, req, &body) {
			return
		}
		result, err := m.ExecuteTaskCommand(
			req.Context(), vault, pathVar(req, "task_id"), body,
		)
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewAssignTaskHandler returns the PATCH /api/tasks/{task_id}/assign-to-me
// handler. The write is queued, so the handler answers 202 with the requested
// assignee.
func NewAssignTaskHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := m.AssignTaskToMe(req.Context(), vault, pathVar(req, "task_id"))
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewPhaseHandler returns the phase handler for one kind ("task", "goal" or
// "topic"), shared by PATCH /api/tasks/{task_id}/phase, /api/goals/{goal_id}/phase
// and /api/topics/{topic_id}/phase. Kind is the route's own discriminator, so
// the body never has to guess it — the same shape NewFlagHandler uses. The
// write is queued, so the handler answers 202 with the requested phase.
func NewPhaseHandler(m mutations.Service, kind string) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		var body api.UpdatePhaseRequest
		if !decodeBody(resp, req, &body) {
			return
		}
		if !validateAnswers(resp, body.Answers) {
			return
		}
		result, err := m.UpdatePhase(req.Context(), kind, vault, pathVar(req, kind+"_id"), body)
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewFlagHandler returns the flag handler for one kind ("task", "goal" or
// "topic"), shared by PATCH /api/tasks/{task_id}/flag, /api/goals/{goal_id}/flag
// and /api/topics/{topic_id}/flag. Kind is the route's own discriminator, so
// the body never has to guess it. The write is queued, so the handler answers
// 202 with the requested flag value.
func NewFlagHandler(m mutations.Service, kind string) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		var body api.UpdateFlagRequest
		if !decodeBody(resp, req, &body) {
			return
		}
		body.Kind = kind
		result, err := m.UpdateFlag(req.Context(), vault, pathVar(req, kind+"_id"), body)
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewTaskStatusHandler returns the PATCH /api/tasks/{task_id}/status handler.
// The write is queued, so the handler answers 202 with the requested status.
func NewTaskStatusHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		var body api.UpdateStatusRequest
		if !decodeBody(resp, req, &body) {
			return
		}
		if !validStatus(body.Status) {
			writeStatusEnumError(resp, body.Status)
			return
		}
		result, err := m.UpdateTaskStatus(req.Context(), vault, pathVar(req, "task_id"), body)
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewGoalStatusHandler returns the PATCH /api/goals/{goal_id}/status handler.
// The write is queued, so the handler answers 202 with the requested status.
func NewGoalStatusHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		var body api.UpdateStatusRequest
		if !decodeBody(resp, req, &body) {
			return
		}
		if !validStatus(body.Status) {
			writeStatusEnumError(resp, body.Status)
			return
		}
		result, err := m.UpdateGoalStatus(req.Context(), vault, pathVar(req, "goal_id"), body)
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewExecuteGoalCommandHandler returns the POST /api/goals/{goal_id}/execute-command handler.
func NewExecuteGoalCommandHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		var body api.ExecuteCommandRequest
		if !decodeBody(resp, req, &body) {
			return
		}
		result, err := m.ExecuteGoalCommand(req.Context(), vault, pathVar(req, "goal_id"), body)
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewAssignGoalHandler returns the PATCH /api/goals/{goal_id}/assign-to-me
// handler. The write is queued, so the handler answers 202 with the requested
// assignee.
func NewAssignGoalHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := m.AssignGoalToMe(req.Context(), vault, pathVar(req, "goal_id"))
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewClearTaskSessionHandler returns the DELETE /api/tasks/{task_id}/session
// handler. The write is queued, so the handler answers 202 with the requested
// session clear.
func NewClearTaskSessionHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := m.ClearTaskSession(req.Context(), vault, pathVar(req, "task_id"))
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewClearGoalSessionHandler returns the DELETE /api/goals/{goal_id}/session
// handler. The write is queued, so the handler answers 202 with the requested
// session clear.
func NewClearGoalSessionHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := m.ClearGoalSession(req.Context(), vault, pathVar(req, "goal_id"))
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewTopicStatusHandler returns the PATCH /api/topics/{topic_id}/status handler.
func NewTopicStatusHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		var body api.UpdateStatusRequest
		if !decodeBody(resp, req, &body) {
			return
		}
		if !validStatus(body.Status) {
			writeStatusEnumError(resp, body.Status)
			return
		}
		result, err := m.UpdateTopicStatus(req.Context(), vault, pathVar(req, "topic_id"), body)
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewExecuteTopicCommandHandler returns the POST /api/topics/{topic_id}/execute-command handler.
func NewExecuteTopicCommandHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		var body api.ExecuteCommandRequest
		if !decodeBody(resp, req, &body) {
			return
		}
		result, err := m.ExecuteTopicCommand(req.Context(), vault, pathVar(req, "topic_id"), body)
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewAssignTopicHandler returns the PATCH /api/topics/{topic_id}/assign-to-me
// handler. The write is queued, so the handler answers 202 with the requested
// assignee.
func NewAssignTopicHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := m.AssignTopicToMe(req.Context(), vault, pathVar(req, "topic_id"))
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewClearTopicSessionHandler returns the DELETE /api/topics/{topic_id}/session
// handler. The write is queued, so the handler answers 202.
func NewClearTopicSessionHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := m.ClearTopicSession(req.Context(), vault, pathVar(req, "topic_id"))
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewSetTaskSessionHandler returns the PATCH /api/tasks/{task_id}/session
// handler. The write is queued, so the handler answers 202 with the requested
// session id.
func NewSetTaskSessionHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		var body api.UpdateSessionRequest
		if !decodeBody(resp, req, &body) {
			return
		}
		result, err := m.SetTaskSession(req.Context(), vault, pathVar(req, "task_id"), body)
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusAccepted, result)
	})
}

// NewConfigReloadHandler returns the POST /api/config/reload handler.
func NewConfigReloadHandler(m mutations.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		result, err := m.ReloadConfig(req.Context())
		if err != nil {
			writeMutationError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}
