// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package flaggedstate reads claude-wrapper's flagged-states endpoint — the
// wrapper's coarse verdict on every flagged row — and keeps a briefly cached,
// fail-open index of those verdicts for the board.
//
// Fail-open is the contract: a wrapper that cannot be reached, answers non-200
// or sends an unparseable body yields no verdicts at all, never an error, so
// the board renders exactly what it rendered before this package existed.
package flaggedstate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/bborbe/errors"

	"github.com/bborbe/vault-ui/pkg/openable"
)

const (
	// DefaultBaseURL is claude-wrapper's default base URL.
	DefaultBaseURL = openable.DefaultBaseURL
	// DefaultTimeout bounds one flagged-states request.
	DefaultTimeout = openable.DefaultTimeout
	// DefaultInterval is the period between two flagged-states reads.
	DefaultInterval = openable.DefaultInterval

	// flaggedStatesPath is the wrapper's flagged-states endpoint.
	flaggedStatesPath = "/api/1.0/flagged-states"

	// StateRunning is a row whose session is running.
	StateRunning = "running"
	// StateWaiting is a row whose session is waiting.
	StateWaiting = "waiting"
	// StateWaitingOnOperator is a row waiting on the operator.
	StateWaitingOnOperator = "waiting-on-operator"
	// StateBroken is a row whose session is broken.
	StateBroken = "broken"
	// StateExcluded is a row the wrapper excludes from its verdict.
	StateExcluded = "excluded"
)

// Row is one flagged row. Only the fields vault-ui reads are declared.
type Row struct {
	Key    string `json:"key"`
	State  string `json:"state"`
	Reason string `json:"reason"`
}

// Family is one vault's flagged-state block. Rows are only trustworthy when
// Ticked is true; Counts is a different token set and is never read.
type Family struct {
	Family   string         `json:"family"`
	Ticked   bool           `json:"ticked"`
	TickedAt string         `json:"ticked_at"`
	Counts   map[string]int `json:"counts"`
	Total    int            `json:"total"`
	Rows     []Row          `json:"rows"`
}

type envelope struct {
	Families []Family `json:"families"`
}

// Client reads the wrapper's flagged-state families.
type Client interface {
	Families(ctx context.Context) ([]Family, error)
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

// Families performs one GET of the flagged-states endpoint.
func (c *httpClient) Families(ctx context.Context) ([]Family, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+flaggedStatesPath, nil)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "build flagged-states request")
	}
	response, err := c.client.Do(request)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "get flagged-states")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.Errorf(ctx, "flagged-states returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "read flagged-states body")
	}
	var payload envelope
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, errors.Wrap(ctx, err, "parse flagged-states body")
	}
	return payload.Families, nil
}
