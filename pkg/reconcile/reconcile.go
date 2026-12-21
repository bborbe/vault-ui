// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package reconcile calls claude-wrapper's reconcile endpoint, which compares
// one task, goal or topic page's wanted state (`running`) with the row's actual
// session state and opens, closes or leaves the row alone. The card writes the
// page's `running` field through vault-api and then calls this.
package reconcile

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/bborbe/errors"
)

// DefaultBaseURL is claude-wrapper's default base URL, shared with the stop and
// openable clients. The production value comes from CLAUDE_WRAPPER_URL.
const DefaultBaseURL = "http://localhost:18090"

// DefaultTimeout bounds one reconcile request. A reconcile can run a guarded
// close (the wrapper bounds one stop at 4 minutes) or open a session, so it gets
// the same room as the stop route.
const DefaultTimeout = 270 * time.Second

// maxReasonBody caps the wrapper reply body quoted in an error reason.
const maxReasonBody = 300

// reconcilePath is the wrapper's reconcile endpoint.
const reconcilePath = "/api/1.0/reconcile"

// Result values the wrapper reports. A refusal is "refused:<token>".
const (
	ResultOpened = "opened"
	ResultClosed = "closed"
	ResultNoop   = "noop"
)

// Response is the wrapper's answer to a reconcile request.
type Response struct {
	Vault      string `json:"vault"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Running    bool   `json:"running"`
	RunningSet bool   `json:"running_set"`
	SessionID  string `json:"session_id"`
	Action     string `json:"action"`
	Result     string `json:"result"`
	Detail     string `json:"detail"`
	// Forced reports that the wrapper closed the session with no guards (the
	// request's one-shot now flag).
	Forced bool `json:"forced,omitempty"`
}

type request struct {
	Vault string `json:"vault"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	// Now is the one-shot force flag: when true the wrapper force-closes the
	// row's session mid-turn, skipping the idle/busy and gate guards.
	Now bool `json:"now,omitempty"`
}

// UnavailableError reports a wrapper that could not be reached or answered
// something other than a reconcile response.
type UnavailableError struct {
	Reason string
	Cause  error
}

func (e *UnavailableError) Error() string { return e.Reason }

// Unwrap returns the underlying cause, if any.
func (e *UnavailableError) Unwrap() error { return e.Cause }

// Client reconciles one row through the wrapper. now is the one-shot force
// flag: when true the wrapper force-closes the row's session mid-turn.
type Client interface {
	Reconcile(ctx context.Context, vault, kind, name string, now bool) (*Response, error)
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

// Reconcile performs one POST of the reconcile endpoint. Any failure to reach
// the wrapper or to read a 200 reconcile response is an *UnavailableError.
func (c *httpClient) Reconcile(
	ctx context.Context, vault, kind, name string, now bool,
) (*Response, error) {
	payload, err := json.Marshal(request{Vault: vault, Kind: kind, Name: name, Now: now})
	if err != nil {
		return nil, errors.Wrap(ctx, err, "marshal reconcile request")
	}
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, c.baseURL+reconcilePath, bytes.NewReader(payload),
	)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "build reconcile request")
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(req)
	if err != nil {
		if isTimeout(err) {
			return nil, &UnavailableError{
				Reason: "claude-wrapper reconcile timed out: " + err.Error(),
				Cause:  err,
			}
		}
		return nil, &UnavailableError{
			Reason: "claude-wrapper unreachable: " + err.Error(),
			Cause:  err,
		}
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, &UnavailableError{
			Reason: "read claude-wrapper reconcile response: " + err.Error(),
			Cause:  err,
		}
	}
	if response.StatusCode != http.StatusOK {
		reason := "claude-wrapper reconcile returned HTTP " +
			http.StatusText(response.StatusCode)
		if text := truncate(strings.TrimSpace(string(body)), maxReasonBody); text != "" {
			reason += ": " + text
		}
		return nil, &UnavailableError{Reason: reason}
	}
	var parsed Response
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &UnavailableError{
			Reason: "parse claude-wrapper reconcile response: " + err.Error(),
			Cause:  err,
		}
	}
	if parsed.Result == "" {
		return nil, &UnavailableError{Reason: "claude-wrapper reconcile response has no result"}
	}
	return &parsed, nil
}

// isTimeout reports whether err is a deadline or timeout failure.
func isTimeout(err error) bool {
	if stderrors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
		return true
	}
	var netErr net.Error
	return stderrors.As(err, &netErr) && netErr.Timeout()
}

// truncate shortens text to at most limit runes.
func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
