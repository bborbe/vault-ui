// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/google/uuid"

	"github.com/bborbe/vault-ui/pkg/activity"
	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/session"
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

	registryIDs := b.signals.RegistrySessionIDs(ctx)
	seenIDs := b.signals.SeenSessionIDs(ctx)
	seenLocalIDs := b.signals.SeenLocalSessionIDs(ctx)
	seenLocations := b.signals.SeenLocations(ctx)
	liveIDsUnknown := !b.signals.LiveIDsKnown()
	resumeIDs := b.signals.ResumeSessionIDs(ctx)

	responses := make([]api.GoalResponse, 0, len(selected))
	for _, vault := range selected {
		rows, rowErr := b.goalsForVault(
			ctx, vault, statusFilter, assigneeFilter, now, cutoff,
			registryIDs, seenIDs, resumeIDs, seenLocalIDs, seenLocations, liveIDsUnknown,
		)
		if rowErr != nil {
			return nil, rowErr
		}
		responses = append(responses, rows...)
	}

	if query.SessionLive {
		live := make([]api.GoalResponse, 0, len(responses))
		for _, response := range responses {
			if response.SessionState != nil && *response.SessionState == string(session.SessionStateLive) {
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
	registryIDs, seenIDs, resumeIDs []string,
	seenLocalIDs map[string]struct{},
	seenLocations map[string]string,
	liveIDsUnknown bool,
) ([]api.GoalResponse, error) {
	items, err := b.ops.List(vault).Execute(
		ctx, vault.Path, vault.Name, vault.GoalsFolder, nil, true, "", "",
	)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "list goals for vault %s", vault.Name)
	}
	b.registerRowSessionIDs(ctx, "goals:"+vault.VaultName, openRowSessionIDs(items))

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

	// One transcript memo per vault: the goal builder classifies each row, and
	// rows can share a session, so the memo keeps the vault to one lookup per
	// distinct session instead of one per row per field.
	transcripts := &transcriptMemo{
		probe:    b.transcriptProbe(),
		evidence: b.evidenceProbe(),
		values:   map[string]*libtime.DateTime{},
	}

	responses := make([]api.GoalResponse, 0, len(rows))
	for _, row := range rows {
		response := b.goalResponse(
			ctx, vault, row, goalsFolder,
			registryIDs, seenIDs, resumeIDs, seenLocalIDs, seenLocations, liveIDsUnknown,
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
	b.attachGoalJumpPanes(ctx, responses)
	b.attachGoalSessionTypes(ctx, responses)
	return responses, nil
}

// attachGoalJumpPanes resolves the panes of the live goal rows in one batch and
// stamps each live row's JumpPane, mirroring attachJumpPanes on the task path.
// A nil Panes dependency leaves every row's JumpPane nil, which is the
// feature-inert configuration. Only live rows are resolved: a headless manager
// is live but has no terminal.
func (b *board) attachGoalJumpPanes(ctx context.Context, responses []api.GoalResponse) {
	if b.panes == nil {
		return
	}
	seen := make(map[string]bool, len(responses))
	sessionIDs := make([]string, 0, len(responses))
	for i := range responses {
		sessionID := goalSessionID(responses[i])
		if !goalRowLive(responses[i]) || sessionID == "" || seen[sessionID] {
			continue
		}
		seen[sessionID] = true
		sessionIDs = append(sessionIDs, sessionID)
	}
	if len(sessionIDs) == 0 {
		return
	}
	panes := b.panes.ResolveAll(ctx, sessionIDs)
	for i := range responses {
		if !goalRowLive(responses[i]) {
			continue
		}
		if paneID, ok := panes[goalSessionID(responses[i])]; ok {
			value := paneID
			responses[i].JumpPane = &value
		}
	}
}

// attachGoalSessionTypes stamps each live goal's session type, mirroring
// attachSessionTypes on the task path.
func (b *board) attachGoalSessionTypes(ctx context.Context, responses []api.GoalResponse) {
	sessionIDs := make([]string, 0, len(responses))
	for i := range responses {
		if goalRowLive(responses[i]) {
			sessionIDs = append(sessionIDs, goalSessionID(responses[i]))
		}
	}
	types := b.resolveSessionTypes(ctx, sessionIDs)
	for i := range responses {
		if goalRowLive(responses[i]) {
			responses[i].SessionType = strPtr(types[goalSessionID(responses[i])])
		}
	}
}

// goalRowLive reports whether the response's classified session state is live.
func goalRowLive(response api.GoalResponse) bool {
	return response.SessionState != nil && *response.SessionState == string(session.SessionStateLive)
}

// goalSessionID returns the response's claude session id, or "" when absent.
func goalSessionID(response api.GoalResponse) string {
	if response.ClaudeSessionID == nil {
		return ""
	}
	return *response.ClaudeSessionID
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
	registryIDs, seenIDs, resumeIDs []string,
	seenLocalIDs map[string]struct{},
	seenLocations map[string]string,
	liveIDsUnknown bool,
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
	// unbound goal classifies from the in-memory live sets alone and costs no
	// wrapper call.
	var probe activity.TranscriptMtimeGetter = transcripts.TranscriptMtime
	if finishedStatuses[item.Status] || item.ClaudeSessionID == "" {
		probe = noTranscriptProbe
	}

	var evidence *session.Evidence
	if !finishedStatuses[item.Status] && uuid.Validate(item.ClaudeSessionID) == nil {
		if ev, ok := transcripts.SessionEvidence(ctx, item.ClaudeSessionID); ok {
			evidence = &ev
		}
	}
	params := session.ClassifyParams{
		Now:                 b.clock.Now().UTC(),
		LiveWindow:          session.DefaultLiveWindow,
		ResumeSessionIDs:    resumeIDs,
		RegistrySessionIDs:  registryIDs,
		SeenSessionIDs:      seenIDs,
		SeenLocalSessionIDs: seenLocalIDs,
		SeenLocations:       seenLocations,
		LiveIDsUnknown:      liveIDsUnknown,
		TranscriptMtime:     probe,
		Evidence:            evidence,
	}

	// A goal page records the session serving it in `claude_session_id`, the same field a
	// task uses for the session working it — one id to classify rather than two to
	// combine. It goes through
	// classifySessionID, not ClassifySession directly, so a malformed (non-UUID) id
	// reads indeterminate instead of being probed.
	ownState, ownReason := classifySessionID(ctx, item.ClaudeSessionID, params)
	var location *string
	if ownState == session.SessionStateLive {
		location = liveLocationPtr(ownState, b.signals.RegistryLocation(ctx, item.ClaudeSessionID))
	}

	return api.GoalResponse{
		ID:                   item.Name,
		Title:                item.Name,
		Status:               &item.Status,
		Phase:                strPtr(item.Phase),
		Priority:             priorityValue(item.Priority),
		ObsidianURL:          obsidianURL(vault.VaultName, goalsFolder+"/"+item.Name+".md"),
		DeferDate:            strPtr(item.DeferDate),
		TargetDate:           nil,
		CompletedDate:        strPtr(item.CompletedDate),
		Vault:                vault.Name,
		ClaudeSessionID:      strPtr(item.ClaudeSessionID),
		ClaudeSessionStarted: b.sessionStarted(vault.Name, item.Name),
		Assignee:             strPtr(item.Assignee),
		BlockedBy:            item.BlockedBy,
		Blocked:              len(blockers) > 0,
		Blockers:             blockers,
		Upcoming:             row.upcoming,
		Deferred:             row.deferred,
		Flag:                 item.Flag,
		Stopped:              b.stoppedFor(item),
		ActivityDate: dateTimeString(activity.ComputeActivityDateWith(
			ctx,
			probe,
			parseDateTime(item.ModifiedDate),
			item.ClaudeSessionID,
		)),
		SessionState:  sessionStatePtr(ownState),
		SessionReason: sessionReasonPtr(ownReason),
		Location:      location,
		Mode:          fields.mode,
		Jira:          fields.jira,
		Running:       fields.running,
		RunningSet:    fields.runningSet,
	}
}

// classifySessionID classifies the session id a goal or a topic page records in
// `claude_session_id`. An empty id is none. A malformed (non-UUID) id cannot be
// proven dead, so it is indeterminate rather than probed: the card suppresses
// Resume instead of offering it.
func classifySessionID(
	ctx context.Context,
	sessionID string,
	params session.ClassifyParams,
) (session.SessionState, session.Reason) {
	if sessionID == "" {
		return session.SessionStateNone, session.ReasonNone
	}
	if err := uuid.Validate(sessionID); err != nil {
		return session.SessionStateIndeterminate, session.ReasonMalformedID
	}
	params.SessionID = sessionID
	return session.ClassifySession(ctx, params)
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
