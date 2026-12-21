// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/bborbe/vault-cli/pkg/storage"

	"github.com/bborbe/vault-ui/pkg/entitywrite"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// recordWriter is the vault-api Writer double these specs assert on. Every call
// is recorded and nothing is applied, so a spec reads the call the adapter made
// rather than the file it would have written.
type recordWriter struct {
	approveTask  []string
	approveGoal  []string
	approveTopic []string
	patchTask    []map[string]any
	patchGoal    []map[string]any
	patchTopic   []map[string]any
	deletedGoal  []string
	deletedTopic []string
}

// WriteDailyNote satisfies vaultapi.Writer; these specs never drive a daily-note
// write, so it reports the route's no-op action.
func (w *recordWriter) WriteDailyNote(
	_ context.Context, _, _, _, _ string, _ bool,
) (vaultapi.DailyNoteAction, error) {
	return vaultapi.DailyNoteUnchanged, nil
}

func (w *recordWriter) PatchTask(_ context.Context, _, _ string, f map[string]any) error {
	w.patchTask = append(w.patchTask, f)
	return nil
}
func (w *recordWriter) ApproveTask(_ context.Context, _, _, by string) error {
	w.approveTask = append(w.approveTask, by)
	return nil
}
func (w *recordWriter) DeleteTaskField(_ context.Context, _, _, _ string) error { return nil }
func (w *recordWriter) PatchGoal(_ context.Context, _, _ string, f map[string]any) error {
	w.patchGoal = append(w.patchGoal, f)
	return nil
}
func (w *recordWriter) ApproveGoal(_ context.Context, _, _, by string) error {
	w.approveGoal = append(w.approveGoal, by)
	return nil
}
func (w *recordWriter) DeleteGoalField(_ context.Context, _, _, key string) error {
	w.deletedGoal = append(w.deletedGoal, key)
	return nil
}
func (w *recordWriter) PatchTopic(_ context.Context, _, _ string, f map[string]any) error {
	w.patchTopic = append(w.patchTopic, f)
	return nil
}
func (w *recordWriter) ApproveTopic(_ context.Context, _, _, by string) error {
	w.approveTopic = append(w.approveTopic, by)
	return nil
}
func (w *recordWriter) DeleteTopicField(_ context.Context, _, _, key string) error {
	w.deletedTopic = append(w.deletedTopic, key)
	return nil
}

// adapterVault writes the fixture pages and returns the config the storages are
// built from.
func adapterVault(t *testing.T, files map[string]string) *config.Vault {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"Tasks", "Goals", "Topics"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return &config.Vault{
		Path: dir, Name: "test", TasksDir: "Tasks", GoalsDir: "Goals", TopicsDir: "Topics",
	}
}

func adapterStorages(vault *config.Vault) (storage.TaskStorage, storage.GoalStorage, storage.TopicStorage) {
	cfg := storage.NewConfigFromVault(vault)
	return storage.NewTaskStorage(cfg), storage.NewGoalStorage(cfg), storage.NewTopicStorage(cfg)
}

// adapterPageReader serves vault-api Page reads from the fixture vault's files,
// so the storage wrapper's previous-page read keeps its disk behaviour.
type adapterPageReader struct{ root string }

func (r adapterPageReader) Page(_ context.Context, _, pagePath string) (*vaultapi.Page, error) {
	data, err := os.ReadFile(filepath.Join(r.root, pagePath))
	if err != nil {
		return nil, vaultapi.NotFoundError{Message: err.Error()}
	}
	return &vaultapi.Page{
		Path:    pagePath,
		Name:    strings.TrimSuffix(filepath.Base(pagePath), ".md"),
		Content: string(data),
	}, nil
}

// Document serves the typed entity document read from the fixture vault's
// files, splitting each page into its parsed frontmatter and its content.
func (r adapterPageReader) Document(
	ctx context.Context, _ string, _ vaultapi.DocumentKind, id string,
) (*vaultapi.EntityDocument, error) {
	matches, _ := filepath.Glob(filepath.Join(r.root, "*", "*.md"))
	for _, match := range matches {
		base := strings.TrimSuffix(filepath.Base(match), ".md")
		if base != id && vaultapi.Slugify(base) != id {
			continue
		}
		raw, err := os.ReadFile(match)
		if err != nil {
			return nil, vaultapi.NotFoundError{Message: err.Error()}
		}
		frontmatter, parseErr := storage.ParseFrontmatterMap(ctx, raw)
		if parseErr != nil {
			return nil, parseErr
		}
		return &vaultapi.EntityDocument{
			Title:       base,
			Frontmatter: frontmatter,
			Body:        testDocumentBody(raw),
		}, nil
	}
	return nil, vaultapi.NotFoundError{Message: "document not found: " + id}
}

const inboxTask = "---\nstatus: next\nphase: todo\npage_type: task\ntask_identifier: inbox\n---\n# Inbox\n"

// TestApproveSendsApproverAndOwner pins the approve class: vault-api records the
// caller's approver, and the owner resolved by precedence is patched afterwards
// because vault-api's route writes only the approver when the row is unowned.
func TestApproveSendsApproverAndOwner(t *testing.T) {
	vault := adapterVault(t, map[string]string{"Tasks/Inbox.md": inboxTask})
	tasks, _, _ := adapterStorages(vault)
	w := &recordWriter{}
	adapter := &taskApproveAdapter{store: tasks, writer: w, vault: "test"}

	if _, err := adapter.Execute(
		context.Background(), vault.Path, "Inbox", "test", "operator", "", "bborbe",
	); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if len(w.approveTask) != 1 || w.approveTask[0] != "operator" {
		t.Fatalf("want ApproveTask with the approver, got %v", w.approveTask)
	}
	if len(w.patchTask) != 1 || w.patchTask[0]["assignee"] != "bborbe" {
		t.Fatalf("want the resolved owner patched, got %v", w.patchTask)
	}
}

// TestApproveRefusesUnownedTask proves the refusal runs before any write: no
// ApproveTask is recorded.
func TestApproveRefusesUnownedTask(t *testing.T) {
	vault := adapterVault(t, map[string]string{"Tasks/Inbox.md": inboxTask})
	tasks, _, _ := adapterStorages(vault)
	w := &recordWriter{}
	adapter := &taskApproveAdapter{store: tasks, writer: w, vault: "test"}

	if _, err := adapter.Execute(
		context.Background(), vault.Path, "Inbox", "test", "operator", "", "",
	); err == nil {
		t.Fatal("want a refusal for an unowned task")
	}
	if len(w.approveTask) != 0 || len(w.patchTask) != 0 {
		t.Fatalf("want no write, got approve=%v patch=%v", w.approveTask, w.patchTask)
	}
}

// TestApproveKeepsAnExistingOwner proves an existing assignee is preserved: no
// owner patch is made.
func TestApproveKeepsAnExistingOwner(t *testing.T) {
	vault := adapterVault(t, map[string]string{
		"Tasks/Inbox.md": "---\nstatus: next\nphase: todo\nassignee: alice\ntask_identifier: inbox\n---\n# Inbox\n",
	})
	tasks, _, _ := adapterStorages(vault)
	w := &recordWriter{}
	adapter := &taskApproveAdapter{store: tasks, writer: w, vault: "test"}

	if _, err := adapter.Execute(
		context.Background(), vault.Path, "Inbox", "test", "operator", "", "bborbe",
	); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if len(w.patchTask) != 0 {
		t.Fatalf("want no owner patch, got %v", w.patchTask)
	}
}

const activeGoal = "---\nstatus: active\nphase: executing\npage_type: goal\ngoal_identifier: goal-a\n---\n# Goal A\n"

// TestGoalAndTopicApproveTakeNoOwner proves the entity approve verbs record the
// approver and write no owner.
func TestGoalAndTopicApproveTakeNoOwner(t *testing.T) {
	vault := adapterVault(t, map[string]string{
		"Goals/Goal A.md":   activeGoal,
		"Topics/Topic A.md": "---\nstatus: active\nphase: executing\npage_type: topic\ntopic_identifier: topic-a\n---\n# Topic A\n",
	})
	_, goals, topics := adapterStorages(vault)
	w := &recordWriter{}

	goalAdapter := &goalApproveAdapter{store: goals, writer: w, vault: "test"}
	if _, err := goalAdapter.Execute(context.Background(), vault.Path, "Goal A", "test", "operator"); err != nil {
		t.Fatalf("approve goal: %v", err)
	}
	topicAdapter := &topicApproveAdapter{store: topics, writer: w, vault: "test"}
	if _, err := topicAdapter.Execute(context.Background(), vault.Path, "Topic A", "test", "operator"); err != nil {
		t.Fatalf("approve topic: %v", err)
	}
	if len(w.approveGoal) != 1 || w.approveGoal[0] != "operator" {
		t.Fatalf("want ApproveGoal with the approver, got %v", w.approveGoal)
	}
	if len(w.approveTopic) != 1 || w.approveTopic[0] != "operator" {
		t.Fatalf("want ApproveTopic with the approver, got %v", w.approveTopic)
	}
	if len(w.patchGoal) != 0 || len(w.patchTopic) != 0 {
		t.Fatalf("want no owner write, got goal=%v topic=%v", w.patchGoal, w.patchTopic)
	}
}

// TestGoalSetCloseOutDeliversTheKeys proves a terminal goal set delivers the
// close-out fields and the terminal phase in one patch.
func TestGoalSetCloseOutDeliversTheKeys(t *testing.T) {
	vault := adapterVault(t, map[string]string{"Goals/Goal A.md": activeGoal})
	_, goals, _ := adapterStorages(vault)
	w := &recordWriter{}
	op := NewGoalSetForTest(goals, w, vault)

	if err := op.Execute(
		context.Background(), vault.Path, "Goal A", "status", "aborted", "no longer needed", "next-goal", "",
	); err != nil {
		t.Fatalf("goal set: %v", err)
	}
	if len(w.patchGoal) != 1 {
		t.Fatalf("want one goal patch, got %v", w.patchGoal)
	}
	fields := w.patchGoal[0]
	if fields["aborted_reason"] != "no longer needed" {
		t.Fatalf("want aborted_reason, got %v", fields)
	}
	if fields["gate_successor"] != "next-goal" {
		t.Fatalf("want gate_successor, got %v", fields)
	}
	if fields["phase"] != "done" {
		t.Fatalf("want terminal phase, got %v", fields)
	}
}

// TestTopicSetTerminalDeliversNoCloseOutKeys proves topics have no close-out
// path: only the caller's field is delivered.
func TestTopicSetTerminalDeliversNoCloseOutKeys(t *testing.T) {
	vault := adapterVault(t, map[string]string{
		"Topics/Topic A.md": "---\nstatus: active\nphase: executing\npage_type: topic\n---\n# Topic A\n",
	})
	_, _, topics := adapterStorages(vault)
	w := &recordWriter{}
	op := NewTopicSetForTest(topics, w, vault)

	if err := op.Execute(
		context.Background(), vault.Path, "Topic A", "status", "completed", "reason", "successor", "",
	); err != nil {
		t.Fatalf("topic set: %v", err)
	}
	if len(w.patchTopic) != 1 {
		t.Fatalf("want one topic patch, got %v", w.patchTopic)
	}
	fields := w.patchTopic[0]
	if _, present := fields["aborted_reason"]; present {
		t.Fatalf("topics have no close-out path, got %v", fields)
	}
	if _, present := fields["gate_successor"]; present {
		t.Fatalf("topics have no close-out path, got %v", fields)
	}
	if fields["status"] != "completed" {
		t.Fatalf("want the caller's status, got %v", fields)
	}
}

// TestGoalSetSessionDisplacementAppends proves a claude_session_id write records
// the displaced owner on the same patch.
func TestGoalSetSessionDisplacementAppends(t *testing.T) {
	vault := adapterVault(t, map[string]string{
		"Goals/Goal A.md": "---\nstatus: active\nphase: executing\npage_type: goal\nclaude_session_id: 11111111-1111-1111-1111-111111111111\n---\n# Goal A\n",
	})
	_, goals, _ := adapterStorages(vault)
	w := &recordWriter{}
	op := NewGoalSetForTest(goals, w, vault)

	if err := op.Execute(
		context.Background(), vault.Path, "Goal A", "claude_session_id",
		"22222222-2222-2222-2222-222222222222", "", "", "",
	); err != nil {
		t.Fatalf("goal set: %v", err)
	}
	if len(w.patchGoal) != 1 {
		t.Fatalf("want one goal patch, got %v", w.patchGoal)
	}
	if _, present := w.patchGoal[0]["metrics_sessions"]; !present {
		t.Fatalf("want the displaced owner appended, got %v", w.patchGoal[0])
	}
}

// TestGoalFlagWriteSendsOnlyTheFlag proves the provenance keys never reach the
// wire: vault-api writes them itself and refuses them as named fields.
func TestGoalFlagWriteSendsOnlyTheFlag(t *testing.T) {
	vault := adapterVault(t, map[string]string{"Goals/Goal A.md": activeGoal})
	_, goals, _ := adapterStorages(vault)
	w := &recordWriter{}
	op := NewGoalSetForTest(goals, w, vault)

	if err := op.Execute(
		context.Background(), vault.Path, "Goal A", "flag", "true", "", "", "operator",
	); err != nil {
		t.Fatalf("goal set: %v", err)
	}
	if len(w.patchGoal) != 1 {
		t.Fatalf("want one goal patch, got %v", w.patchGoal)
	}
	fields := w.patchGoal[0]
	if fields["flag"] != true {
		t.Fatalf("want the flag, got %v", fields)
	}
	if _, present := fields["flag_set_by"]; present {
		t.Fatalf("provenance must not be sent, got %v", fields)
	}
	if _, present := fields["flag_set_at"]; present {
		t.Fatalf("provenance must not be sent, got %v", fields)
	}
}

// TestSetRefusalsWriteNothing pins the three refusals: each returns an error and
// the writer records no call.
func TestSetRefusalsWriteNothing(t *testing.T) {
	vault := adapterVault(t, map[string]string{
		"Goals/Goal A.md":     activeGoal,
		"Goals/Inbox Goal.md": "---\nstatus: next\nphase: todo\npage_type: goal\n---\n# Inbox Goal\n",
	})
	_, goals, _ := adapterStorages(vault)

	cases := []struct {
		name  string
		goal  string
		key   string
		value string
	}{
		{name: "blocked_by set", goal: "Goal A", key: "blocked_by", value: "[[Other]]"},
		{name: "direct provenance write", goal: "Goal A", key: "flag_set_by", value: "operator"},
		{name: "todo to planning", goal: "Inbox Goal", key: "phase", value: "planning"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := &recordWriter{}
			op := NewGoalSetForTest(goals, w, vault)
			if err := op.Execute(
				context.Background(), vault.Path, tc.goal, tc.key, tc.value, "", "", "",
			); err == nil {
				t.Fatalf("want a refusal for %s", tc.name)
			}
			if len(w.patchGoal) != 0 {
				t.Fatalf("want no write on a refusal, got %v", w.patchGoal)
			}
		})
	}
}

// TestClearDeliversTheKey proves goal and topic clear reach the field delete with
// the caller's key.
func TestClearDeliversTheKey(t *testing.T) {
	vault := adapterVault(t, map[string]string{
		"Goals/Goal A.md":   "---\nstatus: active\nphase: executing\npage_type: goal\nassignee: alice\n---\n# Goal A\n",
		"Topics/Topic A.md": "---\nstatus: active\nphase: executing\npage_type: topic\nassignee: alice\n---\n# Topic A\n",
	})
	_, goals, topics := adapterStorages(vault)
	w := &recordWriter{}

	if err := NewGoalClearForTest(goals, w, vault).Execute(
		context.Background(), vault.Path, "Goal A", "assignee",
	); err != nil {
		t.Fatalf("goal clear: %v", err)
	}
	if len(w.deletedGoal) != 1 || w.deletedGoal[0] != "assignee" {
		t.Fatalf("want the goal key delete, got %v", w.deletedGoal)
	}
	if err := NewTopicClearForTest(topics, w, vault).Execute(
		context.Background(), vault.Path, "Topic A", "assignee",
	); err != nil {
		t.Fatalf("topic clear: %v", err)
	}
	if len(w.deletedTopic) != 1 || w.deletedTopic[0] != "assignee" {
		t.Fatalf("want the topic key delete, got %v", w.deletedTopic)
	}
}

// The set/clear operations live in pkg/entitywrite and write through the
// vault-api storage wrapper, so these helpers hand them a wrapper over the
// double — that is the seam whose call record a spec asserts on.
func NewGoalSetForTest(
	_ storage.GoalStorage, w vaultapi.Writer, vault *config.Vault,
) ops.EntitySetOperation {
	return entitywrite.NewGoalSet(
		vaultapi.NewGoalStorage(
			adapterPageReader{vault.Path}, nil, w, vault.Path, vault.GetGoalsDir(), "test",
		),
		libtime.NewCurrentDateTime(),
	)
}

func NewTopicSetForTest(
	_ storage.TopicStorage, w vaultapi.Writer, vault *config.Vault,
) ops.EntitySetOperation {
	return entitywrite.NewTopicSet(
		vaultapi.NewTopicStorage(
			adapterPageReader{vault.Path}, nil, w, vault.Path, vault.GetTopicsDir(), "test",
		),
		libtime.NewCurrentDateTime(),
	)
}

func NewGoalClearForTest(
	_ storage.GoalStorage, w vaultapi.Writer, vault *config.Vault,
) ops.EntityClearOperation {
	return entitywrite.NewGoalClear(
		vaultapi.NewGoalStorage(
			adapterPageReader{vault.Path}, nil, w, vault.Path, vault.GetGoalsDir(), "test",
		),
	)
}

func NewTopicClearForTest(
	_ storage.TopicStorage, w vaultapi.Writer, vault *config.Vault,
) ops.EntityClearOperation {
	return entitywrite.NewTopicClear(
		vaultapi.NewTopicStorage(
			adapterPageReader{vault.Path}, nil, w, vault.Path, vault.GetTopicsDir(), "test",
		),
	)
}

// testDocumentBody returns the markdown body after a page's frontmatter block,
// matching the body-only document vault-api's content endpoints serve.
func testDocumentBody(raw []byte) string {
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.HasPrefix(content, "---\n") {
		return content
	}
	rest := strings.TrimPrefix(content, "---\n")
	if end := strings.Index(rest, "\n---\n"); end >= 0 {
		return rest[end+len("\n---\n"):]
	}
	return ""
}
