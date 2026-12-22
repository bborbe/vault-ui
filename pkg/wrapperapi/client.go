// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package wrapperapi is the client for claude-wrapper's session endpoints — the
// session list, a single session, its activity, its pane and its jump, plus the
// wrapper's liveness set.
//
// It is the single place vault-ui will read session state from once the board
// stops reading the harness registry directly and running its own `ps` and
// `wezterm` subprocesses. The answers it returns are the wrapper's, not
// reinterpreted: a session that has no pane is reported as a typed "no pane"
// answer, and every other failure is an ordinary error the caller can log and
// fall back from.
package wrapperapi

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/bborbe/errors"
)

// DefaultBaseURL is claude-wrapper's default base URL. The production value
// comes from CLAUDE_WRAPPER_URL.
const DefaultBaseURL = "http://localhost:18090"

// DefaultTimeout bounds one request. The wrapper is a local endpoint.
const DefaultTimeout = 5 * time.Second

// LivenessLive is the liveness value the wrapper reports for a live session.
const LivenessLive = "live"

// Terminated is the result token the wrapper answers when it signalled the
// session's process. Every other token means nothing was signalled.
const Terminated = "terminated"

// ReasonNoPane is the symbolic reason a 404 carries when the session has no
// pane, as reported by IsNotFound.
const ReasonNoPane = "no-pane"

// ReasonNotFound is the symbolic reason a 404 carries for any other missing
// resource, as reported by IsNotFound.
const ReasonNotFound = "not_found"

// sessionsPath is the wrapper's session collection endpoint (list and spawn).
const sessionsPath = "/api/1.0/sessions"

// ErrSessionLive marks a 409 from a session spawn: the wrapper refused to
// spawn because the session's child is still running (or is already being
// resumed). Callers classify it with errors.Is.
var ErrSessionLive = stderrors.New("session still running")

// SessionLiveError is the spawn-conflict error: it matches ErrSessionLive via
// errors.Is and preserves the wrapper's own message for the operator.
type SessionLiveError struct {
	Message string
}

// Error implements error, preferring the wrapper's message.
func (e *SessionLiveError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return ErrSessionLive.Error()
}

// Is reports whether target is ErrSessionLive.
func (e *SessionLiveError) Is(target error) bool { return target == ErrSessionLive }

// StartSessionRequest is the subset of the wrapper's SpawnOptions the board
// sends. The wrapper mints the session id for a fresh spawn and the optional
// fields are omitted when empty.
type StartSessionRequest struct {
	Cwd      string `json:"cwd"`
	Mode     string `json:"mode,omitempty"`
	Role     string `json:"role,omitempty"`
	Vault    string `json:"vault,omitempty"`
	Label    string `json:"label,omitempty"`
	Resume   string `json:"resume,omitempty"`
	Launcher string `json:"launcher,omitempty"`
}

// terminatePath is the wrapper's targeted session termination endpoint.
const terminatePath = "/api/1.0/terminate"

// Terminate is the wrapper's answer to a terminate request. Result is one of
// `terminated`, `already-gone` or a `refused:` token; Terminated is true only
// for the first. SessionID is the id the wrapper resolved, which is the
// request's own id unless the name fallback found a different one.
type Terminate struct {
	SessionID  string `json:"session_id"`
	PID        int    `json:"pid"`
	Terminated bool   `json:"terminated"`
	Result     string `json:"result"`
	Detail     string `json:"detail"`
}

// Session is one live claude-wrapper session. Only the fields vault-ui reads
// are declared.
type Session struct {
	ID                  string `json:"id"`
	State               string `json:"state"`
	Model               string `json:"model"`
	PermissionMode      string `json:"permission_mode"`
	Cwd                 string `json:"cwd"`
	Mode                string `json:"mode"`
	Role                string `json:"role"`
	StartedAt           string `json:"started_at"`
	ExitCode            *int   `json:"exit_code"`
	LastEventAgeSeconds *int   `json:"last_event_age_seconds"`
	PendingTurns        int    `json:"pending_turns"`
	AssistantTurns      int    `json:"assistant_turns"`
}

// Pane is the pane a session runs in. WindowID is nil when the wrapper sends
// null.
type Pane struct {
	SessionID string `json:"session_id"`
	PaneID    string `json:"pane_id"`
	WindowID  *int   `json:"window_id"`
	TabName   string `json:"tab_name"`
}

// Jump is the wrapper's answer to a jump request.
type Jump struct {
	SessionID string `json:"session_id"`
	PaneID    string `json:"pane_id"`
	Activated bool   `json:"activated"`
}

// Liveness is one entry of the wrapper's liveness set. Heartbeat is nil when the
// store has no row for the session, so "absent" stays distinguishable from
// false.
type Liveness struct {
	SessionID string `json:"session_id"`
	Liveness  string `json:"liveness"`
	Source    string `json:"source"`
	PID       int    `json:"pid,omitempty"`
	Heartbeat *bool  `json:"heartbeat_live,omitempty"`
	Name      string `json:"name,omitempty"`
}

// RowState is claude-wrapper's per-row session-state answer for one board card.
// State is one of `no session`, `starting`, `live`, `closing` or `unknown`;
// SessionType is `headless`, `interactive` or ""; Pane is a WezTerm pane id or
// "" (interactive live sessions only).
type RowState struct {
	Vault       string `json:"vault"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	SessionID   string `json:"session_id"`
	State       string `json:"state"`
	SessionType string `json:"session_type"`
	Pane        string `json:"pane"`
	Detail      string `json:"detail"`
}

// rowStatePath is the wrapper's per-row session-state endpoint.
const rowStatePath = "/api/1.0/row-state"

// ResumeEvidence is claude-wrapper's typed per-session resume evidence, as
// POST /api/1.0/activity answers it when the request opts in with
// include_resume_evidence.
type ResumeEvidence struct {
	Transcript   TranscriptEvidence `json:"transcript"`
	LocalProcess string             `json:"local_process"`
	Origin       string             `json:"origin"`
}

// TranscriptEvidence is the transcript half of ResumeEvidence: whether an
// exact-filename <id>.jsonl exists on the wrapper's host, and when it was last
// written. Status is found | missing | ambiguous | unknown.
type TranscriptEvidence struct {
	Status string  `json:"status"`
	Mtime  *string `json:"mtime,omitempty"`
}

// NotFoundError reports a 404 from the wrapper. Code is a symbolic reason —
// ReasonNoPane or ReasonNotFound — so a caller can tell "this session has no
// pane" apart from "this session is unknown".
type NotFoundError struct {
	Code string
}

// Error implements error.
func (e *NotFoundError) Error() string { return e.Code }

// IsNotFound unwraps err and reports whether it is a *NotFoundError together
// with its symbolic reason. The wrapper puts the reason in the message prefix,
// so the classification already happened when the error was built.
func IsNotFound(err error) (string, bool) {
	var notFound *NotFoundError
	if stderrors.As(err, &notFound) {
		return notFound.Code, true
	}
	return "", false
}

// Client reads claude-wrapper's session state.
type Client interface {
	// BaseURL is the origin this client reads from.
	BaseURL() string
	// Sessions reads GET /api/1.0/sessions.
	Sessions(ctx context.Context) ([]Session, error)
	// Session reads GET /api/1.0/sessions/{id}.
	Session(ctx context.Context, sessionID string) (Session, error)
	// ActivityBatch posts POST /api/1.0/activity for MANY sessions in one
	// request, replacing the per-session route that cost one round trip each.
	// The ids travel in the JSON body, so a board's whole session set fits in
	// one request where the GET form's URL would exceed the handler's 500-id
	// ceiling. The answer is keyed by the requested session id; an id the
	// wrapper answered with a null last_activity, or did not answer at all, is
	// absent from the map — an absence is "no activity", never an error.
	ActivityBatch(ctx context.Context, sessionIDs []string) (map[string]string, error)
	// ActivityEvidence posts POST /api/1.0/activity with include_resume_evidence
	// and returns the typed resume evidence per session id. An id the wrapper
	// answered without a resume object — an older wrapper, or a row it skipped —
	// is absent from the map: an absence is "no evidence", never an error.
	ActivityEvidence(ctx context.Context, sessionIDs []string) (map[string]ResumeEvidence, error)
	// Pane reads GET /api/1.0/sessions/{id}/pane. A session with no pane yields
	// a *NotFoundError whose Code is ReasonNoPane.
	Pane(ctx context.Context, sessionID string) (Pane, error)
	// Jump posts POST /api/1.0/sessions/{id}/jump. A session with no pane yields
	// a *NotFoundError whose Code is ReasonNoPane.
	Jump(ctx context.Context, sessionID string) (Jump, error)
	// Terminate posts POST /api/1.0/terminate, the wrapper's targeted session
	// termination. name is the fallback target for a card whose launch has not
	// recorded a session id yet; the wrapper resolves the id first and uses the
	// name only when the id is not registered.
	Terminate(ctx context.Context, sessionID, name string) (Terminate, error)
	// StartSession posts POST /api/1.0/sessions to spawn a fresh session (or
	// resume one when req.Resume is set). The wrapper mints the session id for a
	// fresh spawn and returns as soon as the child is spawned. A 409 is a
	// *SessionLiveError matching ErrSessionLive.
	StartSession(ctx context.Context, req StartSessionRequest) (Session, error)
	// SendMessage posts POST /api/1.0/sessions/{id}/message, writing one turn to
	// the child's stdin and returning without waiting for it. A 409 here means
	// the session is running a sequence and does not match ErrSessionLive.
	SendMessage(ctx context.Context, sessionID, text string) error
	// Liveness reads GET /api/1.0/liveness.
	Liveness(ctx context.Context) ([]Liveness, error)
	// RowState reads GET /api/1.0/row-state for one card. kind is `task`, `goal`
	// or `topic`; name is the page title without `.md`; vault is the vault-cli
	// vault name. A malformed request is a 400 error; an unknown vault answers
	// 200 with state `unknown`.
	RowState(ctx context.Context, vault, kind, name string) (RowState, error)
}

// ConfigFromEnv reads CLAUDE_WRAPPER_URL, defaulting to DefaultBaseURL.
func ConfigFromEnv() string {
	if value := os.Getenv("CLAUDE_WRAPPER_URL"); value != "" {
		return value
	}
	return DefaultBaseURL
}

// NewClient creates a Client for baseURL. A blank baseURL falls back to
// DefaultBaseURL; a nil client falls back to one bounded by DefaultTimeout.
func NewClient(baseURL string, client *http.Client) Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}
	return &httpClient{baseURL: strings.TrimRight(baseURL, "/"), client: client}
}

type httpClient struct {
	baseURL string
	client  *http.Client
}

// BaseURL is the configured origin.
func (c *httpClient) BaseURL() string { return c.baseURL }

// Sessions performs one GET of the session list.
func (c *httpClient) Sessions(ctx context.Context) ([]Session, error) {
	var sessions []Session
	if err := c.do(ctx, http.MethodGet, sessionsPath, &sessions); err != nil {
		return nil, err
	}
	return sessions, nil
}

// Session performs one GET of a single session.
func (c *httpClient) Session(ctx context.Context, sessionID string) (Session, error) {
	var session Session
	if err := c.do(ctx, http.MethodGet, sessionPath(sessionID), &session); err != nil {
		return Session{}, err
	}
	return session, nil
}

// activityBatchPath is the collection activity route. The ids travel in the
// JSON body of a POST, so one request answers a board's whole session set; the
// GET form's ids ride in the URL and the handler caps it at 500.
const activityBatchPath = "/api/1.0/activity"

// activityBatchRequest is the body of POST /api/1.0/activity.
type activityBatchRequest struct {
	Sessions []string `json:"sessions"`
}

// activityBatchResponse is the body of POST /api/1.0/activity.
type activityBatchResponse struct {
	Activities []struct {
		SessionID    string  `json:"session_id"`
		LastActivity *string `json:"last_activity"`
	} `json:"activities"`
}

// ActivityBatch performs one POST of many sessions' activity.
//
// An empty id list is answered without a request: there is nothing to ask, and
// the wrapper refuses a request naming no session.
func (c *httpClient) ActivityBatch(
	ctx context.Context,
	sessionIDs []string,
) (map[string]string, error) {
	answer := make(map[string]string, len(sessionIDs))
	if len(sessionIDs) == 0 {
		return answer, nil
	}
	var body activityBatchResponse
	if err := c.post(
		ctx, activityBatchPath, activityBatchRequest{Sessions: sessionIDs}, &body,
	); err != nil {
		return nil, err
	}
	for _, row := range body.Activities {
		if row.LastActivity == nil || *row.LastActivity == "" {
			continue
		}
		answer[row.SessionID] = *row.LastActivity
	}
	return answer, nil
}

// activityEvidenceRequest is the body of an evidence-opted POST /api/1.0/activity.
type activityEvidenceRequest struct {
	Sessions              []string `json:"sessions"`
	IncludeResumeEvidence bool     `json:"include_resume_evidence"`
}

// activityEvidenceResponse is the evidence-opted response body.
type activityEvidenceResponse struct {
	Activities []struct {
		SessionID string          `json:"session_id"`
		Resume    *ResumeEvidence `json:"resume"`
	} `json:"activities"`
}

// ActivityEvidence performs one POST of many sessions' activity with the
// resume-evidence opt-in and returns the evidence per session id.
//
// An empty id list is answered without a request: there is nothing to ask, and
// the wrapper refuses a request naming no session.
func (c *httpClient) ActivityEvidence(
	ctx context.Context,
	sessionIDs []string,
) (map[string]ResumeEvidence, error) {
	answer := make(map[string]ResumeEvidence, len(sessionIDs))
	if len(sessionIDs) == 0 {
		return answer, nil
	}
	var body activityEvidenceResponse
	if err := c.post(
		ctx,
		activityBatchPath,
		activityEvidenceRequest{Sessions: sessionIDs, IncludeResumeEvidence: true},
		&body,
	); err != nil {
		return nil, err
	}
	for _, row := range body.Activities {
		if row.Resume == nil {
			continue
		}
		answer[row.SessionID] = *row.Resume
	}
	return answer, nil
}

// Pane performs one GET of a session's pane.
func (c *httpClient) Pane(ctx context.Context, sessionID string) (Pane, error) {
	var pane Pane
	if err := c.do(ctx, http.MethodGet, sessionPath(sessionID)+"/pane", &pane); err != nil {
		return Pane{}, err
	}
	return pane, nil
}

// Jump performs one POST of a session's jump.
func (c *httpClient) Jump(ctx context.Context, sessionID string) (Jump, error) {
	var jump Jump
	if err := c.do(ctx, http.MethodPost, sessionPath(sessionID)+"/jump", &jump); err != nil {
		return Jump{}, err
	}
	return jump, nil
}

// Liveness performs one GET of the liveness set.
func (c *httpClient) Liveness(ctx context.Context) ([]Liveness, error) {
	var liveness []Liveness
	if err := c.do(ctx, http.MethodGet, "/api/1.0/liveness", &liveness); err != nil {
		return nil, err
	}
	return liveness, nil
}

// RowState performs one GET of a card's session state.
func (c *httpClient) RowState(
	ctx context.Context, vault, kind, name string,
) (RowState, error) {
	values := url.Values{}
	values.Set("vault", vault)
	values.Set("kind", kind)
	values.Set("name", name)
	var state RowState
	if err := c.do(ctx, http.MethodGet, rowStatePath+"?"+values.Encode(), &state); err != nil {
		return RowState{}, err
	}
	return state, nil
}

// Terminate performs one POST of a targeted session termination.
func (c *httpClient) Terminate(
	ctx context.Context, sessionID, name string,
) (Terminate, error) {
	payload := map[string]string{}
	if sessionID != "" {
		payload["session_id"] = sessionID
	}
	if name != "" {
		payload["name"] = name
	}
	var terminated Terminate
	if err := c.post(ctx, terminatePath, payload, &terminated); err != nil {
		return Terminate{}, err
	}
	return terminated, nil
}

// StartSession performs one POST of a session spawn (or resume).
func (c *httpClient) StartSession(
	ctx context.Context, req StartSessionRequest,
) (Session, error) {
	var session Session
	if err := c.postConflict(ctx, sessionsPath, req, &session, ErrSessionLive); err != nil {
		return Session{}, err
	}
	return session, nil
}

// sendMessageRequest is the body of POST /api/1.0/sessions/{id}/message.
type sendMessageRequest struct {
	Text string `json:"text"`
}

// SendMessage performs one POST writing a turn to the session's stdin.
func (c *httpClient) SendMessage(ctx context.Context, sessionID, text string) error {
	var answer map[string]string
	return c.post(ctx, sessionPath(sessionID)+"/message", sendMessageRequest{Text: text}, &answer)
}

// post performs one POST with payload as the JSON body and decodes the reply
// into out. The wrapper's fleet routes refuse a non-JSON content type, so the
// header is set here rather than left to a caller to remember.
func (c *httpClient) post(ctx context.Context, path string, payload any, out any) error {
	return c.postConflict(ctx, path, payload, out, nil)
}

// postConflict is post with an optional sentinel a 409 maps onto. Only the
// spawn route maps 409 to ErrSessionLive; /message answers 409 for a different
// condition ("session is running a sequence").
func (c *httpClient) postConflict(
	ctx context.Context, path string, payload any, out any, conflictErr error,
) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return errors.Wrapf(ctx, err, "marshal %s body", path)
	}
	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(encoded))
	if err != nil {
		return errors.Wrapf(ctx, err, "build request %s", path)
	}
	request.Header.Set("Content-Type", "application/json")
	return c.decode(ctx, path, request, out, conflictErr)
}

// sessionPath builds a session endpoint path with the id escaped as one
// segment, so an id containing a slash cannot change the route.
func sessionPath(sessionID string) string {
	return sessionsPath + "/" + url.PathEscape(sessionID)
}

// errorEnvelope is the wrapper's error body shape.
type errorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// do performs one request and decodes the JSON body into out. A 404 becomes a
// *NotFoundError classified by the message prefix; any other non-2xx is a
// plain error naming the path and status.
func (c *httpClient) do(ctx context.Context, method, path string, out any) error {
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, nil)
	if err != nil {
		return errors.Wrapf(ctx, err, "build request %s", path)
	}
	return c.decode(ctx, path, request, out, nil)
}

// decode sends a prepared request and decodes its JSON reply into out, mapping
// a 404 onto a *NotFoundError and any other non-2xx onto a plain error. When
// conflictErr is non-nil a 409 maps onto a *SessionLiveError carrying the
// wrapper's message.
func (c *httpClient) decode(
	ctx context.Context,
	path string,
	request *http.Request,
	out any,
	conflictErr error,
) error {
	response, err := c.client.Do(request)
	if err != nil {
		return errors.Wrapf(ctx, err, "%s %s", request.Method, path)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return errors.Wrapf(ctx, err, "read %s response", path)
	}
	if response.StatusCode == http.StatusNotFound {
		return notFoundFromBody(body)
	}
	if response.StatusCode == http.StatusConflict && conflictErr != nil {
		return &SessionLiveError{Message: conflictMessage(body, conflictErr)}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return statusError(ctx, path, response.StatusCode, body)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return errors.Wrapf(ctx, err, "parse %s response", path)
	}
	return nil
}

// conflictMessage returns the wrapper's error message when the body carries
// one, else the sentinel's own text.
func conflictMessage(body []byte, conflictErr error) string {
	var payload errorEnvelope
	if err := json.Unmarshal(body, &payload); err == nil && payload.Error.Message != "" {
		return payload.Error.Message
	}
	return conflictErr.Error()
}

// notFoundFromBody classifies a 404 by the wrapper's message prefix. The
// wrapper's code field is always http.StatusText, so the symbolic reason lives
// only in the message; an unparseable body defaults to ReasonNotFound.
func notFoundFromBody(body []byte) *NotFoundError {
	var payload errorEnvelope
	if err := json.Unmarshal(body, &payload); err != nil {
		return &NotFoundError{Code: ReasonNotFound}
	}
	if strings.HasPrefix(payload.Error.Message, ReasonNoPane+":") {
		return &NotFoundError{Code: ReasonNoPane}
	}
	return &NotFoundError{Code: ReasonNotFound}
}

// statusError builds an error naming the path, the status code and the
// wrapper's code when the body carries one.
func statusError(ctx context.Context, path string, status int, body []byte) error {
	var payload errorEnvelope
	if err := json.Unmarshal(body, &payload); err == nil && payload.Error.Code != "" {
		return errors.Errorf(ctx, "%s returned HTTP %d (%s)", path, status, payload.Error.Code)
	}
	return errors.Errorf(ctx, "%s returned HTTP %d", path, status)
}
