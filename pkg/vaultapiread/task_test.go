// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapiread_test

import (
	"context"
	stderrors "errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bborbe/vault-ui/pkg/pageerr"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultapiread"
	"github.com/bborbe/vault-ui/pkg/vaultapiread/mocks"
)

// newDocReader returns a DocumentReader double serving the entity documents a
// test declared and reporting every other id as a vault-api not-found. Its
// DocumentCallCount lets a test prove a cache hit made no request.
func newDocReader(docs map[string]*vaultapi.EntityDocument) *mocks.DocumentReader {
	reader := &mocks.DocumentReader{}
	reader.DocumentStub = func(
		_ context.Context, _ string, _ vaultapi.DocumentKind, id string,
	) (*vaultapi.EntityDocument, error) {
		if doc, ok := docs[id]; ok {
			return doc, nil
		}
		return nil, vaultapi.NotFoundError{Message: "not found"}
	}
	return reader
}

func TestShowTaskCarriesFiveFields(t *testing.T) {
	reader := newDocReader(map[string]*vaultapi.EntityDocument{
		"Show Fixture Task": {
			Title: "Show Fixture Task",
			Frontmatter: map[string]any{
				"status":            "in_progress",
				"phase":             "execution",
				"assignee":          "bborbe",
				"claude_session_id": "3f2a1c4e-0000-4000-8000-00000000abcd",
			},
			Body: "# Show Fixture Task\n",
		},
	})
	show := vaultapiread.NewTaskShow(reader, nil, "private-personal", "Tasks")

	detail, err := show.Execute(context.Background(), "/vault", "config-key", "Show Fixture Task")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Logf(
		"Name=%q Status=%q Phase=%q Assignee=%q ClaudeSessionID=%q",
		detail.Name, detail.Status, detail.Phase, detail.Assignee, detail.ClaudeSessionID,
	)
	if detail.Name != "Show Fixture Task" {
		t.Fatalf("Name: want %q, got %q", "Show Fixture Task", detail.Name)
	}
	if detail.Status != "in_progress" {
		t.Fatalf("Status: want %q, got %q", "in_progress", detail.Status)
	}
	if detail.Phase != "execution" {
		t.Fatalf("Phase: want %q, got %q", "execution", detail.Phase)
	}
	if detail.Assignee != "bborbe" {
		t.Fatalf("Assignee: want %q, got %q", "bborbe", detail.Assignee)
	}
	if detail.ClaudeSessionID != "3f2a1c4e-0000-4000-8000-00000000abcd" {
		t.Fatalf(
			"ClaudeSessionID: want %q, got %q",
			"3f2a1c4e-0000-4000-8000-00000000abcd", detail.ClaudeSessionID,
		)
	}
}

func TestShowTaskCacheHitMakesNoPageRequest(t *testing.T) {
	source := vaultapi.NewSourceFromData(
		[]vaultapi.Task{{
			Title:    "Warm",
			Status:   "next",
			Phase:    "todo",
			Assignee: "alice",
			Vault:    "v",
			Path:     "Tasks/Warm.md",
		}},
		nil, nil, []string{"v"},
	)
	reader := newDocReader(map[string]*vaultapi.EntityDocument{})
	show := vaultapiread.NewTaskShow(reader, source, "v", "Tasks")

	warm, err := show.Execute(context.Background(), "/vault", "v", "Warm")
	if err != nil {
		t.Fatalf("cached read: unexpected error: %v", err)
	}
	t.Logf("cache hit page requests=%d", reader.DocumentCallCount())
	if warm.Name != "Warm" || warm.Status != "next" || warm.Assignee != "alice" {
		t.Fatalf("cached detail not carried: %+v", warm)
	}
	if reader.DocumentCallCount() != 0 {
		t.Fatalf("a cache hit must make no page request, got %d", reader.DocumentCallCount())
	}

	_, err = show.Execute(context.Background(), "/vault", "v", "Cold")
	t.Logf("cache miss page requests=%d", reader.DocumentCallCount())
	if !stderrors.Is(err, pageerr.ErrNotFound) {
		t.Fatalf("a cold row must report not found, got %v", err)
	}
	if reader.DocumentCallCount() != 1 {
		t.Fatalf("a cache miss must make exactly one page request, got %d", reader.DocumentCallCount())
	}
}

func TestShowTaskReportsNotFoundWithoutDiskFallback(t *testing.T) {
	vaultDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(vaultDir, "Tasks"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(vaultDir, "Tasks", "Row.md"),
		[]byte("---\nstatus: next\n---\n# Row\n"), 0o600,
	); err != nil {
		t.Fatalf("write: %v", err)
	}

	reader := newDocReader(map[string]*vaultapi.EntityDocument{})
	show := vaultapiread.NewTaskShow(reader, nil, "v", "Tasks")

	_, err := show.Execute(context.Background(), vaultDir, "v", "Row")
	if !stderrors.Is(err, pageerr.ErrNotFound) {
		t.Fatalf("want pageerr.ErrNotFound even though the file exists on disk, got %v", err)
	}
	if reader.DocumentCallCount() != 1 {
		t.Fatalf("want one page request, got %d", reader.DocumentCallCount())
	}
}
