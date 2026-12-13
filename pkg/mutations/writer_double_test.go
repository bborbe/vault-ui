// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/storage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// recordingWriter is the vault-api writer double this suite asserts on.
//
// A board write reaches this double and stops here. It applies the change to
// the temp vault through vault-cli's own storage, so the operations' next read
// — their diff against the previous page — sees what the write produced, and it
// mirrors the rendered page into its own cache. That cache is the only state a
// spec asserts on: a write that never reaches the writer cannot change it, and a
// write that only touches the vault's file cannot pass as one that went through
// vault-api. The two stores are deliberately separate, because the board's write
// lands on the remote while the local working tree is a second writer.
type recordingWriter struct {
	dir    string
	tasks  storage.TaskStorage
	goals  storage.GoalStorage
	topics storage.TopicStorage

	mu    sync.Mutex
	cache map[string]string
	calls []writerCall
	fail  error
	// failOnField refuses a patch that names one specific frontmatter key while
	// letting every other write through, so a spec can force the LAST write of a
	// multi-write mutation to fail and observe what the earlier writes left
	// behind. FailWith (above) refuses everything, which cannot reproduce a
	// half-apply: the first write fails and nothing is applied.
	failOnField map[string]error
}

// writerCall is one write the board sent, whether or not it was applied.
type writerCall struct {
	Kind    string
	Op      string
	ID      string
	Fields  map[string]any
	Cleared string
}

func newRecordingWriter(vault vaultconfig.Vault) *recordingWriter {
	storageConfig := &storage.Config{
		TasksDir:  vault.TasksFolder,
		GoalsDir:  vault.GoalsFolder,
		TopicsDir: vault.TopicsFolder,
	}
	return &recordingWriter{
		dir:         vault.Path,
		tasks:       storage.NewTaskStorage(storageConfig),
		goals:       storage.NewGoalStorage(storageConfig),
		topics:      storage.NewTopicStorage(storageConfig),
		cache:       map[string]string{},
		failOnField: map[string]error{},
	}
}

// FailOnField makes every following patch that names key fail with err and
// change nothing, while every other write still applies. Use it to reproduce a
// multi-write mutation whose LAST write is refused: FailWith would refuse the
// first write and hide the half-apply the ordering is meant to prevent.
func (w *recordingWriter) FailOnField(key string, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.failOnField[key] = err
}

// FailWith makes every following write fail with err and change nothing. A
// vaultapi.WriteError models a transport or config refusal (502 git_rest_failed,
// 401 unauthorized); a plain error models a storage failure.
func (w *recordingWriter) FailWith(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fail = err
}

// Calls returns the writes the board sent, applied or refused.
func (w *recordingWriter) Calls() []writerCall {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]writerCall, len(w.calls))
	copy(out, w.calls)
	return out
}

// Content returns the page as the writer last rendered it, or, before any write
// to it, as the vault holds it. This is the read the specs assert on.
func (w *recordingWriter) Content(kind, name string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	key := kind + "/" + name
	if content, ok := w.cache[key]; ok {
		return content
	}
	content := w.readDisk(context.Background(), kind, name)
	w.cache[key] = content
	return content
}

// SyncFromLocal models the local working tree winning: git-ai-sync pushes the
// local copy and the remote now holds whatever that copy said. A board write on
// a file whose local copy disagrees is not durable past this point.
func (w *recordingWriter) SyncFromLocal(kind, name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cache[kind+"/"+name] = w.readDisk(context.Background(), kind, name)
}

// WriteDailyNote satisfies vaultapi.Writer. This suite drives the board's
// task/goal/topic writes; a daily-note write is recorded as a no-op so a spec
// that reaches one still observes the call count without inventing a splice the
// route owns.
func (w *recordingWriter) WriteDailyNote(
	_ context.Context, _, _, _, _ string, _ bool,
) (vaultapi.DailyNoteAction, error) {
	return vaultapi.DailyNoteUnchanged, nil
}

func (w *recordingWriter) PatchTask(ctx context.Context, vault, id string, fields map[string]any) error {
	return w.patch(ctx, "task", id, fields)
}

func (w *recordingWriter) ApproveTask(ctx context.Context, vault, id, approvedBy string) error {
	return w.approve(ctx, "task", id, approvedBy)
}

func (w *recordingWriter) DeleteTaskField(ctx context.Context, vault, id, key string) error {
	return w.deleteField(ctx, "task", id, key)
}

func (w *recordingWriter) PatchGoal(ctx context.Context, vault, id string, fields map[string]any) error {
	return w.patch(ctx, "goal", id, fields)
}

func (w *recordingWriter) ApproveGoal(ctx context.Context, vault, id, approvedBy string) error {
	return w.approve(ctx, "goal", id, approvedBy)
}

func (w *recordingWriter) DeleteGoalField(ctx context.Context, vault, id, key string) error {
	return w.deleteField(ctx, "goal", id, key)
}

func (w *recordingWriter) PatchTopic(ctx context.Context, vault, id string, fields map[string]any) error {
	return w.patch(ctx, "topic", id, fields)
}

func (w *recordingWriter) ApproveTopic(ctx context.Context, vault, id, approvedBy string) error {
	return w.approve(ctx, "topic", id, approvedBy)
}

func (w *recordingWriter) DeleteTopicField(ctx context.Context, vault, id, key string) error {
	return w.deleteField(ctx, "topic", id, key)
}

func (w *recordingWriter) patch(ctx context.Context, kind, id string, fields map[string]any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, writerCall{Kind: kind, Op: "patch", ID: id, Fields: copyFields(fields)})
	if w.fail != nil {
		return w.fail
	}
	for key, ferr := range w.failOnField {
		if _, ok := fields[key]; ok {
			return ferr
		}
	}
	return w.apply(ctx, kind, id, fields, nil)
}

func (w *recordingWriter) approve(ctx context.Context, kind, id, approvedBy string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, writerCall{Kind: kind, Op: "approve", ID: id})
	if w.fail != nil {
		return w.fail
	}
	// vault-api's approve writes the record, the phase and — only when it is
	// missing — the owner. It never touches status: the board's todo/backlog →
	// next promotion is a separate FrontmatterSet write.
	switch kind {
	case "task":
		task, err := w.findTask(ctx, id)
		if err != nil {
			return err
		}
		applyApproval(task, task.RawMap(), approvedBy)
		return w.storeTask(ctx, task)
	case "goal":
		goal, err := w.goals.FindGoalByName(ctx, w.dir, id)
		if err != nil {
			return err
		}
		applyApproval(goal, goal.RawMap(), approvedBy)
		return w.store(ctx, kind, goal.Name, goal.RawMap(), string(goal.Content), func() error {
			return w.goals.WriteGoal(ctx, goal)
		})
	case "topic":
		topic, err := w.topics.FindTopicByName(ctx, w.dir, id)
		if err != nil {
			return err
		}
		applyApproval(topic, topic.RawMap(), approvedBy)
		return w.store(ctx, kind, topic.Name, topic.RawMap(), string(topic.Content), func() error {
			return w.topics.WriteTopic(ctx, topic)
		})
	}
	return errors.New("unknown kind: " + kind)
}

func (w *recordingWriter) deleteField(ctx context.Context, kind, id, key string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, writerCall{Kind: kind, Op: "delete", ID: id, Cleared: key})
	if w.fail != nil {
		return w.fail
	}
	return w.apply(ctx, kind, id, nil, []string{key})
}

// apply mutates the page the write named and mirrors the result into the cache.
// Callers hold w.mu.
func (w *recordingWriter) apply(
	ctx context.Context, kind, id string, fields map[string]any, cleared []string,
) error {
	switch kind {
	case "task":
		task, err := w.findTask(ctx, id)
		if err != nil {
			return err
		}
		applyTaskFields(task, fields, cleared)
		return w.storeTask(ctx, task)
	case "goal":
		goal, err := w.goals.FindGoalByName(ctx, w.dir, id)
		if err != nil {
			return err
		}
		applyFields(goal, fields, cleared)
		return w.store(ctx, kind, goal.Name, goal.RawMap(), string(goal.Content), func() error {
			return w.goals.WriteGoal(ctx, goal)
		})
	case "topic":
		topic, err := w.topics.FindTopicByName(ctx, w.dir, id)
		if err != nil {
			return err
		}
		applyFields(topic, fields, cleared)
		return w.store(ctx, kind, topic.Name, topic.RawMap(), string(topic.Content), func() error {
			return w.topics.WriteTopic(ctx, topic)
		})
	}
	return errors.New("unknown kind: " + kind)
}

// storeTask writes the task to the vault and caches what vault-cli rendered.
// A task write mints a task_identifier, so the cache is rendered after the
// write rather than before it.
func (w *recordingWriter) storeTask(ctx context.Context, task *domain.Task) error {
	if err := w.tasks.WriteTask(ctx, task); err != nil {
		return err
	}
	content, err := storage.SerializeFrontmatter(ctx, task.RawMap(), string(task.Content))
	if err != nil {
		return err
	}
	w.cache["task/"+task.Name] = content
	return nil
}

// store writes a goal or topic and caches what vault-cli rendered.
func (w *recordingWriter) store(
	ctx context.Context,
	kind, name string,
	raw map[string]any,
	content string,
	write func() error,
) error {
	if err := write(); err != nil {
		return err
	}
	rendered, err := storage.SerializeFrontmatter(ctx, raw, content)
	if err != nil {
		return err
	}
	w.cache[kind+"/"+name] = rendered
	return nil
}

// findTask resolves the id a write names. A task write mints a task_identifier,
// so the second write on a page arrives addressed by that identifier rather
// than by name; both resolve to the same file.
func (w *recordingWriter) findTask(ctx context.Context, id string) (*domain.Task, error) {
	task, err := w.tasks.FindTaskByName(ctx, w.dir, id)
	if err == nil {
		return task, nil
	}
	list, listErr := w.tasks.ListTasks(ctx, w.dir)
	if listErr != nil {
		return nil, err
	}
	for _, candidate := range list {
		if candidate.TaskIdentifier() == id {
			return candidate, nil
		}
	}
	return nil, err
}

func (w *recordingWriter) readDisk(ctx context.Context, kind, name string) string {
	switch kind {
	case "task":
		if task, err := w.tasks.FindTaskByName(ctx, w.dir, name); err == nil {
			return string(task.Content)
		}
	case "goal":
		if goal, err := w.goals.FindGoalByName(ctx, w.dir, name); err == nil {
			return string(goal.Content)
		}
	case "topic":
		if topic, err := w.topics.FindTopicByName(ctx, w.dir, name); err == nil {
			return string(topic.Content)
		}
	}
	return ""
}

// applyTaskFields applies a patch's fields and clears, and splices a new body
// into the page content so vault-cli's serializer picks it up.
func applyTaskFields(task *domain.Task, fields map[string]any, cleared []string) {
	for key, value := range fields {
		if key == "body" {
			if body, ok := value.(string); ok {
				task.Content = domain.Content(withBody(string(task.Content), body))
			}
			continue
		}
		task.Set(key, value)
	}
	for _, key := range cleared {
		task.Set(key, nil)
	}
}

// applyFields applies a patch's fields and clears to a goal or topic. Neither
// carries a body through a write.
func applyFields(page interface {
	Set(string, any)
}, fields map[string]any, cleared []string) {
	for key, value := range fields {
		page.Set(key, value)
	}
	for _, key := range cleared {
		page.Set(key, nil)
	}
}

// applyApproval writes an approval the way vault-api's approve endpoint does:
// the record, the phase, and the owner only when it is missing. It never
// touches status — the board's todo/backlog → next promotion is a separate
// FrontmatterSet write, so a double that folded it in would hide a write.
func applyApproval(page interface {
	Set(string, any)
}, raw map[string]any, approvedBy string) {
	page.Set("approved_by", approvedBy)
	page.Set("approved_at", time.Now().UTC())
	page.Set("phase", "planning")
	if existing, _ := raw["assignee"].(string); existing == "" {
		page.Set("assignee", approvedBy)
	}
}

// withBody replaces the markdown body of a page, keeping its frontmatter block
// so vault-cli's serializer can find the boundary.
func withBody(content, body string) string {
	trimmed := strings.TrimPrefix(content, "---\n")
	if trimmed == content {
		return body
	}
	if end := strings.Index(trimmed, "\n---\n"); end >= 0 {
		return "---\n" + trimmed[:end+len("\n---\n")] + body
	}
	return body
}

func copyFields(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		out[key] = value
	}
	return out
}

var _ = Describe("the writer double", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	It("leaves the asserted state unchanged when the writer refuses the write", func() {
		before := h.readTask(taskOneID)
		h.writer.FailWith(vaultapi.WriteError{Code: 502, Body: `{"error":"git_rest_failed"}`})

		_, err := h.service.UpdateFlag(ctx, "personal", taskOneID, api.UpdateFlagRequest{})
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		// The write was attempted through the writer — not skipped — and the
		// asserted state did not move.
		Expect(h.writer.Calls()).To(HaveLen(1))
		Expect(h.readTask(taskOneID)).To(Equal(before))
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(1))
		_, _, _, _, reason := h.publisher.PublishWriteFailedArgsForCall(0)
		Expect(reason).To(ContainSubstring("status 502"))
		Expect(reason).To(ContainSubstring("git_rest_failed"))
	})

	It("tells a config refusal from a storage failure", func() {
		h.writer.FailWith(vaultapi.WriteError{Code: 401, Body: `{"error":"unauthorized"}`})
		_, err := h.service.UpdateFlag(ctx, "personal", taskOneID, api.UpdateFlagRequest{})
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		_, _, _, _, reason := h.publisher.PublishWriteFailedArgsForCall(0)
		Expect(reason).To(ContainSubstring("status 401"))
		Expect(reason).To(ContainSubstring("unauthorized"))
		Expect(reason).NotTo(ContainSubstring("git_rest_failed"))

		h.writer.FailWith(errors.New("disk full"))
		_, err = h.service.UpdateFlag(ctx, "personal", taskTwoID, api.UpdateFlagRequest{})
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		_, _, _, _, reason = h.publisher.PublishWriteFailedArgsForCall(1)
		Expect(reason).To(ContainSubstring("disk full"))
		// A storage failure never reads as a vault-api refusal.
		Expect(reason).NotTo(ContainSubstring("vault-api write refused"))
		Expect(reason).NotTo(ContainSubstring("status 5"))
		Expect(reason).NotTo(ContainSubstring("status 4"))
	})

	It("keeps the board's value in the remote cache when the local copy disagrees", func() {
		_, err := h.service.UpdateFlag(ctx, "personal", taskOneID, api.UpdateFlagRequest{})
		Expect(err).NotTo(HaveOccurred())
		h.drain()
		Expect(h.readTask(taskOneID)).To(ContainSubstring("flag: true"))

		// The local working tree is a second writer: a go-sync push overwrites
		// the local copy with whatever it says. The board's write is still on
		// the remote — the double's cache — and the local copy cannot undo it.
		writeFile(
			h.path("24 Tasks", taskOneID),
			"---\nstatus: todo\nphase: planning\n---\n\n# Task One\n",
		)
		Expect(h.readTask(taskOneID)).To(ContainSubstring("flag: true"))

		// Once the local copy is pushed, the remote holds it and the board's
		// write is gone: not durable on a file whose local copy disagrees.
		h.writer.SyncFromLocal("task", taskOneID)
		Expect(h.readTask(taskOneID)).NotTo(ContainSubstring("flag: true"))
	})
})
