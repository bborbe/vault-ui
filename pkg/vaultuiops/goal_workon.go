// Copyright (c) 2025 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultuiops

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"

	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/bborbe/vault-cli/pkg/storage"
)

// NewGoalWorkOn creates a new goal work-on operation.
func NewGoalWorkOn(
	goalStorage storage.GoalStorage,
	currentDateTime libtime.CurrentDateTime,
	uuidGenerator func() string,
	sessionAdapter SessionAdapter,
) ops.GoalWorkOnOperation {
	return &goalWorkOnOperation{
		goalStorage:     goalStorage,
		currentDateTime: currentDateTime,
		uuidGenerator:   uuidGenerator,
		sessionAdapter:  sessionAdapter,
	}
}

type goalWorkOnOperation struct {
	goalStorage     storage.GoalStorage
	currentDateTime libtime.CurrentDateTime
	uuidGenerator   func() string
	sessionAdapter  SessionAdapter
}

// Execute marks a goal as in_progress, assigns it, and starts or resumes a Claude session.
// Unlike task work-on, goals have no daily-note update. The only phase it moves is the
// entry out of the approval inbox: an operator-flagged `todo` goal advances to
// `planning`, with no approved_by / approved_at write — the flag is the approval
// (operator ruling 2026-11-15). An unflagged `todo` goal is left where it is, exactly
// as before; this verb has never refused a row and does not start now.
func (g *goalWorkOnOperation) Execute(
	ctx context.Context,
	vaultPath string,
	goalName string,
	assignee string,
	vaultName string,
	isInteractive bool,
	sessionDir string,
	vault *config.Vault,
) (ops.MutationResult, error) {
	var warnings []string

	goal, err := g.goalStorage.FindGoalByName(ctx, vaultPath, goalName)
	if err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(
			ctx,
			err,
			"find goal",
		)
	}

	if err := goal.SetStatus(domain.GoalStatusInProgress); err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(
			ctx,
			err,
			"set goal status",
		)
	}

	// The approval inbox: an operator-flagged goal is already approved, so it enters
	// planning here and nothing writes approved_by / approved_at. An unflagged row is
	// left untouched — `goal approve` stays its only way out.
	advanceFlaggedGoalPhaseIfEntering(goal)

	if w := applyGoalAssigneeMatrix(goal, assignee); w != "" {
		warnings = append(warnings, w)
	}

	if err := g.goalStorage.WriteGoal(ctx, goal); err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(
			ctx,
			err,
			"write goal",
		)
	}

	hadSession := goal.ClaudeSessionID() != ""
	sessionID, sessionErr := g.handleClaudeSession(ctx, goal, vaultPath, sessionDir, vault, isInteractive)
	if sessionErr != nil {
		if errors.Is(sessionErr, ops.ErrStarterUnavailable) {
			// Soft failure — claude binary missing. Spec 014 Failure Modes table:
			// "Unchanged". Keep as warning, continue, CLI exits 0.
			warning := fmt.Sprintf("claude session: %v", sessionErr)
			warnings = append(warnings, warning)
			slog.Warn("workon warning", "warning", warning)
		} else {
			// Not logged here — see the note in workon.go sessionFailureResult: the
			// error is returned and printed, and a second stack-carrying copy on stderr
			// buries the child's reason in vault-ui's banner.
			return ops.MutationResult{Success: false, Name: goal.Name, Vault: vaultName, Warnings: warnings, SessionID: sessionID, Error: sessionErr.Error()},
				errors.Wrap(ctx, sessionErr, "start work-on session")
		}
	}

	if isInteractive && g.sessionAdapter != nil && sessionID != "" {
		return g.resumeInteractive(
			ctx, vault, goal, vaultName, vaultPath, sessionDir, sessionID, warnings, hadSession,
		)
	}

	return ops.MutationResult{
		Success:   true,
		Name:      goal.Name,
		Vault:     vaultName,
		Warnings:  warnings,
		SessionID: sessionID,
	}, nil
}

// resumeInteractive sends the goal's interactive continuation through the wrapper.
// A row that already carried a recorded session id is resumed first; a fresh
// interactive start already spawned its child, so only the continuation is sent
// (the wrapper refuses a resume of a live child).
func (g *goalWorkOnOperation) resumeInteractive(
	ctx context.Context,
	vault *config.Vault,
	goal *domain.Goal,
	vaultName string,
	vaultPath string,
	sessionDir string,
	sessionID string,
	warnings []string,
	hadSession bool,
) (ops.MutationResult, error) {
	launcher := vault.GetClaudeScript()
	result := ops.MutationResult{
		Success:   true,
		Name:      goal.Name,
		Vault:     vaultName,
		Warnings:  warnings,
		SessionID: sessionID,
	}
	if hadSession {
		if err := g.sessionAdapter.ResumeSession(
			ctx, sessionID, sessionDir, goal.Name, sessionRoleManager, launcher,
		); err != nil {
			return result, errors.Wrap(ctx, err, "resume interactive goal session")
		}
	}
	continuation := fmt.Sprintf(`%s "%s"`, vault.GetWorkOnGoalCommand(), goal.FilePath)
	if err := g.sessionAdapter.SendMessage(ctx, sessionID, continuation); err != nil {
		return result, errors.Wrap(ctx, err, "send interactive goal continuation")
	}
	if hadSession {
		startedAt := libtime.DateOrDateTime(g.currentDateTime.Now().Time())
		if _, err := persistGoalSessionID(
			ctx, vaultPath, goal.Name, sessionID, startedAt, g.goalStorage,
		); err != nil {
			return result, errors.Wrap(ctx, err, "persist goal session metrics")
		}
	}
	return result, nil
}

// advanceFlaggedGoalPhaseIfEntering moves an operator-flagged goal out of the
// approval inbox, and only that.
//
// An operator-set flag IS the approval (operator ruling 2026-11-15), so a `todo`
// goal carrying one enters `planning` with no `approved_by` / `approved_at` write —
// the same contract `task work-on` has honoured since that ruling. Every other row
// is left exactly where it is: an unflagged `todo` goal still leaves only through
// `goal approve`, and a goal past `planning` is never moved.
func advanceFlaggedGoalPhaseIfEntering(goal *domain.Goal) {
	phase := goal.Phase()
	if phase == nil || *phase != domain.GoalPhaseTodo {
		return
	}
	if !operatorFlagAdmits(goal.Get("flag"), goal.GetString("flag_set_by")) {
		return
	}
	goal.SetPhase(domain.GoalPhasePlanning.Ptr())
}

// applyGoalAssigneeMatrix updates the goal's assignee per the blank/equal/different rule
// so `goal work-on` never silently overrides a teammate's assignment.
//
// Returns a warning string when the goal already belongs to a different non-blank
// user (and the assignee is left unchanged); returns "" for the blank and
// already-self-assigned cases.
func applyGoalAssigneeMatrix(goal *domain.Goal, assignee string) string {
	switch existing := goal.Assignee(); existing {
	case "":
		goal.SetAssignee(assignee)
		return ""
	case assignee:
		return ""
	default:
		return fmt.Sprintf(
			"assignee not updated: goal owned by %s (current user: %s)",
			existing,
			assignee,
		)
	}
}

// persistGoalSessionID re-reads the goal from disk and writes back the session id
// according to the ownership rule: it stamps claude_session_id only when the field is
// still empty. The re-read is load-bearing because the goal file is a shared,
// concurrently-written vault file: writing the stale in-memory copy would revert
// concurrent changes. On the fresh-start path it runs before the opening turn is
// sent; on a resume it runs after the resume succeeds.
//
// Another session may claim the page in that window. When the re-read finds a
// different non-empty owner, that claimant keeps the stamp and the binding session is
// recorded in metrics_sessions at the start captured before the spawn, in the same
// single write. When the field already holds the binding id nothing is appended. The
// append rule deliberately differs from the task path: an uncontended goal bind adds
// no metrics_sessions entry.
//
// On failure it returns an empty id, never the one it was handed. The id is the Vault
// UI's signal that Resume will work; reporting an id whose write did not land would
// advertise a session that is not on disk. On success it returns the binding session id
// in every case — never the stored owner — because a caller that lost the race resumes
// its own session by design.
func persistGoalSessionID(
	ctx context.Context,
	vaultPath string,
	goalName string,
	sessionID string,
	startedAt libtime.DateOrDateTime,
	goalStorage storage.GoalStorage,
) (string, error) {
	refreshed, err := goalStorage.FindGoalByName(ctx, vaultPath, goalName)
	if err != nil {
		return "", errors.Wrap(ctx, err, "re-read goal after claude session")
	}
	switch stored := refreshed.ClaudeSessionID(); stored {
	case "":
		refreshed.SetClaudeSessionID(sessionID)
	case sessionID:
		// The binding session already owns the page; nothing to record.
	default:
		refreshed.AppendMetricsSession(domain.MetricsSession{
			SessionID: sessionID,
			StartedAt: startedAt,
		})
	}
	if err := goalStorage.WriteGoal(ctx, refreshed); err != nil {
		return "", errors.Wrap(ctx, err, "save session id to goal")
	}
	return sessionID, nil
}

// handleClaudeSession starts or resumes the Claude session for the goal.
//
// Fresh start: the wrapper spawns the child and returns its minted id; the id is
// persisted through persistGoalSessionID BEFORE the opening turn is sent. A failed
// spawn persists nothing; a failure after the spawn keeps the id.
//
// Resume: the recorded id is resumed and the opening turn sent; a failed resume or
// message keeps the recorded id, and a successful resume re-applies the ownership
// rule (stamp only when empty, append metrics only on a contested page).
func (g *goalWorkOnOperation) handleClaudeSession(
	ctx context.Context,
	goal *domain.Goal,
	vaultPath string,
	sessionDir string,
	vault *config.Vault,
	isInteractive bool,
) (string, error) {
	launcher := vault.GetClaudeScript()
	// The bootstrap always runs headless `claude --print`, which cannot answer
	// AskUserQuestion; --non-interactive tells the work-on command to take safe
	// defaults instead of prompting (prevents the 5m headless hang).
	prompt := fmt.Sprintf(`%s "%s" --non-interactive`, vault.GetWorkOnGoalCommand(), goal.FilePath)
	if existing := goal.ClaudeSessionID(); existing != "" {
		if isInteractive {
			return existing, nil
		}
		if g.sessionAdapter == nil {
			return "", errors.Errorf(
				ctx, "session adapter unavailable: cannot resume session %s", existing,
			)
		}
		slog.Info("resuming claude session", "goal", goal.Name, "session", existing)
		if err := g.sessionAdapter.ResumeSession(
			ctx, existing, sessionDir, goal.Name, sessionRoleManager, launcher,
		); err != nil {
			return existing, errors.Wrap(ctx, err, "resume claude session")
		}
		if err := g.sessionAdapter.SendMessage(ctx, existing, prompt); err != nil {
			return existing, errors.Wrap(ctx, err, "send work-on prompt")
		}
		startedAt := libtime.DateOrDateTime(g.currentDateTime.Now().Time())
		sessionID, err := persistGoalSessionID(
			ctx, vaultPath, goal.Name, existing, startedAt, g.goalStorage,
		)
		return sessionID, err
	}
	if g.sessionAdapter == nil {
		return "", ops.ErrStarterUnavailable
	}
	slog.Info("starting claude session", "goal", goal.Name)
	sessionID, err := g.sessionAdapter.StartSession(
		ctx, sessionDir, goal.Name, sessionRoleManager, launcher,
	)
	if err != nil {
		// A failed spawn persisted nothing, so there is nothing to undo.
		return "", errors.Wrap(ctx, err, "start claude session")
	}
	startedAt := libtime.DateOrDateTime(g.currentDateTime.Now().Time())
	if _, err := persistGoalSessionID(
		ctx, vaultPath, goal.Name, sessionID, startedAt, g.goalStorage,
	); err != nil {
		return sessionID, errors.Wrap(ctx, err, "persist goal session after spawn")
	}
	if err := g.sessionAdapter.SendMessage(ctx, sessionID, prompt); err != nil {
		// Keep the persisted id: the wrapper spawned the child.
		return sessionID, errors.Wrap(ctx, err, "send work-on prompt")
	}
	return sessionID, nil
}
