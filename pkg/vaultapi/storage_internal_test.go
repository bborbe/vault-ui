// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"slices"
	"testing"

	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/storage"
)

// stubTaskPage serves the one read WriteTask performs — the previous page — as a
// vault-api page. It leaves every other read to the interface.
type stubTaskPage struct {
	content string
}

func (s stubTaskPage) Page(context.Context, string, string) (*Page, error) {
	return &Page{Name: "Alpha", Path: "Tasks/Alpha.md", Content: s.content}, nil
}

// taskPage renders a task's frontmatter as the page content the reader returns.
func taskPage(t *testing.T, task *domain.Task) stubTaskPage {
	t.Helper()
	content, err := storage.SerializeFrontmatter(
		context.Background(), task.RawMap(), string(task.Content),
	)
	if err != nil {
		t.Fatalf("serialize task page: %v", err)
	}
	return stubTaskPage{content: content}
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
	store := NewTaskStorage(taskPage(t, previous), nil, writer, "/vault", "Tasks", "private-trading")

	if err := store.WriteTask(context.Background(), flagged); err != nil {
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
	store := NewTaskStorage(taskPage(t, previous), nil, writer, "/vault", "Tasks", "private-personal")

	if err := store.WriteTask(context.Background(), cleared); err != nil {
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
