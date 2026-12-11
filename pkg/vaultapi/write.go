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

	"github.com/bborbe/errors"
)

// Writer is the write side of vault-api: the typed mutation endpoints that make
// vault-api the single writer for a vault. vault-ui's board writes and its
// cleanup sweep go through these, so no write is applied to the vault from
// vault-ui's own process.
//
// Every method takes the row's id — vault-api resolves it by task identifier,
// name or slug — and returns nil only on the 2xx the endpoint answers.
type Writer interface {
	// PatchTask writes the given frontmatter fields on one task. A "body" key
	// replaces the file's body in the same commit as the field changes.
	PatchTask(ctx context.Context, id string, fields map[string]any) error
	// ApproveTask moves a task out of the approval inbox and records who
	// approved it. It is a verb, not a field write: vault-api refuses
	// approved_by/approved_at through PATCH.
	ApproveTask(ctx context.Context, id, approvedBy string) error
	// DeleteTaskField removes one frontmatter key from a task. vault-api accepts
	// only the session keys; clearing claude_session_id additionally requires
	// the reset marker.
	DeleteTaskField(ctx context.Context, id, key string) error

	PatchGoal(ctx context.Context, id string, fields map[string]any) error
	ApproveGoal(ctx context.Context, id, approvedBy string) error
	DeleteGoalField(ctx context.Context, id, key string) error

	PatchTopic(ctx context.Context, id string, fields map[string]any) error
	ApproveTopic(ctx context.Context, id, approvedBy string) error
	DeleteTopicField(ctx context.Context, id, key string) error
}

// WriteError reports a non-2xx answer from a write endpoint, carrying the code
// and vault-api's own error body so a caller can surface the refusal reason.
type WriteError struct {
	Code int
	Body string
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
func (c *client) PatchTask(ctx context.Context, id string, fields map[string]any) error {
	return c.write(ctx, http.MethodPatch, "/api/v1/tasks/"+escapeID(id), fields)
}

// ApproveTask implements Writer.
func (c *client) ApproveTask(ctx context.Context, id, approvedBy string) error {
	return c.write(
		ctx, http.MethodPost, "/api/v1/tasks/"+escapeID(id)+"/approve",
		map[string]any{"approved_by": approvedBy},
	)
}

// DeleteTaskField implements Writer.
func (c *client) DeleteTaskField(ctx context.Context, id, key string) error {
	return c.deleteField(ctx, "/api/v1/tasks/"+escapeID(id)+"/fields/"+url.PathEscape(key), key)
}

// PatchGoal implements Writer.
func (c *client) PatchGoal(ctx context.Context, id string, fields map[string]any) error {
	return c.write(ctx, http.MethodPatch, "/api/v1/goals/"+escapeID(id), fields)
}

// ApproveGoal implements Writer.
func (c *client) ApproveGoal(ctx context.Context, id, approvedBy string) error {
	return c.write(
		ctx, http.MethodPost, "/api/v1/goals/"+escapeID(id)+"/approve",
		map[string]any{"approved_by": approvedBy},
	)
}

// DeleteGoalField implements Writer.
func (c *client) DeleteGoalField(ctx context.Context, id, key string) error {
	return c.deleteField(ctx, "/api/v1/goals/"+escapeID(id)+"/fields/"+url.PathEscape(key), key)
}

// PatchTopic implements Writer.
func (c *client) PatchTopic(ctx context.Context, id string, fields map[string]any) error {
	return c.write(ctx, http.MethodPatch, "/api/v1/topics/"+escapeID(id), fields)
}

// ApproveTopic implements Writer.
func (c *client) ApproveTopic(ctx context.Context, id, approvedBy string) error {
	return c.write(
		ctx, http.MethodPost, "/api/v1/topics/"+escapeID(id)+"/approve",
		map[string]any{"approved_by": approvedBy},
	)
}

// DeleteTopicField implements Writer.
func (c *client) DeleteTopicField(ctx context.Context, id, key string) error {
	return c.deleteField(ctx, "/api/v1/topics/"+escapeID(id)+"/fields/"+url.PathEscape(key), key)
}

// deleteField issues the DELETE, carrying the reset marker for the session key.
func (c *client) deleteField(ctx context.Context, path, key string) error {
	if key == sessionResetField {
		path += "?reset=true"
	}
	return c.write(ctx, http.MethodDelete, path, nil)
}

// write issues one mutating request and returns nil only on a 2xx. The response
// body is drained so the connection is reusable, and a refusal's body is kept in
// the error because vault-api's error text names the guard that refused.
func (c *client) write(ctx context.Context, method, path string, payload any) error {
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
	response, err := c.http.Do(request)
	if err != nil {
		return errors.Wrapf(ctx, err, "%s %s", method, path)
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 8*1024))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return WriteError{Code: response.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	return nil
}

// escapeID escapes one path segment. A row id is a page name and may contain
// spaces; it must never introduce a path separator.
func escapeID(id string) string {
	return url.PathEscape(id)
}
