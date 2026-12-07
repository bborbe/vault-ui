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
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/bborbe/errors"
)

// DefaultBaseURL is claude-wrapper's default base URL, shared with the openable
// client. The production value comes from CLAUDE_WRAPPER_URL.
const DefaultBaseURL = "http://localhost:18090"

// DefaultTimeout bounds one stop request. A close runs the wrapper's close
// steps, so it gets more room than the read-only openable request.
const DefaultTimeout = 60 * time.Second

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
}

// UnavailableError reports a wrapper that could not be reached or answered
// something other than a stop response.
type UnavailableError struct {
	Reason string
}

func (e *UnavailableError) Error() string { return e.Reason }

// Client stops one session through the wrapper.
type Client interface {
	Stop(ctx context.Context, vault, kind, name string) (*Response, error)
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
	payload, err := json.Marshal(request{Vault: vault, Kind: kind, Name: name})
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
		return nil, &UnavailableError{Reason: "claude-wrapper unreachable: " + err.Error()}
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, &UnavailableError{Reason: "read claude-wrapper stop response: " + err.Error()}
	}
	if response.StatusCode != http.StatusOK {
		return nil, &UnavailableError{
			Reason: "claude-wrapper stop returned HTTP " + http.StatusText(response.StatusCode),
		}
	}
	var parsed Response
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &UnavailableError{Reason: "parse claude-wrapper stop response: " + err.Error()}
	}
	return &parsed, nil
}
