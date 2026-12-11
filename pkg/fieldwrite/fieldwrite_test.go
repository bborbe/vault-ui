// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package fieldwrite_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/storage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/fieldwrite"
)

const (
	oldSession = "11111111-1111-1111-1111-111111111111"
	newSession = "22222222-2222-2222-2222-222222222222"
)

var _ = Describe("fieldwrite", func() {
	var (
		ctx     context.Context
		vault   string
		taskSet fieldwrite.SetOperation
	)

	BeforeEach(func() {
		ctx = context.Background()
		dir, err := os.MkdirTemp("", "fieldwrite-*")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = os.RemoveAll(dir) })
		vault = dir
		Expect(os.MkdirAll(filepath.Join(vault, "Tasks"), 0o750)).To(Succeed())
		taskSet = fieldwrite.NewSet(
			storage.NewTaskStorage(&storage.Config{TasksDir: "Tasks"}),
			libtime.NewCurrentDateTime(),
		)
	})

	writeTask := func(name, frontmatter string) {
		content := "---\n" + frontmatter + "\n---\n\n# " + name + "\n"
		Expect(os.WriteFile(
			filepath.Join(vault, "Tasks", name+".md"), []byte(content), 0o600,
		)).To(Succeed())
	}

	readTask := func(name string) string {
		data, err := os.ReadFile(filepath.Join(vault, "Tasks", name+".md"))
		Expect(err).NotTo(HaveOccurred())
		return string(data)
	}

	clear := func(name, key string) error {
		return fieldwrite.NewClear(
			storage.NewTaskStorage(&storage.Config{TasksDir: "Tasks"}),
		).Execute(ctx, vault, name, key)
	}

	It("refuses a non-empty blocked_by and leaves the file byte-identical", func() {
		writeTask("Task A", "status: next\npage_type: task")
		before := readTask("Task A")

		err := taskSet.Execute(
			ctx, vault, "Task A", "blocked_by", "[[Blocker]]", "", "", "", false,
		)

		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("list field"))
		Expect(readTask("Task A")).To(Equal(before))
	})

	It("refuses metrics_sessions on set", func() {
		writeTask("Task A", "status: next\npage_type: task")

		err := taskSet.Execute(
			ctx, vault, "Task A", "metrics_sessions", "x", "", "", "", false,
		)

		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("metrics_sessions"))
	})

	It("clears a field without refusing it", func() {
		writeTask("Task A", "status: next\npriority: 5\npage_type: task")

		Expect(clear("Task A", "priority")).To(Succeed())

		Expect(readTask("Task A")).NotTo(ContainSubstring("priority:"))
	})

	It("refuses an unrecorded todo -> planning phase move", func() {
		writeTask("Task A", "status: todo\nphase: todo\npage_type: task")

		err := taskSet.Execute(ctx, vault, "Task A", "phase", "planning", "", "", "", false)

		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("approval inbox"))
	})

	It("refuses a direct provenance write", func() {
		writeTask("Task A", "status: next\npage_type: task")

		err := taskSet.Execute(ctx, vault, "Task A", "flag_set_by", "me", "", "", "", false)

		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("flag_set_by"))
	})

	It("refuses a truthy flag with a blank actor", func() {
		writeTask("Task A", "status: next\npage_type: task")
		before := readTask("Task A")

		err := taskSet.Execute(ctx, vault, "Task A", "flag", "true", "", "", "", false)

		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("blank actor"))
		Expect(readTask("Task A")).To(Equal(before))
	})

	It("writes the flag and its provenance and promotes next to in_progress", func() {
		writeTask("Task A", "status: next\npage_type: task")

		Expect(taskSet.Execute(
			ctx, vault, "Task A", "flag", "true", "", "", "operator", false,
		)).To(Succeed())

		content := readTask("Task A")
		Expect(content).To(ContainSubstring("flag: true"))
		Expect(content).To(ContainSubstring("flag_set_by: operator"))
		Expect(content).To(ContainSubstring("flag_set_at:"))
		Expect(content).To(ContainSubstring("status: in_progress"))
	})

	It("deletes the provenance keys on a falsy flag", func() {
		writeTask("Task A", ""+
			"status: in_progress\n"+
			"flag: true\n"+
			"flag_set_by: operator\n"+
			"flag_set_at: 2026-01-01T00:00:00Z\n"+
			"page_type: task")

		Expect(taskSet.Execute(
			ctx, vault, "Task A", "flag", "false", "", "", "operator", false,
		)).To(Succeed())

		content := readTask("Task A")
		Expect(content).NotTo(ContainSubstring("flag_set_by:"))
		Expect(content).NotTo(ContainSubstring("flag_set_at:"))
	})

	It("appends the displaced session id when a different session is written", func() {
		writeTask("Task A", "status: in_progress\nclaude_session_id: "+oldSession+"\npage_type: task")

		Expect(taskSet.Execute(
			ctx, vault, "Task A", "claude_session_id", newSession, "", "", "", false,
		)).To(Succeed())

		content := readTask("Task A")
		Expect(content).To(ContainSubstring(newSession))
		Expect(content).To(ContainSubstring("metrics_sessions"))
		Expect(content).To(ContainSubstring(oldSession))
	})

	It("writes the close-out fields with a completed status", func() {
		writeTask("Task A", "status: in_progress\npage_type: task")

		Expect(taskSet.Execute(
			ctx, vault, "Task A", "status", "completed", "done", "none", "", false,
		)).To(Succeed())

		content := readTask("Task A")
		Expect(content).To(ContainSubstring("status: completed"))
		Expect(content).To(ContainSubstring("aborted_reason: done"))
		Expect(content).To(ContainSubstring("gate_successor: none"))
	})

	It("refuses a backward phase move on a completed task unless forced", func() {
		writeTask("Task A", "status: completed\nphase: human_review\npage_type: task")

		err := taskSet.Execute(ctx, vault, "Task A", "phase", "planning", "", "", "", false)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("completed"))

		Expect(taskSet.Execute(
			ctx, vault, "Task A", "phase", "planning", "", "", "", true,
		)).To(Succeed())
	})

	It("allows a forward phase move", func() {
		writeTask("Task A", "status: in_progress\nphase: execution\npage_type: task")

		Expect(taskSet.Execute(
			ctx, vault, "Task A", "phase", "human_review", "", "", "", false,
		)).To(Succeed())

		Expect(readTask("Task A")).To(ContainSubstring("phase: human_review"))
	})

	It("returns an error for an unknown task", func() {
		err := taskSet.Execute(ctx, vault, "Missing", "priority", "1", "", "", "", false)
		Expect(err).To(HaveOccurred())
		Expect(strings.Contains(err.Error(), "find task")).To(BeTrue())
	})
})
