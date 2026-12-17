// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package stop calls claude-wrapper's stop endpoint, which closes the live
// session of one task, goal or topic. The call is idempotent: calling it again
// retries the close.
package stop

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

// DefaultBaseURL is claude-wrapper's default base URL, shared with the openable
// client. The production value comes from CLAUDE_WRAPPER_URL.
const DefaultBaseURL = "http://localhost:18090"

// DefaultTimeout bounds one stop request. A close runs the wrapper's close
// steps (the wrapper bounds one stop at 4 minutes), so it gets far more room
// than the read-only openable request.
const DefaultTimeout = 270 * time.Second

// maxReasonBody caps the wrapper reply body quoted in an error reason.
const maxReasonBody = 300

// stopPath is the wrapper's stop endpoint.
const stopPath = "/api/1.0/stop"

// Result values the wrapper reports. A refusal is "refused:<token>".
const (
	ResultClosed  = "closed"
	ResultStopped = "stopped"
)

// Step is one close step the wrapper ran.
type Step struct {
	Step   string `json:"step"`
	OK     bool   `json:"ok"`
	Output string `json:"output"`
}

// Response is the wrapper's answer to a stop request.
type Response struct {
	Vault     string `json:"vault"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	SessionID string `json:"session_id"`
	Result    string `json:"result"`
	Detail    string `json:"detail"`
	Steps     []Step `json:"steps"`
}

type request struct {
	Vault string `json:"vault"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Force bool   `json:"force,omitempty"`
}

// UnavailableError reports a wrapper that could not be reached or answered
// something other than a stop response.
type UnavailableError struct {
	Reason string
	Cause  error
}

func (e *UnavailableError) Error() string { return e.Reason }

// Unwrap returns the underlying cause, if any.
func (e *UnavailableError) Unwrap() error { return e.Cause }

// Client stops one session through the wrapper.
type Client interface {
	Stop(ctx context.Context, vault, kind, name string) (*Response, error)
	// StopForce is the operator's second press on Force Close: the same stop with
	// the wrapper's close unguarded (no busy/gate/worker/worktree refusal).
	StopForce(ctx context.Context, vault, kind, name string) (*Response, error)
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

// Stop performs one POST of the stop endpoint. Any failure to reach the wrapper
// or to read a 200 stop response is an *UnavailableError.
func (c *httpClient) Stop(ctx context.Context, vault, kind, name string) (*Response, error) {
	return c.post(ctx, request{Vault: vault, Kind: kind, Name: name})
}

// StopForce is Stop with force set, which makes the wrapper close the session
// with no guards. Any failure to reach the wrapper or to read a 200 stop
// response is an *UnavailableError.
func (c *httpClient) StopForce(ctx context.Context, vault, kind, name string) (*Response, error) {
	return c.post(ctx, request{Vault: vault, Kind: kind, Name: name, Force: true})
}

// post performs one POST of the stop endpoint with the given request body.
func (c *httpClient) post(ctx context.Context, stopRequest request) (*Response, error) {
	payload, err := json.Marshal(stopRequest)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "marshal stop request")
	}
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, c.baseURL+stopPath, bytes.NewReader(payload),
	)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "build stop request")
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(req)
	if err != nil {
		if isTimeout(err) {
			return nil, &UnavailableError{
				Reason: "claude-wrapper stop timed out: " + err.Error(),
				Cause:  err,
			}
		}
		return nil, &UnavailableError{Reason: "claude-wrapper unreachable: " + err.Error(), Cause: err}
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, &UnavailableError{
			Reason: "read claude-wrapper stop response: " + err.Error(),
			Cause:  err,
		}
	}
	if response.StatusCode != http.StatusOK {
		reason := "claude-wrapper stop returned HTTP " + http.StatusText(response.StatusCode)
		if text := truncate(strings.TrimSpace(string(body)), maxReasonBody); text != "" {
			reason += ": " + text
		}
		return nil, &UnavailableError{Reason: reason}
	}
	var parsed Response
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &UnavailableError{
			Reason: "parse claude-wrapper stop response: " + err.Error(),
			Cause:  err,
		}
	}
	if parsed.Result == "" {
		return nil, &UnavailableError{Reason: "claude-wrapper stop response has no result"}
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
