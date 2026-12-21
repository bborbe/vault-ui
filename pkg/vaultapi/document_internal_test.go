// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDocumentPathBuildsTheKindEndpoint(t *testing.T) {
	cases := []struct {
		kind  DocumentKind
		id    string
		vault string
		want  string
	}{
		{
			DocumentKindTask,
			"Alpha",
			"private-personal",
			"/api/v1/tasks/Alpha?vault=private-personal",
		},
		{
			DocumentKindGoal,
			"My Goal",
			"private-personal",
			"/api/v1/goals/My%20Goal/content?vault=private-personal",
		},
		{
			DocumentKindTopic,
			"fleet-topic",
			"",
			"/api/v1/topics/fleet-topic/content",
		},
	}
	for _, tc := range cases {
		got, ok := documentPath(tc.kind, tc.id, tc.vault)
		if !ok || got != tc.want {
			t.Fatalf(
				"documentPath(%s, %s, %s) = %q, %v; want %q",
				tc.kind, tc.id, tc.vault, got, ok, tc.want,
			)
		}
	}
	if _, ok := documentPath("unknown", "x", ""); ok {
		t.Fatal("want an unknown kind refused")
	}
}

func TestDocumentDecodesTheEntityDocument(t *testing.T) {
	var gotRequestURI string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRequestURI = r.URL.RequestURI()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":          "alpha",
			"title":       "Alpha",
			"frontmatter": map[string]any{"status": "next"},
			"body":        "# Alpha\n",
		})
	}))
	defer server.Close()

	client := newClient(Config{BaseURL: server.URL})
	doc, err := client.Document(
		context.Background(), "private-personal", DocumentKindTask, "Alpha",
	)
	if err != nil {
		t.Fatalf("document: %v", err)
	}
	if gotRequestURI != "/api/v1/tasks/Alpha?vault=private-personal" {
		t.Fatalf("want the task content endpoint, got %q", gotRequestURI)
	}
	if doc.Title != "Alpha" || doc.Body != "# Alpha\n" {
		t.Fatalf("document not decoded: %+v", doc)
	}
	if status, _ := doc.Frontmatter["status"].(string); status != "next" {
		t.Fatalf("want frontmatter status next, got %v", doc.Frontmatter)
	}
}

func TestDocumentMapsNotFoundAndUnknownKind(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not_found"}`))
	}))
	defer server.Close()

	client := newClient(Config{BaseURL: server.URL})
	_, err := client.Document(context.Background(), "v", DocumentKindGoal, "Missing")
	var notFound NotFoundError
	if !stderrors.As(err, &notFound) {
		t.Fatalf("want a NotFoundError, got %v", err)
	}
	if _, err := client.Document(context.Background(), "v", "unknown", "x"); err == nil {
		t.Fatal("want an unknown kind refused")
	}
}
