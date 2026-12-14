// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultuiops_test

import (
	"context"
	"testing"
	"time"

	libtime "github.com/bborbe/time"

	"github.com/bborbe/vault-cli/mocks"
	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/ops"

	"github.com/bborbe/vault-ui/pkg/vaultuiops"
)

// fixedClock returns a CurrentDateTime pinned to the given calendar day.
func fixedClock(year int, month time.Month, day int) libtime.CurrentDateTime {
	clock := libtime.NewCurrentDateTime()
	clock.SetNow(libtime.NewDateTime(year, month, day, 12, 0, 0, 0, time.UTC))
	return clock
}

// deferCase drives one ported defer operation through its real Execute path and
// records the storage writes it performed.
type deferCase struct {
	name       string
	execute    func(ctx context.Context, dateStr string) (ops.MutationResult, error)
	findCount  func() int
	writeCount func() int
}

func deferCases(t *testing.T) []deferCase {
	t.Helper()

	taskStorage := &mocks.TaskStorage{}
	dailyNoteStorage := &mocks.DailyNoteStorage{}
	dailyNoteStorage.ReadDailyNoteReturns("", nil)
	task := domain.NewTask(
		map[string]any{"status": "todo"},
		domain.FileMetadata{Name: "my-task"},
		domain.Content(""),
	)
	taskStorage.FindTaskByNameReturns(task, nil)
	taskStorage.WriteTaskReturns(nil)
	taskOp := vaultuiops.NewTaskDefer(taskStorage, dailyNoteStorage, fixedClock(2026, time.March, 3))

	goalStorage := &mocks.GoalStorage{}
	goal := domain.NewGoal(
		map[string]any{"status": "active"},
		domain.FileMetadata{Name: "my-goal"},
		domain.Content(""),
	)
	goalStorage.FindGoalByNameReturns(goal, nil)
	goalStorage.WriteGoalReturns(nil)
	goalOp := vaultuiops.NewGoalDefer(goalStorage, fixedClock(2026, time.March, 25))

	return []deferCase{
		{
			name: "task",
			execute: func(ctx context.Context, dateStr string) (ops.MutationResult, error) {
				return taskOp.Execute(ctx, "/vault", "my-task", dateStr, "test-vault")
			},
			findCount:  taskStorage.FindTaskByNameCallCount,
			writeCount: taskStorage.WriteTaskCallCount,
		},
		{
			name: "goal",
			execute: func(ctx context.Context, dateStr string) (ops.MutationResult, error) {
				return goalOp.Execute(ctx, "/vault", "my-goal", dateStr, "test-vault")
			},
			findCount:  goalStorage.FindGoalByNameCallCount,
			writeCount: goalStorage.WriteGoalCallCount,
		},
	}
}

func TestDeferOperations(t *testing.T) {
	ctx := context.Background()

	for _, dateStr := range []string{"2020-01-01", "2026-12-31"} {
		dateStr := dateStr
		for _, tc := range deferCases(t) {
			tc := tc
			t.Run(tc.name+"/"+dateStr, func(t *testing.T) {
				result, err := tc.execute(ctx, dateStr)

				if dateStr == "2020-01-01" {
					want := "cannot defer to past date: 2020-01-01"
					if err == nil {
						t.Fatal("expected an error for a past date")
					}
					if got := err.Error(); got != want {
						t.Fatalf("error = %q, want %q", got, want)
					}
					if result.Success {
						t.Fatal("expected Success=false")
					}
					if got := result.Error; got != want {
						t.Fatalf("result.Error = %q, want %q", got, want)
					}
					if got := tc.writeCount(); got != 0 {
						t.Fatalf("write call count = %d, want 0", got)
					}
					return
				}

				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !result.Success {
					t.Fatal("expected Success=true")
				}
				if got, want := result.Message, dateStr; got != want {
					t.Fatalf("result.Message = %q, want %q", got, want)
				}
				if got, want := tc.findCount(), 1; got != want {
					t.Fatalf("find call count = %d, want %d", got, want)
				}
				if got, want := tc.writeCount(), 1; got != want {
					t.Fatalf("write call count = %d, want %d", got, want)
				}
			})
		}
	}
}
