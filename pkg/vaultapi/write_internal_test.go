// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bborbe/vault-cli/pkg/domain"
)

func TestChangedFieldsSkipsUnchangedAndIdentifiers(t *testing.T) {
	previous := map[string]any{"flag": false, "status": "in_progress", "task_identifier": "a"}
	next := map[string]any{"flag": true, "status": "in_progress", "task_identifier": "b"}

	fields, cleared := changedFields(previous, next)

	if len(cleared) != 0 {
		t.Fatalf("want no cleared keys, got %v", cleared)
	}
	if len(fields) != 1 {
		t.Fatalf("want 1 changed field, got %v", fields)
	}
	if fields["flag"] != true {
		t.Fatalf("want flag=true, got %v", fields["flag"])
	}
	if _, ok := fields["task_identifier"]; ok {
		t.Fatal("task_identifier must never be sent")
	}
}

func TestChangedFieldsReportsClearsSeparately(t *testing.T) {
	previous := map[string]any{"claude_session_id": "abc", "status": "in_progress"}
	next := map[string]any{"status": "in_progress"}

	fields, cleared := changedFields(previous, next)

	if len(fields) != 0 {
		t.Fatalf("a clear is not a field write, got %v", fields)
	}
	if len(cleared) != 1 || cleared[0] != "claude_session_id" {
		t.Fatalf("want claude_session_id reported as cleared, got %v", cleared)
	}
}

func TestChangedBodyReportsBodyOnlyContent(t *testing.T) {
	prev := domain.NewTask(
		map[string]any{"status": "next"},
		domain.FileMetadata{Name: "A"},
		domain.Content("# Body\n"),
	)
	body, changed := changedBody(prev, "# Body\n\nmore\n")
	if !changed || body != "# Body\n\nmore\n" {
		t.Fatalf("want the body alone, got changed=%v body=%q", changed, body)
	}
	if _, changed := changedBody(prev, "# Body\n"); changed {
		t.Fatal("an unchanged body must not be reported as changed")
	}
}

func TestRowIDPrefersIdentifier(t *testing.T) {
	if got := rowID("uuid-1", "Name"); got != "uuid-1" {
		t.Fatalf("want identifier, got %q", got)
	}
	if got := rowID("", "Name"); got != "Name" {
		t.Fatalf("want name, got %q", got)
	}
}

func TestWriterSendsTypedRequests(t *testing.T) {
	type call struct {
		method string
		path   string
		query  string
		body   map[string]any
	}
	var calls []call
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorded := call{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery}
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&recorded.body)
		}
		calls = append(calls, recorded)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	writer := NewWriter(Config{BaseURL: server.URL})
	ctx := context.Background()

	if err := writer.PatchTask(ctx, "private-trading", "Alpha", map[string]any{"flag": true}); err != nil {
		t.Fatalf("patch task: %v", err)
	}
	if err := writer.ApproveTask(ctx, "", "Alpha", "operator"); err != nil {
		t.Fatalf("approve task: %v", err)
	}
	if err := writer.DeleteTaskField(ctx, "", "Alpha", "claude_session_id"); err != nil {
		t.Fatalf("delete task field: %v", err)
	}
	if err := writer.PatchGoal(ctx, "", "Goal", map[string]any{"status": "in_progress"}); err != nil {
		t.Fatalf("patch goal: %v", err)
	}
	// A named vault on a DELETE must survive the reset marker's own query, and an
	// id carrying spaces must stay a single escaped path segment.
	if err := writer.DeleteTaskField(ctx, "private trading", "My Task", "claude_session_id"); err != nil {
		t.Fatalf("delete named task field: %v", err)
	}

	want := []call{
		{
			method: http.MethodPatch,
			path:   "/api/v1/tasks/Alpha",
			query:  "vault=private-trading",
			body:   map[string]any{"flag": true},
		},
		{
			method: http.MethodPost,
			path:   "/api/v1/tasks/Alpha/approve",
			body:   map[string]any{"approved_by": "operator"},
		},
		{
			method: http.MethodDelete,
			path:   "/api/v1/tasks/Alpha/fields/claude_session_id",
			query:  "reset=true",
		},
		{
			method: http.MethodPatch,
			path:   "/api/v1/goals/Goal",
			body:   map[string]any{"status": "in_progress"},
		},
		{
			method: http.MethodDelete,
			path:   "/api/v1/tasks/My Task/fields/claude_session_id",
			query:  "vault=private+trading&reset=true",
		},
	}
	if len(calls) != len(want) {
		t.Fatalf("want %d calls, got %d: %v", len(want), len(calls), calls)
	}
	for i := range want {
		if calls[i].method != want[i].method || calls[i].path != want[i].path ||
			calls[i].query != want[i].query {
			t.Fatalf("call %d: want %+v, got %+v", i, want[i], calls[i])
		}
		if want[i].body != nil && calls[i].body["flag"] != want[i].body["flag"] {
			t.Fatalf("call %d body: want %+v, got %+v", i, want[i].body, calls[i].body)
		}
	}
}

func TestGatewaySecretHeaderOnReadsAndWrites(t *testing.T) {
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get(GatewaySecretHeader))
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()

	cfg := Config{BaseURL: server.URL, GatewaySecret: "s3cret"}
	ctx := context.Background()

	if _, err := New(cfg).ListTasks(ctx, nil); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if err := NewWriter(cfg).PatchTask(ctx, "", "Alpha", map[string]any{"flag": true}); err != nil {
		t.Fatalf("patch task: %v", err)
	}

	if len(seen) != 2 {
		t.Fatalf("want 2 calls, got %d", len(seen))
	}
	for i, value := range seen {
		if value != "s3cret" {
			t.Fatalf("call %d: want the gateway secret on the header, got %q", i, value)
		}
	}
}

func TestNoGatewaySecretHeaderWhenUnset(t *testing.T) {
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get(GatewaySecretHeader))
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()

	if _, err := New(Config{BaseURL: server.URL}).ListTasks(context.Background(), nil); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(seen) != 1 || seen[0] != "" {
		t.Fatalf("want no header when the secret is unset, got %v", seen)
	}
}

func TestWriteIntoMarksTheBootGate(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		starting bool
	}{
		{"503 starting is booting", http.StatusServiceUnavailable, `{"status":"starting"}`, true},
		{"400 with the starting body is a refusal", http.StatusBadRequest, `{"status":"starting"}`, false},
		{"503 with another body is an outage", http.StatusServiceUnavailable, `{"ready":false}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			err := NewWriter(Config{BaseURL: server.URL}).PatchTask(
				context.Background(), "", "Alpha", map[string]any{"flag": true},
			)
			writeErr, ok := err.(WriteError)
			if !ok {
				t.Fatalf("want WriteError, got %T %v", err, err)
			}
			if writeErr.Starting != tc.starting {
				t.Fatalf("want Starting=%t, got %t", tc.starting, writeErr.Starting)
			}
		})
	}
}

func TestWriterReportsRefusal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"approval_is_a_verb"}`))
	}))
	defer server.Close()

	err := NewWriter(Config{BaseURL: server.URL}).PatchTask(
		context.Background(), "", "Alpha", map[string]any{"approved_by": "operator"},
	)
	if err == nil {
		t.Fatal("want a refusal, got nil")
	}
	refusal, ok := err.(WriteError)
	if !ok || refusal.Code != http.StatusConflict {
		t.Fatalf("want WriteError 409, got %T %v", err, err)
	}
}
