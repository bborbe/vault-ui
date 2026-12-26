// Copyright (c) 2025 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultuiops

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"

	"github.com/bborbe/vault/pkg/domain"
	"github.com/bborbe/vault/pkg/ops"
	"github.com/bborbe/vault/pkg/storage"
)

// NewTaskDefer creates a new defer operation.
func NewTaskDefer(
	taskStorage storage.TaskStorage,
	dailyNoteStorage storage.DailyNoteStorage,
	currentDateTime libtime.CurrentDateTime,
) ops.DeferOperation {
	return &deferOperation{
		taskStorage:      taskStorage,
		dailyNoteStorage: dailyNoteStorage,
		currentDateTime:  currentDateTime,
	}
}

type deferOperation struct {
	taskStorage      storage.TaskStorage
	dailyNoteStorage storage.DailyNoteStorage
	currentDateTime  libtime.CurrentDateTime
}

// Execute defers a task to a specific date or datetime.
func (d *deferOperation) Execute(
	ctx context.Context,
	vaultPath string,
	taskName string,
	dateStr string,
	vaultName string,
) (ops.MutationResult, error) {
	// Parse initial target date
	now := d.currentDateTime.Now().Time()
	targetDate, err := parseDeferDate(ctx, dateStr, now)
	if err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(
			ctx,
			err,
			"parse date",
		)
	}

	// Find task early so we can adjust +Nd for time preservation
	task, err := d.taskStorage.FindTaskByName(ctx, vaultPath, taskName)
	if err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(
			ctx,
			err,
			"find task",
		)
	}

	// For +Nd: if existing DeferDate has a time component, preserve it
	if matched, _ := regexp.MatchString(`^\+\d+d$`, dateStr); matched && task.DeferDate() != nil {
		existingT := task.DeferDate().Time()
		existingUTC := existingT.UTC()
		if existingUTC.Hour() != 0 || existingUTC.Minute() != 0 || existingUTC.Second() != 0 ||
			existingUTC.Nanosecond() != 0 {
			var days int
			if _, err := fmt.Sscanf(dateStr, "+%dd", &days); err == nil {
				targetDate = libtime.DateOrDateTime(existingT.AddDate(0, 0, days))
			}
		}
	}

	// Validate target is not in the past (date-only: compare at day level; datetime: compare at full precision)
	if isDeferDateInPast(targetDate, now) {
		return ops.MutationResult{
			Success: false,
			Error: fmt.Sprintf(
				"cannot defer to past date: %s",
				targetDate.Time().Format("2006-01-02"),
			),
		}, errors.Errorf(
			ctx,
			"cannot defer to past date: %s",
			targetDate.Time().Format("2006-01-02"),
		)
	}

	// Find and update task
	task, err = d.findAndDeferTask(ctx, vaultPath, task, targetDate)
	if err != nil {
		return ops.MutationResult{Success: false, Error: err.Error()}, err
	}

	// Update daily notes
	warnings := d.updateDailyNotes(ctx, vaultPath, task.Name, targetDate)

	// Return result with formatted date in Message field
	formattedDate := targetDate.Time().Format("2006-01-02")
	return ops.MutationResult{
		Success:  true,
		Name:     task.Name,
		Vault:    vaultName,
		Warnings: warnings,
		Message:  formattedDate,
	}, nil
}

// findAndDeferTask updates task defer status and writes it.
func (d *deferOperation) findAndDeferTask(
	ctx context.Context,
	vaultPath string,
	task *domain.Task,
	targetDate libtime.DateOrDateTime,
) (*domain.Task, error) {
	task.SetDeferDate(targetDate.Ptr())

	// Calendar-as-commitment: promote status when deferring a non-active task.
	// Per spec 017: deferring to a future date is a commitment to work the task;
	// next/backlog tasks are invisible to the Kanban board and miss cadence.
	// Promote to in_progress so the board surfaces the task on its target day.
	// Idempotent on in_progress; no-op on completed/aborted (terminal, out of scope).
	// A hold task is promoted too: a deferred task belongs at in_progress + defer_date,
	// while hold is for a block with no resume date (see HOLD_WITH_DEFER_DATE lint).
	if status := task.Status(); status == domain.TaskStatusNext ||
		status == domain.TaskStatusBacklog ||
		status == domain.TaskStatusHold {
		if err := task.SetStatus(ctx, domain.TaskStatusInProgress); err != nil {
			return nil, errors.Wrap(ctx, err, "set status to in_progress")
		}
	}

	// Clear planned_date if it's before the defer target date
	if task.PlannedDate() != nil && task.PlannedDate().Before(targetDate) {
		task.SetPlannedDate(nil)
	}

	if err := d.taskStorage.WriteTask(ctx, vaultPath, task); err != nil {
		return nil, errors.Wrap(ctx, err, "write task")
	}
	return task, nil
}

// updateDailyNotes updates daily notes and returns warnings.
func (d *deferOperation) updateDailyNotes(
	ctx context.Context,
	vaultPath string,
	taskName string,
	targetDate libtime.DateOrDateTime,
) []string {
	var warnings []string
	today := d.currentDateTime.Now().Format("2006-01-02")
	if err := d.removeFromDailyNote(ctx, vaultPath, today, taskName); err != nil {
		w := fmt.Sprintf("failed to update today's daily note: %v", err)
		warnings = append(warnings, w)
		slog.Warn("defer warning", "warning", w)
	}
	targetDateStr := targetDate.Time().Format("2006-01-02")
	if err := d.addToDailyNote(ctx, vaultPath, targetDateStr, taskName); err != nil {
		w := fmt.Sprintf("failed to update target daily note: %v", err)
		warnings = append(warnings, w)
		slog.Warn("defer warning", "warning", w)
	}
	return warnings
}

// removeFromDailyNote removes a task from a daily note.
func (d *deferOperation) removeFromDailyNote(
	ctx context.Context,
	vaultPath string,
	date string,
	taskName string,
) error {
	content, err := d.dailyNoteStorage.ReadDailyNote(ctx, vaultPath, date)
	if err != nil {
		return errors.Wrap(ctx, err, "read daily note")
	}

	if content == "" {
		return nil // No daily note exists
	}

	lines := strings.Split(content, "\n")
	filteredLines := make([]string, 0, len(lines))

	for _, line := range lines {
		if matches := storage.CheckboxRegex.FindStringSubmatch(line); len(matches) == 4 {
			taskText := matches[3]
			if ops.IsOwnDailyNoteEntry(taskText, taskName) {
				continue // Skip this line — it is the task's own entry
			}
		}
		filteredLines = append(filteredLines, line)
	}

	updatedContent := strings.Join(filteredLines, "\n")
	if err := d.dailyNoteStorage.WriteDailyNote(ctx, vaultPath, date, updatedContent); err != nil {
		return errors.Wrap(ctx, err, "write daily note")
	}

	return nil
}

// addToDailyNote adds a task to a daily note.
func (d *deferOperation) addToDailyNote(
	ctx context.Context,
	vaultPath string,
	date string,
	taskName string,
) error {
	content, err := d.dailyNoteStorage.ReadDailyNote(ctx, vaultPath, date)
	if err != nil {
		return errors.Wrap(ctx, err, "read daily note")
	}

	// Create task line
	taskLine := fmt.Sprintf("- [ ] [[%s]]", taskName)

	// If content is empty, create a basic daily note structure with Should section
	if content == "" {
		content = fmt.Sprintf("# %s\n\n## Should\n\n%s\n", date, taskLine)
		return d.dailyNoteStorage.WriteDailyNote(ctx, vaultPath, date, content)
	}

	// Check if task already exists
	if strings.Contains(content, taskLine) {
		return nil // Task already in daily note
	}

	// Insert task into appropriate section
	updatedContent := d.insertTaskIntoSection(content, taskLine)

	return d.dailyNoteStorage.WriteDailyNote(ctx, vaultPath, date, updatedContent)
}

// insertTaskIntoSection inserts a task into the appropriate section.
func (d *deferOperation) insertTaskIntoSection(content string, taskLine string) string {
	lines := strings.Split(content, "\n")

	// Try Should section first
	shouldIdx := d.findSectionIndex(lines, "should")
	if shouldIdx != -1 {
		endIdx := d.findSectionEnd(lines, shouldIdx)
		return d.insertTaskAtLine(lines, endIdx, taskLine)
	}

	// Try Must section
	mustIdx := d.findSectionIndex(lines, "must")
	if mustIdx != -1 {
		endIdx := d.findSectionEnd(lines, mustIdx)
		return d.insertTaskAtLine(lines, endIdx, taskLine)
	}

	// Fallback: append to end of file
	return strings.TrimRight(content, "\n") + "\n" + taskLine + "\n"
}

// findSectionIndex finds the index of a section heading (## Section or ### Section).
func (d *deferOperation) findSectionIndex(lines []string, sectionName string) int {
	sectionName = strings.ToLower(sectionName)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "## "+sectionName) ||
			strings.HasPrefix(lower, "### "+sectionName) {
			return i
		}
	}
	return -1
}

// findSectionEnd finds the end of a section (before next heading or end of file).
func (d *deferOperation) findSectionEnd(lines []string, sectionStartIdx int) int {
	// Start looking from the line after the section heading
	for i := sectionStartIdx + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		// If we hit another heading, return the index before it
		if strings.HasPrefix(trimmed, "##") {
			return i
		}
	}
	// No next section found, return end of file
	return len(lines)
}

// insertTaskAtLine inserts a task line at the specified index.
func (d *deferOperation) insertTaskAtLine(lines []string, idx int, taskLine string) string {
	// Insert the task line at the specified index
	newLines := make([]string, 0, len(lines)+1)
	newLines = append(newLines, lines[:idx]...)
	newLines = append(newLines, taskLine)
	newLines = append(newLines, lines[idx:]...)
	return strings.Join(newLines, "\n")
}
