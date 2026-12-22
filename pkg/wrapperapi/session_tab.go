package wrapperapi

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/bborbe/errors"
)

// SessionTabTimeout bounds one attach or detach. claude-wrapper waits up to 5 s
// for the tab to connect or to close before it answers.
const SessionTabTimeout = 20 * time.Second

// SessionTabAction is what to do with a running session's WezTerm tab.
type SessionTabAction string

const (
	// SessionTabAttach shows the session in a tab: the one it has, or a new one.
	SessionTabAttach SessionTabAction = "attach"
	// SessionTabDetach closes the session's tab; the session keeps running.
	SessionTabDetach SessionTabAction = "detach"
)

// RefusedError is an attach or detach claude-wrapper declined without changing
// anything. Reason is its sentence for the operator.
type RefusedError struct {
	Reason string
}

// Error implements error.
func (e *RefusedError) Error() string { return e.Reason }

// IsRefused unwraps err and returns the wrapper's reason when it declined.
func IsRefused(err error) (string, bool) {
	var refused *RefusedError
	if stderrors.As(err, &refused) {
		return refused.Reason, true
	}
	return "", false
}

// SessionTab performs one attach or detach.
func (c *httpClient) SessionTab(
	ctx context.Context, sessionID string, action SessionTabAction,
) error {
	path := sessionPath(sessionID) + "/" + string(action)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, nil)
	if err != nil {
		return errors.Wrapf(ctx, err, "build request %s", path)
	}
	response, err := c.slow.Do(request)
	if err != nil {
		return errors.Wrapf(ctx, err, "POST %s", path)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return errors.Wrapf(ctx, err, "read %s response", path)
	}
	switch response.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusConflict, http.StatusNotFound:
		if reason := refusalReason(body); reason != "" {
			return errors.Wrapf(ctx, &RefusedError{Reason: reason}, "%s session %s", action, sessionID)
		}
	}
	return statusError(ctx, path, response.StatusCode, body)
}

// refusalReason returns the sentence after the wrapper's `<token>: ` prefix, or
// "" for a body that is no refusal — a wrapper too old to know the route answers
// 404 too, and that must not read as "the session is gone".
func refusalReason(body []byte) string {
	var payload errorEnvelope
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	token, reason, found := strings.Cut(payload.Error.Message, ": ")
	if !found {
		return ""
	}
	switch token {
	case "session-gone", "not-dtach", "attached-elsewhere", ReasonNoPane:
		return reason
	}
	return ""
}
