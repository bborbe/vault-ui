// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"context"
	stderrors "errors"
	"net/url"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/factory"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// fakeOpReader is the three-method list reader the approve adapters resolve a
// row's id through. It serves fixed rows and records the last task query so a
// spec can assert the vault filter was sent.
type fakeOpReader struct {
	tasks         []vaultapi.Task
	goals         []vaultapi.Goal
	topics        []vaultapi.Topic
	lastTaskQuery url.Values
	err           error
}

func (r *fakeOpReader) ListTasks(
	_ context.Context, query url.Values,
) ([]vaultapi.Task, error) {
	r.lastTaskQuery = query
	return r.tasks, r.err
}

func (r *fakeOpReader) ListGoals(_ context.Context) ([]vaultapi.Goal, error) {
	return r.goals, r.err
}

func (r *fakeOpReader) ListTopics(_ context.Context) ([]vaultapi.Topic, error) {
	return r.topics, r.err
}

// approveCall records one approve call and its arguments.
type approveCall struct {
	vault      string
	id         string
	approvedBy string
}

// patchCall records one patch call and its fields.
type patchCall struct {
	vault  string
	id     string
	fields map[string]any
}

// recordingWriter is the vault-api Writer double these specs assert on. Every
// call is recorded and nothing is applied.
type recordingWriter struct {
	approveTask  []approveCall
	approveGoal  []approveCall
	approveTopic []approveCall
	patchTask    []patchCall
	patchGoal    []patchCall
	patchTopic   []patchCall
	approveErr   error
	patchErr     error
}

func (w *recordingWriter) PatchTask(
	_ context.Context, vault, id string, fields map[string]any,
) error {
	w.patchTask = append(w.patchTask, patchCall{vault: vault, id: id, fields: fields})
	return w.patchErr
}

func (w *recordingWriter) ApproveTask(_ context.Context, vault, id, approvedBy string) error {
	w.approveTask = append(
		w.approveTask, approveCall{vault: vault, id: id, approvedBy: approvedBy},
	)
	return w.approveErr
}

func (w *recordingWriter) DeleteTaskField(_ context.Context, _, _, _ string) error {
	return nil
}

func (w *recordingWriter) PatchGoal(
	_ context.Context, vault, id string, fields map[string]any,
) error {
	w.patchGoal = append(w.patchGoal, patchCall{vault: vault, id: id, fields: fields})
	return w.patchErr
}

func (w *recordingWriter) ApproveGoal(_ context.Context, vault, id, approvedBy string) error {
	w.approveGoal = append(
		w.approveGoal, approveCall{vault: vault, id: id, approvedBy: approvedBy},
	)
	return w.approveErr
}

func (w *recordingWriter) DeleteGoalField(_ context.Context, _, _, _ string) error {
	return nil
}

func (w *recordingWriter) PatchTopic(
	_ context.Context, vault, id string, fields map[string]any,
) error {
	w.patchTopic = append(w.patchTopic, patchCall{vault: vault, id: id, fields: fields})
	return w.patchErr
}

func (w *recordingWriter) ApproveTopic(_ context.Context, vault, id, approvedBy string) error {
	w.approveTopic = append(
		w.approveTopic, approveCall{vault: vault, id: id, approvedBy: approvedBy},
	)
	return w.approveErr
}

func (w *recordingWriter) DeleteTopicField(_ context.Context, _, _, _ string) error {
	return nil
}

func (w *recordingWriter) WriteDailyNote(
	_ context.Context, _, _, _, _ string, _ bool,
) (vaultapi.DailyNoteAction, error) {
	return vaultapi.DailyNoteUnchanged, nil
}

var _ = Describe("approve adapters", func() {
	const (
		vaultPath = "/vault"
		vaultName = "Vault"
		apiName   = "test"
	)

	var (
		ctx    context.Context
		reader *fakeOpReader
		writer *recordingWriter
	)

	BeforeEach(func() {
		ctx = context.Background()
		reader = &fakeOpReader{}
		writer = &recordingWriter{}
	})

	Describe("task approve", func() {
		It("sends the caller's approver and patches the resolved owner", func() {
			reader.tasks = []vaultapi.Task{
				{ID: "inbox", Title: "Inbox", Vault: apiName},
			}
			op := factory.NewApproveOperation(writer, reader, apiName)

			result, err := op.Execute(
				ctx, vaultPath, "Inbox", vaultName, "operator", "", "bborbe",
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Success).To(BeTrue())
			Expect(result.Name).To(Equal("Inbox"))
			Expect(result.Vault).To(Equal(vaultName))

			Expect(writer.approveTask).To(Equal([]approveCall{
				{vault: apiName, id: "inbox", approvedBy: "operator"},
			}))
			Expect(writer.patchTask).To(Equal([]patchCall{
				{vault: apiName, id: "inbox", fields: map[string]any{"assignee": "bborbe"}},
			}))
			Expect(reader.lastTaskQuery.Get("vault")).To(Equal(apiName))
		})

		DescribeTable("resolves the owner by precedence",
			func(rowAssignee, flagAssignee, currentUser, wantPatch string) {
				reader.tasks = []vaultapi.Task{
					{ID: "inbox", Title: "Inbox", Vault: apiName, Assignee: rowAssignee},
				}
				op := factory.NewApproveOperation(writer, reader, apiName)

				_, err := op.Execute(
					ctx, vaultPath, "Inbox", vaultName, "operator",
					flagAssignee, currentUser,
				)
				Expect(err).NotTo(HaveOccurred())
				Expect(writer.approveTask).To(HaveLen(1))

				if wantPatch == "" {
					Expect(writer.patchTask).To(BeEmpty())
					return
				}
				Expect(writer.patchTask).To(Equal([]patchCall{
					{vault: apiName, id: "inbox", fields: map[string]any{"assignee": wantPatch}},
				}))
			},
			Entry("caller assignee wins over the row", "row", "flag", "current", "flag"),
			// The row's assignee wins over currentUser: had currentUser been
			// chosen the owner would differ from the row and a patch would follow.
			Entry("row assignee wins over currentUser", "row", "", "current", ""),
			Entry("row already carries the resolved owner", "alice", "", "", ""),
		)

		It("refuses an unresolvable owner with no write", func() {
			reader.tasks = []vaultapi.Task{
				{ID: "inbox", Title: "Inbox", Vault: apiName},
			}
			op := factory.NewApproveOperation(writer, reader, apiName)

			result, err := op.Execute(
				ctx, vaultPath, "Inbox", vaultName, "operator", "", "",
			)
			Expect(err).To(HaveOccurred())
			Expect(result.Success).To(BeFalse())
			Expect(writer.approveTask).To(BeEmpty())
			Expect(writer.patchTask).To(BeEmpty())
		})

		It("resolves a row addressed by title to its id", func() {
			reader.tasks = []vaultapi.Task{
				{ID: "task-identifier", Title: "Inbox", Vault: apiName},
			}
			op := factory.NewApproveOperation(writer, reader, apiName)

			_, err := op.Execute(
				ctx, vaultPath, "Inbox", vaultName, "operator", "", "bborbe",
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(writer.approveTask).To(HaveLen(1))
			Expect(writer.approveTask[0].id).To(Equal("task-identifier"))
		})

		It("resolves a row with an empty id to its title", func() {
			reader.tasks = []vaultapi.Task{
				{ID: "", Title: "Inbox", Vault: apiName},
			}
			op := factory.NewApproveOperation(writer, reader, apiName)

			_, err := op.Execute(
				ctx, vaultPath, "Inbox", vaultName, "operator", "", "bborbe",
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(writer.approveTask).To(HaveLen(1))
			Expect(writer.approveTask[0].id).To(Equal("Inbox"))
		})

		It("ignores a matching row that belongs to another vault", func() {
			reader.tasks = []vaultapi.Task{
				{ID: "other", Title: "Inbox", Vault: "elsewhere"},
				{ID: "inbox", Title: "Inbox", Vault: apiName},
			}
			op := factory.NewApproveOperation(writer, reader, apiName)

			_, err := op.Execute(
				ctx, vaultPath, "Inbox", vaultName, "operator", "", "bborbe",
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(writer.approveTask).To(HaveLen(1))
			Expect(writer.approveTask[0].id).To(Equal("inbox"))
		})

		It("propagates a list failure with no write", func() {
			reader.err = stderrors.New("list down")
			op := factory.NewApproveOperation(writer, reader, apiName)

			_, err := op.Execute(
				ctx, vaultPath, "Inbox", vaultName, "operator", "", "bborbe",
			)
			Expect(err).To(HaveOccurred())
			Expect(writer.approveTask).To(BeEmpty())
		})

		It("refuses an unknown task with no write", func() {
			op := factory.NewApproveOperation(writer, reader, apiName)

			_, err := op.Execute(
				ctx, vaultPath, "Missing", vaultName, "operator", "", "bborbe",
			)
			Expect(err).To(HaveOccurred())
			Expect(writer.approveTask).To(BeEmpty())
		})

		It("propagates an approve failure without patching", func() {
			reader.tasks = []vaultapi.Task{
				{ID: "inbox", Title: "Inbox", Vault: apiName},
			}
			writer.approveErr = stderrors.New("refused")
			op := factory.NewApproveOperation(writer, reader, apiName)

			_, err := op.Execute(
				ctx, vaultPath, "Inbox", vaultName, "operator", "", "bborbe",
			)
			Expect(err).To(HaveOccurred())
			Expect(writer.patchTask).To(BeEmpty())
		})

		It("propagates an owner-patch failure", func() {
			reader.tasks = []vaultapi.Task{
				{ID: "inbox", Title: "Inbox", Vault: apiName},
			}
			writer.patchErr = stderrors.New("refused")
			op := factory.NewApproveOperation(writer, reader, apiName)

			_, err := op.Execute(
				ctx, vaultPath, "Inbox", vaultName, "operator", "", "bborbe",
			)
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("goal and topic approve", func() {
		It("sends the approver and writes no owner", func() {
			reader.goals = []vaultapi.Goal{
				{ID: "goal-id", Title: "Goal A", Vault: apiName},
			}
			reader.topics = []vaultapi.Topic{
				{ID: "topic-id", Title: "Topic A", Vault: apiName},
			}

			goalOp := factory.NewGoalApproveOperation(writer, reader, apiName)
			_, err := goalOp.Execute(ctx, vaultPath, "Goal A", vaultName, "operator")
			Expect(err).NotTo(HaveOccurred())

			topicOp := factory.NewTopicApproveOperation(writer, reader, apiName)
			_, err = topicOp.Execute(ctx, vaultPath, "Topic A", vaultName, "operator")
			Expect(err).NotTo(HaveOccurred())

			Expect(writer.approveGoal).To(Equal([]approveCall{
				{vault: apiName, id: "goal-id", approvedBy: "operator"},
			}))
			Expect(writer.approveTopic).To(Equal([]approveCall{
				{vault: apiName, id: "topic-id", approvedBy: "operator"},
			}))
			Expect(writer.patchGoal).To(BeEmpty())
			Expect(writer.patchTopic).To(BeEmpty())
		})

		It("resolves a goal with an empty id to its title", func() {
			reader.goals = []vaultapi.Goal{
				{ID: "", Title: "Goal A", Vault: apiName},
			}
			op := factory.NewGoalApproveOperation(writer, reader, apiName)

			_, err := op.Execute(ctx, vaultPath, "Goal A", vaultName, "operator")
			Expect(err).NotTo(HaveOccurred())
			Expect(writer.approveGoal).To(HaveLen(1))
			Expect(writer.approveGoal[0].id).To(Equal("Goal A"))
		})

		It("propagates a goal list failure and an unknown goal with no write", func() {
			reader.err = stderrors.New("list down")
			op := factory.NewGoalApproveOperation(writer, reader, apiName)
			_, err := op.Execute(ctx, vaultPath, "Goal A", vaultName, "operator")
			Expect(err).To(HaveOccurred())

			reader.err = nil
			_, err = op.Execute(ctx, vaultPath, "Missing", vaultName, "operator")
			Expect(err).To(HaveOccurred())
			Expect(writer.approveGoal).To(BeEmpty())
		})

		It("propagates a goal approve failure", func() {
			reader.goals = []vaultapi.Goal{
				{ID: "goal-id", Title: "Goal A", Vault: apiName},
			}
			writer.approveErr = stderrors.New("refused")
			op := factory.NewGoalApproveOperation(writer, reader, apiName)

			_, err := op.Execute(ctx, vaultPath, "Goal A", vaultName, "operator")
			Expect(err).To(HaveOccurred())
			Expect(writer.patchGoal).To(BeEmpty())
		})

		It("propagates a topic list failure and an unknown topic with no write", func() {
			reader.err = stderrors.New("list down")
			op := factory.NewTopicApproveOperation(writer, reader, apiName)
			_, err := op.Execute(ctx, vaultPath, "Topic A", vaultName, "operator")
			Expect(err).To(HaveOccurred())

			reader.err = nil
			_, err = op.Execute(ctx, vaultPath, "Missing", vaultName, "operator")
			Expect(err).To(HaveOccurred())
			Expect(writer.approveTopic).To(BeEmpty())
		})

		It("propagates a topic approve failure", func() {
			reader.topics = []vaultapi.Topic{
				{ID: "topic-id", Title: "Topic A", Vault: apiName},
			}
			writer.approveErr = stderrors.New("refused")
			op := factory.NewTopicApproveOperation(writer, reader, apiName)

			_, err := op.Execute(ctx, vaultPath, "Topic A", vaultName, "operator")
			Expect(err).To(HaveOccurred())
			Expect(writer.patchTopic).To(BeEmpty())
		})
	})
})
