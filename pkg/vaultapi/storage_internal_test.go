// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"slices"
	"testing"

	"github.com/bborbe/vault/pkg/domain"
)

// mapDocumentReader serves canned entity documents by document id, returning a
// NotFoundError on a miss so the list tests exercise the skip path.
type mapDocumentReader struct {
	docs map[string]*EntityDocument
}

func (r mapDocumentReader) Document(
	_ context.Context, _ string, _ DocumentKind, id string,
) (*EntityDocument, error) {
	doc, ok := r.docs[id]
	if !ok {
		return nil, NotFoundError{Message: "document not found: " + id}
	}
	return doc, nil
}

var _ DocumentReader = mapDocumentReader{}

// TestListTasksReadsSourceRowsThroughThePageReader proves ListTasks builds each
// task from a source row read through the document reader, so the full
// frontmatter — including goal_close_exempt — reaches the goal-complete closure
// gate.
func TestListTasksReadsSourceRowsThroughThePageReader(t *testing.T) {
	reader := mapDocumentReader{docs: map[string]*EntityDocument{
		"Alpha": {Title: "Alpha", Frontmatter: map[string]any{
			"status": "next", "goal_close_exempt": true,
		}, Body: "\n# Alpha\n"},
		"Beta": {Title: "Beta", Frontmatter: map[string]any{"status": "next"}, Body: "\n# Beta\n"},
	}}
	source := NewSourceFromData([]Task{
		{Vault: "private-personal", Title: "Alpha", Path: "Tasks/Alpha.md"},
		{Vault: "private-personal", Title: "Beta", Path: "Tasks/Beta.md"},
	}, nil, nil, nil)
	store := NewTaskStorage(reader, source, nil, "/vault", "Tasks", "private-personal")

	tasks, err := store.ListTasks(context.Background(), "/vault")
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("want 2 tasks, got %d", len(tasks))
	}
	byName := map[string]*domain.Task{}
	for _, task := range tasks {
		byName[task.Name] = task
	}
	alpha, ok := byName["Alpha"]
	if !ok {
		t.Fatalf("want Alpha in %v", byName)
	}
	if exempt, _ := alpha.RawMap()["goal_close_exempt"].(bool); !exempt {
		t.Fatalf("want goal_close_exempt true, got %v", alpha.RawMap()["goal_close_exempt"])
	}
	if alpha.FilePath != "/vault/Tasks/Alpha.md" {
		t.Fatalf("want the absolute file path, got %q", alpha.FilePath)
	}
}

// TestListTasksTolerantNamesSkippedRows proves a row whose page cannot be read
// is skipped and named, while the readable rows still come back.
func TestListTasksTolerantNamesSkippedRows(t *testing.T) {
	reader := mapDocumentReader{docs: map[string]*EntityDocument{
		"Alpha": {Title: "Alpha", Frontmatter: map[string]any{"status": "next"}, Body: "\n# Alpha\n"},
	}}
	source := NewSourceFromData([]Task{
		{Vault: "private-personal", Title: "Alpha", Path: "Tasks/Alpha.md"},
		{Vault: "private-personal", Title: "Missing", Path: "Tasks/Missing.md"},
	}, nil, nil, nil)
	store := NewTaskStorage(reader, source, nil, "/vault", "Tasks", "private-personal")

	tasks, skipped, err := store.ListTasksTolerant(context.Background(), "/vault")
	if err != nil {
		t.Fatalf("list tasks tolerant: %v", err)
	}
	if len(tasks) != 1 || tasks[0].Name != "Alpha" {
		t.Fatalf("want the readable task alone, got %v", tasks)
	}
	if !slices.Equal(skipped, []string{"Missing"}) {
		t.Fatalf("want the skipped name, got %v", skipped)
	}
}

// TestListTasksWithNilSourceReturnsEmpty proves a wrapper built without a source
// serves no tasks rather than panicking.
func TestListTasksWithNilSourceReturnsEmpty(t *testing.T) {
	store := NewTaskStorage(mapDocumentReader{}, nil, nil, "/vault", "Tasks", "private-personal")

	tasks, err := store.ListTasks(context.Background(), "/vault")
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("want no tasks, got %d", len(tasks))
	}
}

// stubTaskDocument serves the one document read WriteTask performs — the
// previous task — as a vault-api document. It leaves every other read to the
// interface.
type stubTaskDocument struct {
	doc *EntityDocument
}

func (s stubTaskDocument) Document(
	context.Context, string, DocumentKind, string,
) (*EntityDocument, error) {
	return s.doc, nil
}

// taskDocument renders a task's frontmatter map and body as the document the
// reader returns.
func taskDocument(t *testing.T, task *domain.Task) stubTaskDocument {
	t.Helper()
	return stubTaskDocument{doc: &EntityDocument{
		Title:       task.Name,
		Frontmatter: task.RawMap(),
		Body:        string(task.Content),
	}}
}

// recordingWriter captures the clear sequence WriteTask emits. The embedded
// interface is nil; every method WriteTask can reach is overridden.
type recordingWriter struct {
	Writer
	deletes []string
	patches []map[string]any
	vaults  []string
}

func (w *recordingWriter) DeleteTaskField(_ context.Context, _, _, key string) error {
	w.deletes = append(w.deletes, key)
	return nil
}

func (w *recordingWriter) PatchTask(_ context.Context, vault, _ string, fields map[string]any) error {
	w.vaults = append(w.vaults, vault)
	w.patches = append(w.patches, fields)
	return nil
}

// TestWriteTaskNamesTheStorageVault pins that a write carries the vault the
// storage was built for. Without it the id resolves in vault-api's primary vault
// only, so a board write to any other vault answers 404 and cannot land.
func TestWriteTaskNamesTheStorageVault(t *testing.T) {
	previous := domain.NewTask(
		map[string]any{"task_identifier": "alpha", "status": "completed"},
		domain.FileMetadata{Name: "Alpha"},
		domain.Content(""),
	)
	flagged := domain.NewTask(
		map[string]any{"task_identifier": "alpha", "status": "completed", "flag": true},
		domain.FileMetadata{Name: "Alpha"},
		domain.Content(""),
	)

	writer := &recordingWriter{}
	store := NewTaskStorage(taskDocument(t, previous), nil, writer, "/vault", "Tasks", "private-trading")

	if err := store.WriteTask(context.Background(), "/vault", flagged); err != nil {
		t.Fatalf("write task: %v", err)
	}
	if !slices.Equal(writer.vaults, []string{"private-trading"}) {
		t.Fatalf("want the storage's vault on the write, got %v", writer.vaults)
	}
	if len(writer.patches) != 1 || writer.patches[0]["flag"] != true {
		t.Fatalf("want the flag write, got %v", writer.patches)
	}
}

// TestWriteTaskDoesNotDeleteProvenanceAfterFlagClear pins the board's unflag
// sequence. vault-cli's ClearFlag removes flag, flag_set_by and flag_set_at from
// the page, and changedFields reports all three as cleared. vault-api's DELETE of
// `flag` already removes the provenance in that same write, and the guard that
// admits a provenance clear re-reads the vault working tree — which still carries
// `flag: true` until git-ai-sync pulls the git-rest commit. Sending the two
// provenance DELETEs back-to-back therefore reads a stale truthy flag and is
// refused 400 field_not_clearable, so the unflag fails even though the remote
// flag is gone. Only the `flag` clear may be sent.
func TestWriteTaskDoesNotDeleteProvenanceAfterFlagClear(t *testing.T) {
	previous := domain.NewTask(
		map[string]any{
			"task_identifier": "alpha",
			"status":          "completed",
			"flag":            true,
			"flag_set_by":     "operator",
			"flag_set_at":     "2026-12-06T16:14:41Z",
		},
		domain.FileMetadata{Name: "Alpha"},
		domain.Content(""),
	)
	cleared := domain.NewTask(
		map[string]any{
			"task_identifier": "alpha",
			"status":          "completed",
		},
		domain.FileMetadata{Name: "Alpha"},
		domain.Content(""),
	)

	writer := &recordingWriter{}
	store := NewTaskStorage(taskDocument(t, previous), nil, writer, "/vault", "Tasks", "private-personal")

	if err := store.WriteTask(context.Background(), "/vault", cleared); err != nil {
		t.Fatalf("write task: %v", err)
	}

	if !slices.Equal(writer.deletes, []string{"flag"}) {
		t.Fatalf("want the flag clear alone, got deletes %v", writer.deletes)
	}
}

// TestDropCascadedFlagProvenanceKeepsAnUnrelatedClear proves the filter is scoped
// to the cascade: a provenance key cleared without clearing the flag is still
// sent, so the fix does not silently drop a legitimate clear.
func TestDropCascadedFlagProvenanceKeepsAnUnrelatedClear(t *testing.T) {
	cases := []struct {
		name    string
		cleared []string
		want    []string
	}{
		{
			name:    "flag clear drops both provenance keys",
			cleared: []string{"flag", "flag_set_at", "flag_set_by"},
			want:    []string{"flag"},
		},
		{
			name:    "provenance clear without a flag clear is kept",
			cleared: []string{"flag_set_at"},
			want:    []string{"flag_set_at"},
		},
		{
			name:    "an unrelated clear is untouched",
			cleared: []string{"claude_session_id", "running"},
			want:    []string{"claude_session_id", "running"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := dropCascadedFlagProvenance(tc.cleared); !slices.Equal(got, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, got)
			}
		})
	}
}
