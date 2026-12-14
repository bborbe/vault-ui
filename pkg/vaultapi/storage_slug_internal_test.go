// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// recordingGoalPageReader answers only for the name it is told to accept and
// records every lookup it receives. A double that succeeds for any input would
// let the slug fallback pass without ever being exercised.
type recordingGoalPageReader struct {
	accept string
	calls  []string
}

func (r *recordingGoalPageReader) Page(
	_ context.Context, _ string, pagePath string,
) (*Page, error) {
	name := strings.TrimSuffix(filepath.Base(pagePath), ".md")
	r.calls = append(r.calls, name)
	if name != r.accept {
		return nil, NotFoundError{Message: "goal not found: " + name}
	}
	return &Page{Name: name, Path: pagePath, Content: "---\npage_type: goal\n---\n"}, nil
}

var _ PageReader = &recordingGoalPageReader{}

// TestGoalStorageFindGoalByNameFallsBackToTheSlug pins the call site, not just
// the helper: the first lookup carries the slug the board sends and fails, the
// second carries the resolved page title and succeeds.
func TestGoalStorageFindGoalByNameFallsBackToTheSlug(t *testing.T) {
	vaultPath := t.TempDir()
	goalsDir := "24 Goals"
	if err := os.MkdirAll(filepath.Join(vaultPath, goalsDir), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	page := filepath.Join(vaultPath, goalsDir, "A Flag Starts the Work It Names.md")
	if err := os.WriteFile(page, []byte("---\npage_type: goal\n---\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	reader := &recordingGoalPageReader{accept: "A Flag Starts the Work It Names"}
	goalStorage := NewGoalStorage(reader, nil, vaultPath, goalsDir, "private-personal")

	goal, err := goalStorage.FindGoalByName(
		context.Background(), vaultPath, "a-flag-starts-the-work-it-names",
	)
	if err != nil {
		t.Fatalf("want the slug to resolve through the fallback, got: %v", err)
	}
	if goal == nil {
		t.Fatal("want the resolved goal")
	}
	want := []string{"a-flag-starts-the-work-it-names", "A Flag Starts the Work It Names"}
	if len(reader.calls) != len(want) {
		t.Fatalf("calls = %v, want %v", reader.calls, want)
	}
	for i := range want {
		if reader.calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", reader.calls, want)
		}
	}
}

// TestGoalStorageFindGoalByNameDoesNotFallBackForAnUnknownSlug keeps the
// original lookup error and issues no second call when nothing slugs to the id.
func TestGoalStorageFindGoalByNameDoesNotFallBackForAnUnknownSlug(t *testing.T) {
	vaultPath := t.TempDir()
	goalsDir := "24 Goals"
	if err := os.MkdirAll(filepath.Join(vaultPath, goalsDir), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	reader := &recordingGoalPageReader{accept: "unreachable"}
	goalStorage := NewGoalStorage(reader, nil, vaultPath, goalsDir, "private-personal")

	if _, err := goalStorage.FindGoalByName(
		context.Background(), vaultPath, "no-such-goal",
	); err == nil {
		t.Fatal("want an error for an unknown slug")
	}
	if len(reader.calls) != 1 {
		t.Fatalf("calls = %v, want a single lookup and no fallback", reader.calls)
	}
}
