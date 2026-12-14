// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bborbe/errors"
)

// Writer is the write side of vault-api: the typed mutation endpoints that make
// vault-api the single writer for a vault. vault-ui's board writes and its
// cleanup sweep go through these, so no write is applied to the vault from
// vault-ui's own process.
//
// Every method takes the vault the row belongs to and the row's id — vault-api
// resolves the id inside that ONE vault, so a write can never land in another
// vault that happens to hold the same identifier. An empty vault means the
// primary vault, which is what a single-vault deployment serves.
//
// Every method returns nil only on the 2xx the endpoint answers.
type Writer interface {
	// PatchTask writes the given frontmatter fields on one task. A "body" key
	// replaces the file's body in the same commit as the field changes.
	PatchTask(ctx context.Context, vault, id string, fields map[string]any) error
	// ApproveTask moves a task out of the approval inbox and records who
	// approved it. It is a verb, not a field write: vault-api refuses
	// approved_by/approved_at through PATCH.
	ApproveTask(ctx context.Context, vault, id, approvedBy string) error
	// DeleteTaskField removes one frontmatter key from a task. vault-api accepts
	// only the session keys; clearing claude_session_id additionally requires
	// the reset marker.
	DeleteTaskField(ctx context.Context, vault, id, key string) error

	PatchGoal(ctx context.Context, vault, id string, fields map[string]any) error
	ApproveGoal(ctx context.Context, vault, id, approvedBy string) error
	DeleteGoalField(ctx context.Context, vault, id, key string) error

	PatchTopic(ctx context.Context, vault, id string, fields map[string]any) error
	ApproveTopic(ctx context.Context, vault, id, approvedBy string) error
	DeleteTopicField(ctx context.Context, vault, id, key string) error

	// WriteDailyNote splices one entry into a daily note and reports what the
	// route did. The route is the only writer of a daily note; the board's
	// WorkOn/Defer/Complete go through it rather than rewriting the page.
	WriteDailyNote(
		ctx context.Context, vault, date, section, entry string, remove bool,
	) (DailyNoteAction, error)
}

// WriteError reports a non-2xx answer from a write endpoint, carrying the code
// and vault-api's own error body so a caller can surface the refusal reason.
type WriteError struct {
	Code int
	Body string
	// Starting is set when the answer is vault-api's boot gate: a 503 carrying
	// {"status":"starting"}. It is a "not ready yet" signal, not a refusal, so a
	// caller can hold the write until vault-api reports ready instead of
	// treating it as terminal.
	Starting bool
}

// Error implements error.
func (e WriteError) Error() string {
	return "vault-api write refused: status " + strconv.Itoa(e.Code) + " " + e.Body
}

// sessionResetField is the one key whose clear must carry the reset marker, so a
// bare field-clear cannot silently drop a live session.
const sessionResetField = "claude_session_id"

// NewWriter returns a Writer against cfg.BaseURL.
func NewWriter(cfg Config) Writer {
	return newClient(cfg)
}

// PatchTask implements Writer.
func (c *client) PatchTask(ctx context.Context, vault, id string, fields map[string]any) error {
	return c.write(ctx, http.MethodPatch, vaultPath(vault, "/api/v1/tasks/"+escapeID(id)), fields)
}

// ApproveTask implements Writer.
func (c *client) ApproveTask(ctx context.Context, vault, id, approvedBy string) error {
	return c.write(
		ctx, http.MethodPost, vaultPath(vault, "/api/v1/tasks/"+escapeID(id)+"/approve"),
		map[string]any{"approved_by": approvedBy},
	)
}

// DeleteTaskField implements Writer.
func (c *client) DeleteTaskField(ctx context.Context, vault, id, key string) error {
	return c.deleteField(
		ctx, vault, "/api/v1/tasks/"+escapeID(id)+"/fields/"+url.PathEscape(key), key,
	)
}

// PatchGoal implements Writer.
func (c *client) PatchGoal(ctx context.Context, vault, id string, fields map[string]any) error {
	return c.write(ctx, http.MethodPatch, vaultPath(vault, "/api/v1/goals/"+escapeID(id)), fields)
}

// ApproveGoal implements Writer.
func (c *client) ApproveGoal(ctx context.Context, vault, id, approvedBy string) error {
	return c.write(
		ctx, http.MethodPost, vaultPath(vault, "/api/v1/goals/"+escapeID(id)+"/approve"),
		map[string]any{"approved_by": approvedBy},
	)
}

// DeleteGoalField implements Writer.
func (c *client) DeleteGoalField(ctx context.Context, vault, id, key string) error {
	return c.deleteField(
		ctx, vault, "/api/v1/goals/"+escapeID(id)+"/fields/"+url.PathEscape(key), key,
	)
}

// PatchTopic implements Writer.
func (c *client) PatchTopic(ctx context.Context, vault, id string, fields map[string]any) error {
	return c.write(ctx, http.MethodPatch, vaultPath(vault, "/api/v1/topics/"+escapeID(id)), fields)
}

// ApproveTopic implements Writer.
func (c *client) ApproveTopic(ctx context.Context, vault, id, approvedBy string) error {
	return c.write(
		ctx, http.MethodPost, vaultPath(vault, "/api/v1/topics/"+escapeID(id)+"/approve"),
		map[string]any{"approved_by": approvedBy},
	)
}

// DeleteTopicField implements Writer.
func (c *client) DeleteTopicField(ctx context.Context, vault, id, key string) error {
	return c.deleteField(
		ctx, vault, "/api/v1/topics/"+escapeID(id)+"/fields/"+url.PathEscape(key), key,
	)
}

// vaultPath names the vault on a write path. vault-api resolves the id inside the
// named vault only, so the name is what keeps a write out of another vault that
// holds the same identifier. An empty name leaves the query off, which is the
// primary vault — the shape every single-vault deployment uses.
func vaultPath(vault, path string) string {
	if vault == "" {
		return path
	}
	return path + "?vault=" + url.QueryEscape(vault)
}

// deleteField issues the DELETE, carrying the reset marker for the session key.
func (c *client) deleteField(ctx context.Context, vault, path, key string) error {
	query := ""
	if key == sessionResetField {
		query = "reset=true"
	}
	if vault != "" {
		named := "vault=" + url.QueryEscape(vault)
		if query != "" {
			query = named + "&" + query
		} else {
			query = named
		}
	}
	if query != "" {
		path += "?" + query
	}
	return c.write(ctx, http.MethodDelete, path, nil)
}

// write issues one mutating request and returns nil only on a 2xx. The response
// body is drained so the connection is reusable, and a refusal's body is kept in
// the error because vault-api's error text names the guard that refused.
func (c *client) write(ctx context.Context, method, path string, payload any) error {
	return c.writeInto(ctx, method, path, payload, nil)
}

// writeInto issues the write and decodes a 2xx body into out when out is
// non-nil. A non-2xx answer becomes a WriteError carrying vault-api's own body,
// so a caller can surface the refusal reason.
func (c *client) writeInto(
	ctx context.Context,
	method string,
	path string,
	payload any,
	out any,
) error {
	// The deadline covers the whole write — the fault hook's sleep included —
	// so a fault-injected delay really does overshoot it. A client Timeout alone
	// bounds only the request and would let the sleep pass unmeasured.
	ctx, cancel := context.WithTimeout(ctx, writeDeadline())
	defer cancel()
	var reader io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return errors.Wrap(ctx, err, "marshal write payload")
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return errors.Wrap(ctx, err, "build write request")
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	c.authorize(request)
	// The fault hook fires at most once per process. It sits before the request
	// so a scratch instance can make this apply overshoot its deadline without a
	// loaded machine and without touching a live board.
	if delay := takeFaultDelay(); delay > 0 {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.Wrap(ctx, ctx.Err(), "write fault delay cancelled")
		case <-timer.C:
		}
	}
	response, err := c.httpWrite.Do(request)
	if err != nil {
		return errors.Wrapf(ctx, err, "%s %s", method, path)
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 8*1024))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return WriteError{
			Code: response.StatusCode,
			Body: strings.TrimSpace(string(body)),
			// Mirror isStartingBody's own gate: only a 503 whose body is the
			// boot answer is "starting". A 4xx whose body happens to carry the
			// same JSON is still a refusal.
			Starting: response.StatusCode == http.StatusServiceUnavailable &&
				isStartingBodyBytes(body),
		}
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return errors.Wrapf(ctx, err, "decode %s %s response", method, path)
		}
	}
	return nil
}

// escapeID escapes one path segment. A row id is a page name and may contain
// spaces; it must never introduce a path separator.
func escapeID(id string) string {
	return url.PathEscape(id)
}
