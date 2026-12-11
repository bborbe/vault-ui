// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package launcher_test

import (
	"context"
	stderrors "errors"

	"github.com/bborbe/vault-cli/pkg/domain"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/launcher"
)

// fakeGoalFinder stands in for the goal storage: it returns the goals it holds
// and counts the lookups so a spec can prove a lookup was skipped.
type fakeGoalFinder struct {
	goals map[string]*domain.Goal
	err   error
	calls int
}

func (f *fakeGoalFinder) FindGoalByName(
	_ context.Context, _ string, name string,
) (*domain.Goal, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	goal, ok := f.goals[name]
	if !ok {
		return nil, stderrors.New("goal not found")
	}
	return goal, nil
}

func newTask(data map[string]any) *domain.Task {
	return domain.NewTask(
		data,
		domain.FileMetadata{Name: "my-task", FilePath: "/path/to/vault/Tasks/my-task.md"},
		domain.Content(""),
	)
}

func newGoalNamed(name string, launcherValue string) *domain.Goal {
	return domain.NewGoal(
		map[string]any{"launcher": launcherValue},
		domain.FileMetadata{Name: name, FilePath: "/path/to/vault/Goals/" + name + ".md"},
		domain.Content(""),
	)
}

var _ = Describe("ResolveLauncher", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	DescribeTable("resolves the launcher path",
		func(vaultScript string, taskLauncher string, goalLaunchers []string, expected string) {
			resolved, err := launcher.ResolveLauncher(ctx, vaultScript, taskLauncher, goalLaunchers)
			Expect(err).To(BeNil())
			Expect(resolved).To(Equal(expected))
		},
		Entry("bare task name resolves next to the vault script",
			"/s/cc-private", "cc-private-claude", nil, "/s/cc-private-claude"),
		Entry("nothing set falls back to the vault script",
			"/s/cc-private", "", nil, "/s/cc-private"),
		Entry("bare vault script and bare task name stay relative",
			"claude", "cc-x", nil, "cc-x"),
		Entry("goal launcher is inherited when the task sets none",
			"/s/cc-private", "", []string{"cc-private-claude"}, "/s/cc-private-claude"),
		Entry("task launcher wins over the goal launcher",
			"/s/cc-private", "cc-private", []string{"cc-private-claude"}, "/s/cc-private"),
		Entry("two agreeing goals resolve to that one",
			"/s/cc-private", "", []string{"cc-private-claude", "cc-private-claude"}, "/s/cc-private-claude"),
		Entry("a value containing a slash is used as given",
			"/s/cc-private", "/other/cc-x", nil, "/other/cc-x"),
		Entry("surrounding whitespace is trimmed",
			"/s/cc-private", "  cc-private-claude  ", nil, "/s/cc-private-claude"),
		Entry("empty goal values are ignored",
			"/s/cc-private", "", []string{"", "cc-a"}, "/s/cc-a"),
	)

	DescribeTable("refuses an unsafe launcher value",
		func(taskLauncher string) {
			resolved, err := launcher.ResolveLauncher(ctx, "/s/cc-private", taskLauncher, nil)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring(taskLauncher))
			Expect(resolved).To(Equal(""))
		},
		Entry("shell command separator", "cc-x; rm -rf /"),
		Entry("command substitution", "cc-$(id)"),
		Entry("space", "cc x"),
		Entry("parent directory segment", "../cc-x"),
		Entry("parent segment inside a path", "/other/../cc-x"),
	)

	It("refuses an unsafe goal launcher value", func() {
		resolved, err := launcher.ResolveLauncher(ctx, "/s/cc-private", "", []string{"cc-$(id)"})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("cc-$(id)"))
		Expect(resolved).To(Equal(""))
	})

	It("names every distinct goal launcher on a conflict", func() {
		resolved, err := launcher.ResolveLauncher(
			ctx, "/s/cc-private", "", []string{"cc-a", "cc-b", "cc-a"},
		)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("cc-a"))
		Expect(err.Error()).To(ContainSubstring("cc-b"))
		Expect(resolved).To(Equal(""))
	})
})

var _ = Describe("ResolveTaskLauncher", func() {
	var (
		ctx         context.Context
		goals       *fakeGoalFinder
		vaultPath   string
		vaultScript string
		task        *domain.Task
	)

	BeforeEach(func() {
		ctx = context.Background()
		goals = &fakeGoalFinder{goals: map[string]*domain.Goal{}}
		vaultPath = "/path/to/vault"
		vaultScript = "/s/cc-private"
	})

	Context("task launcher set", func() {
		BeforeEach(func() {
			task = newTask(map[string]any{"launcher": "cc-x", "goals": []any{"[[Goal A]]"}})
		})

		It("resolves the task's own launcher", func() {
			resolved, warnings, err := launcher.ResolveTaskLauncher(
				ctx, goals, vaultPath, vaultScript, task,
			)
			Expect(err).To(BeNil())
			Expect(resolved).To(Equal("/s/cc-x"))
			Expect(warnings).To(BeEmpty())
			Expect(goals.calls).To(Equal(0))
		})
	})

	Context("goal launcher inherited", func() {
		BeforeEach(func() {
			task = newTask(map[string]any{"goals": []any{"[[Goal A]]"}})
			goals.goals["Goal A"] = newGoalNamed("Goal A", "cc-private-claude")
		})

		It("resolves the goal's launcher and looks the goal up by its bare name", func() {
			resolved, warnings, err := launcher.ResolveTaskLauncher(
				ctx, goals, vaultPath, vaultScript, task,
			)
			Expect(err).To(BeNil())
			Expect(resolved).To(Equal("/s/cc-private-claude"))
			Expect(warnings).To(BeEmpty())
			Expect(goals.calls).To(Equal(1))
		})
	})

	Context("goal link no longer resolves", func() {
		BeforeEach(func() {
			task = newTask(map[string]any{"goals": []any{"[[Gone Goal]]"}})
		})

		It("returns the vault default and warns naming the missing goal", func() {
			resolved, warnings, err := launcher.ResolveTaskLauncher(
				ctx, goals, vaultPath, vaultScript, task,
			)
			Expect(err).To(BeNil())
			Expect(resolved).To(Equal(vaultScript))
			Expect(warnings).To(HaveLen(1))
			Expect(warnings[0]).To(ContainSubstring("Gone Goal"))
		})
	})

	Context("empty goal link", func() {
		BeforeEach(func() {
			task = newTask(map[string]any{"goals": []any{"[[]]"}})
		})

		It("is skipped without a lookup or a warning", func() {
			resolved, warnings, err := launcher.ResolveTaskLauncher(
				ctx, goals, vaultPath, vaultScript, task,
			)
			Expect(err).To(BeNil())
			Expect(resolved).To(Equal(vaultScript))
			Expect(warnings).To(BeEmpty())
			Expect(goals.calls).To(Equal(0))
		})
	})

	Context("no launcher anywhere", func() {
		BeforeEach(func() {
			task = newTask(map[string]any{"status": "next"})
		})

		It("returns the vault default", func() {
			resolved, warnings, err := launcher.ResolveTaskLauncher(
				ctx, goals, vaultPath, vaultScript, task,
			)
			Expect(err).To(BeNil())
			Expect(resolved).To(Equal(vaultScript))
			Expect(warnings).To(BeEmpty())
		})
	})

	Context("nil task", func() {
		It("returns the vault default", func() {
			resolved, warnings, err := launcher.ResolveTaskLauncher(
				ctx, goals, vaultPath, vaultScript, nil,
			)
			Expect(err).To(BeNil())
			Expect(resolved).To(Equal(vaultScript))
			Expect(warnings).To(BeEmpty())
		})
	})
})
