// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault/pkg/ops"

	"github.com/bborbe/vault-ui/pkg/activity"
	"github.com/bborbe/vault-ui/pkg/api"
)

// fallbackGoalsFolder mirrors the Python "23 Goals" fallback.
const fallbackGoalsFolder = "23 Goals"

// ListGoals reproduces GET /api/goals.
func (b *board) ListGoals(ctx context.Context, query GoalQuery) ([]api.GoalResponse, error) {
	all, err := b.vaults.Vaults(ctx)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "list vaults")
	}
	selected := b.selectVaults(all, query.Vaults)

	statusFilter := flattenFilter(query.Statuses)
	assigneeFilter := flattenAssigneeFilter(query.Assignees)

	now := b.clock.Now().UTC().Time()
	cutoff := now.Add(time.Duration(query.UpcomingHours) * time.Hour)

	responses := make([]api.GoalResponse, 0, len(selected))
	for _, vault := range selected {
		rows, rowErr := b.goalsForVault(ctx, vault, statusFilter, assigneeFilter, now, cutoff)
		if rowErr != nil {
			return nil, rowErr
		}
		responses = append(responses, rows...)
	}

	if query.SessionLive {
		live := make([]api.GoalResponse, 0, len(responses))
		for _, response := range responses {
			if response.SessionState != nil && *response.SessionState == "live" {
				live = append(live, response)
			}
		}
		responses = live
	}
	return responses, nil
}

type goalRow struct {
	item     ops.TaskListItem
	upcoming bool
	deferred bool
}

func (b *board) goalsForVault(
	ctx context.Context,
	vault Vault,
	statusFilter, assigneeFilter []string,
	now, cutoff time.Time,
) ([]api.GoalResponse, error) {
	items, err := b.ops.List(vault).Execute(
		ctx, vault.Path, vault.Name, vault.GoalsFolder, nil, true, "", "", false,
	)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "list goals for vault %s", vault.Name)
	}

	b.observeRowStateItems(ctx, vault, holdKindGoal, items, now)

	rows := make([]goalRow, 0, len(items))
	for _, item := range items {
		if statusFilter != nil && !hasString(statusFilter, item.Status) {
			continue
		}
		if !assigneeMatches(item.Assignee, assigneeFilter) {
			continue
		}
		row := goalRow{item: item}
		if item.Status == "completed" {
			// The same Done window as tasks, on the goal's `completed:` date
			// (carried as CompletedDate). An undated completed goal is hidden.
			if completedInWindow(item.CompletedDate, now) {
				rows = append(rows, row)
			}
			continue
		}
		visible, upcoming, deferred, err := deferVisibility(ctx, item.DeferDate, now, cutoff)
		if err != nil {
			return nil, err
		}
		if visible {
			row.upcoming = upcoming
			row.deferred = deferred
			rows = append(rows, row)
		}
	}

	goalsFolder := b.goalsFolderName(ctx, vault)

	// One ListPages for the whole vault, exactly as the topic path reads its
	// page-derived fields: neither a goal's `mode:` value nor its `jira:` value
	// is on the list item's own projection in a form the card can badge.
	pageFieldsByGoal := b.goalPageFieldsByGoal(vault)

	// One task-status read for the whole vault: blocker resolution consults it
	// per row, so building it inside the loop would scan the cached task list
	// once per goal.
	statuses := b.taskStatuses(vault.VaultName)

	// One transcript memo per vault: the goal builder derives each row, and
	// rows can share a session, so the memo keeps the vault to one lookup per
	// distinct session instead of one per row per field.
	transcripts := &transcriptMemo{
		probe:  b.transcriptProbe(),
		values: map[string]*libtime.DateTime{},
	}

	responses := make([]api.GoalResponse, 0, len(rows))
	for _, row := range rows {
		response := b.goalResponse(
			ctx, vault, row, goalsFolder,
			statuses, transcripts,
			pageFieldsByGoal[row.item.Name],
		)
		response.HoldReason = b.holdFor(vault, holdKindGoal, row.item.Name)
		if response.Flag {
			response.FlaggedState = b.flaggedStateFor(
				vault, holdKindGoal, row.item.Name, row.item.ClaudeSessionID,
			)
		}
		responses = append(responses, response)
	}
	return responses, nil
}

// goalPageFieldsByGoal returns each goal's `mode:` and `jira:` values from the
// vault-api source, keyed by the page name. The vault-api goal item carries both,
// so the board no longer reads pages for them.
func (b *board) goalPageFieldsByGoal(vault Vault) map[string]pageKeyFields {
	byName := map[string]pageKeyFields{}
	if b.source == nil {
		return byName
	}
	for _, g := range b.source.Goals(vault.VaultName) {
		byName[g.Title] = pageKeyFields{
			mode:       stringPtrOrNil(g.Mode),
			jira:       g.Jira,
			running:    g.Running,
			runningSet: g.RunningSet,
		}
	}
	return byName
}

// stringPtrOrNil returns a pointer to s, or nil when s is empty, so an absent
// frontmatter value serialises as null rather than "".
func stringPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (b *board) goalResponse(
	ctx context.Context,
	vault Vault,
	row goalRow,
	goalsFolder string,
	statuses map[string]string,
	transcripts *transcriptMemo,
	fields pageKeyFields,
) api.GoalResponse {
	item := row.item

	blockers := b.uncompletedBlockers(statuses, item.BlockedBy)
	if blockers == nil {
		blockers = []string{}
	}

	// Select one probe per row exactly as deriveTaskRow does: a finished or
	// unbound goal costs no wrapper call.
	var probe activity.TranscriptMtimeGetter = transcripts.TranscriptMtime
	if finishedStatuses[item.Status] || item.ClaudeSessionID == "" {
		probe = noTranscriptProbe
	}

	rowState := b.cachedRowStateFields(vault, holdKindGoal, item.Name)

	return api.GoalResponse{
		ID:                   item.Name,
		Title:                item.Name,
		Status:               &item.Status,
		Phase:                strPtr(item.Phase),
		Priority:             priorityValue(item.Priority),
		ObsidianURL:          obsidianURL(vault.VaultName, goalsFolder+"/"+item.Name+".md"),
		DeferDate:            strPtr(item.DeferDate),
		DeferAt:              deferInstant(item.DeferDate),
		TargetDate:           nil,
		CompletedDate:        strPtr(item.CompletedDate),
		Vault:                vault.Name,
		ClaudeSessionID:      strPtr(item.ClaudeSessionID),
		ClaudeSessionHost:    strPtr(item.ClaudeSessionHost),
		ClaudeSessionStarted: b.sessionStarted(vault.Name, item.Name),
		Assignee:             strPtr(item.Assignee),
		BlockedBy:            item.BlockedBy,
		Blocked:              len(blockers) > 0,
		Blockers:             blockers,
		Upcoming:             row.upcoming,
		Deferred:             row.deferred,
		Flag:                 item.Flag,
		FlagSetBy:            item.FlagSetBy,
		Stopped:              item.Stopped,
		ActivityDate: dateTimeString(activity.ComputeActivityDateWith(
			ctx,
			probe,
			parseDateTime(item.ModifiedDate),
			item.ClaudeSessionID,
		)),
		SessionState:      rowState.sessionState,
		SessionType:       rowState.sessionType,
		JumpPane:          rowState.jumpPane,
		Detachable:        rowState.detachable,
		SessionStateStale: rowState.sessionStateStale,
		Mode:              fields.mode,
		Jira:              fields.jira,
		Running:           fields.running,
		RunningSet:        fields.runningSet,
	}
}

// goalsFolderName returns the vault's first Goals folder name as vault-api
// reports it, falling back to the Python constant when the service cannot
// answer. The board reads it from vault-api rather than listing the vault root
// itself: vault-api is the one process that indexes the vault, and a second
// directory read here was the board's only remaining reason to touch the tree.
func (b *board) goalsFolderName(ctx context.Context, vault Vault) string {
	if b.source == nil {
		return fallbackGoalsFolder
	}
	client := b.source.Client()
	if client == nil {
		return fallbackGoalsFolder
	}
	folders, err := client.Folders(ctx, vault.VaultName)
	if err != nil {
		return fallbackGoalsFolder
	}
	return folders.GoalsFolder(fallbackGoalsFolder)
}
