// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/storage"
)

// recordingGoalStorage answers only for the name it is told to accept and
// records every lookup it receives. A double that succeeds for any input would
// let the slug fallback pass without ever being exercised.
type recordingGoalStorage struct {
	accept string
	calls  []string
}

func (r *recordingGoalStorage) WriteGoal(ctx context.Context, goal *domain.Goal) error {
	return errors.New("not used by this test")
}

func (r *recordingGoalStorage) FindGoalByName(
	ctx context.Context, vaultPath string, name string,
) (*domain.Goal, error) {
	r.calls = append(r.calls, name)
	if name != r.accept {
		return nil, errors.New("goal not found: " + name)
	}
	return domain.NewGoal(map[string]any{"page_type": "goal"}, domain.FileMetadata{}, ""), nil
}

var _ storage.GoalStorage = &recordingGoalStorage{}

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

	disk := &recordingGoalStorage{accept: "A Flag Starts the Work It Names"}
	goalStorage := NewGoalStorage(disk, nil, vaultPath, goalsDir, "private-personal")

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
	if len(disk.calls) != len(want) {
		t.Fatalf("calls = %v, want %v", disk.calls, want)
	}
	for i := range want {
		if disk.calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", disk.calls, want)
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

	disk := &recordingGoalStorage{accept: "unreachable"}
	goalStorage := NewGoalStorage(disk, nil, vaultPath, goalsDir, "private-personal")

	if _, err := goalStorage.FindGoalByName(
		context.Background(), vaultPath, "no-such-goal",
	); err == nil {
		t.Fatal("want an error for an unknown slug")
	}
	if len(disk.calls) != 1 {
		t.Fatalf("calls = %v, want a single lookup and no fallback", disk.calls)
	}
}
