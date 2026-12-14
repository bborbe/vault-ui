// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultuiops

import (
	"context"
	"testing"

	libtime "github.com/bborbe/time"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// countingPageReader is a vaultapi.PageReader that counts every page read and
// serves one fixed task page. It stands in for vault-api's page endpoint, so a
// read that bypassed it would leave the counter at zero.
type countingPageReader struct {
	calls   int
	content string
}

// Page implements vaultapi.PageReader.
func (r *countingPageReader) Page(_ context.Context, _, _ string) (*vaultapi.Page, error) {
	r.calls++
	return &vaultapi.Page{
		Path:    "Tasks/Some Task.md",
		Name:    "Some Task",
		Content: r.content,
	}, nil
}

// recordingWriter is a vaultapi.Writer that records the calls it receives. It
// lets a test prove the write leg dispatched through vault-api rather than a
// disk write.
type recordingWriter struct {
	patches    int
	deletes    int
	dailyNotes int
	calls      []string
}

// PatchTask implements vaultapi.Writer.
func (w *recordingWriter) PatchTask(
	_ context.Context, _, _ string, _ map[string]any,
) error {
	w.patches++
	w.calls = append(w.calls, "PatchTask")
	return nil
}

// ApproveTask implements vaultapi.Writer.
func (w *recordingWriter) ApproveTask(_ context.Context, _, _, _ string) error {
	w.calls = append(w.calls, "ApproveTask")
	return nil
}

// DeleteTaskField implements vaultapi.Writer.
func (w *recordingWriter) DeleteTaskField(_ context.Context, _, _, _ string) error {
	w.deletes++
	w.calls = append(w.calls, "DeleteTaskField")
	return nil
}

// PatchGoal implements vaultapi.Writer.
func (w *recordingWriter) PatchGoal(
	_ context.Context, _, _ string, _ map[string]any,
) error {
	w.calls = append(w.calls, "PatchGoal")
	return nil
}

// ApproveGoal implements vaultapi.Writer.
func (w *recordingWriter) ApproveGoal(_ context.Context, _, _, _ string) error {
	w.calls = append(w.calls, "ApproveGoal")
	return nil
}

// DeleteGoalField implements vaultapi.Writer.
func (w *recordingWriter) DeleteGoalField(_ context.Context, _, _, _ string) error {
	w.calls = append(w.calls, "DeleteGoalField")
	return nil
}

// PatchTopic implements vaultapi.Writer.
func (w *recordingWriter) PatchTopic(
	_ context.Context, _, _ string, _ map[string]any,
) error {
	w.calls = append(w.calls, "PatchTopic")
	return nil
}

// ApproveTopic implements vaultapi.Writer.
func (w *recordingWriter) ApproveTopic(_ context.Context, _, _, _ string) error {
	w.calls = append(w.calls, "ApproveTopic")
	return nil
}

// DeleteTopicField implements vaultapi.Writer.
func (w *recordingWriter) DeleteTopicField(_ context.Context, _, _, _ string) error {
	w.calls = append(w.calls, "DeleteTopicField")
	return nil
}

// WriteDailyNote implements vaultapi.Writer.
func (w *recordingWriter) WriteDailyNote(
	_ context.Context, _, _, _, _ string, _ bool,
) (vaultapi.DailyNoteAction, error) {
	w.dailyNotes++
	w.calls = append(w.calls, "WriteDailyNote")
	return vaultapi.DailyNoteAppended, nil
}

// TestReadLegGoesThroughPageReader proves the spec's failure-mode boundary: the
// read a write operation needs to compute its diff goes through the vault-api
// page reader, not a local disk read, and the resulting write is dispatched to
// the vault-api writer.
func TestReadLegGoesThroughPageReader(t *testing.T) {
	ctx := context.Background()
	vaultDir := t.TempDir()

	reader := &countingPageReader{
		content: "---\nstatus: next\ndefer_date: 2020-01-01\n---\n# Some Task\n",
	}
	writer := &recordingWriter{}
	taskStore := vaultapi.NewTaskStorage(reader, nil, writer, vaultDir, "Tasks", "test")
	dailyStore := vaultapi.NewDailyNoteStorage(
		reader, writer, vaultDir, "Daily Notes", "test",
	)
	op := NewTaskDefer(taskStore, dailyStore, libtime.NewCurrentDateTime())

	result, err := op.Execute(ctx, vaultDir, "Some Task", "2999-12-31", "v")
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !result.Success {
		t.Fatalf("Execute returned Success=false: %q", result.Error)
	}

	t.Logf("page reader calls = %d", reader.calls)
	t.Logf("recorded writer calls = %v", writer.calls)

	if reader.calls < 1 {
		t.Fatalf("page reader calls = %d, want >= 1 (the diff read went through vault-api)", reader.calls)
	}
	if writer.patches+writer.deletes < 1 {
		t.Fatalf(
			"recorded writer calls = %v, want a PatchTask or DeleteTaskField",
			writer.calls,
		)
	}
}
