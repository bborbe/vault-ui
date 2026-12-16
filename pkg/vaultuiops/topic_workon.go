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

// NewTopicWorkOn creates a new topic work-on operation.
func NewTopicWorkOn(
	topicStorage storage.TopicStorage,
	currentDateTime libtime.CurrentDateTime,
	uuidGenerator func() string,
	sessionAdapter SessionAdapter,
) ops.TopicWorkOnOperation {
	return &topicWorkOnOperation{
		topicStorage:    topicStorage,
		currentDateTime: currentDateTime,
		uuidGenerator:   uuidGenerator,
		sessionAdapter:  sessionAdapter,
	}
}

type topicWorkOnOperation struct {
	topicStorage    storage.TopicStorage
	currentDateTime libtime.CurrentDateTime
	uuidGenerator   func() string
	sessionAdapter  SessionAdapter
}

// Execute marks a topic as in_progress, assigns it, and starts or resumes a Claude session.
// Unlike task work-on, topics have no daily-note update. The only phase it moves is the
// entry out of the approval inbox: an operator-flagged `todo` topic advances to
// `planning`, with no approved_by / approved_at write — the flag is the approval
// (operator ruling 2026-11-15). An unflagged `todo` topic is left where it is, exactly
// as before; this verb has never refused a row and does not start now.
func (o *topicWorkOnOperation) Execute(
	ctx context.Context,
	vaultPath string,
	topicName string,
	assignee string,
	vaultName string,
	isInteractive bool,
	sessionDir string,
	vault *config.Vault,
) (ops.MutationResult, error) {
	var warnings []string

	topic, err := o.topicStorage.FindTopicByName(ctx, vaultPath, topicName)
	if err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(ctx, err, "find topic")
	}

	// The status goes through SetField rather than a validating setter: prompt 1
	// defines only two plain string constants for topics, so there is no enum to
	// validate against and a page carrying a non-canonical prior status stays workable.
	if err := topic.SetField(ctx, "status", domain.TopicStatusInProgress); err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(ctx, err, "set status")
	}

	// The approval inbox: an operator-flagged topic is already approved, so it enters
	// planning here and nothing writes approved_by / approved_at. An unflagged row is
	// left untouched — `topic approve` stays its only way out.
	if phase := topic.Phase(); phase != nil && *phase == domain.TopicPhaseTodo &&
		operatorFlagAdmits(topic.Get("flag"), topic.GetString("flag_set_by")) {
		topic.SetPhase(domain.TopicPhasePlanning.Ptr())
	}

	if w, err := applyTopicAssigneeMatrix(ctx, topic, assignee); err != nil {
		return ops.MutationResult{Success: false, Error: err.Error()}, err
	} else if w != "" {
		warnings = append(warnings, w)
	}

	if err := o.topicStorage.WriteTopic(ctx, topic); err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(ctx, err, "write topic")
	}

	hadSession := topic.GetField("claude_session_id") != ""
	sessionID, sessionErr := o.handleClaudeSession(ctx, topic, vaultPath, sessionDir, vault, isInteractive)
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
			return ops.MutationResult{Success: false, Name: topic.Name, Vault: vaultName, Warnings: warnings, SessionID: sessionID, Error: sessionErr.Error()},
				errors.Wrap(ctx, sessionErr, "start work-on session")
		}
	}

	if isInteractive && o.sessionAdapter != nil && sessionID != "" {
		return o.resumeInteractive(
			ctx, vault, topic, vaultName, vaultPath, sessionDir, sessionID, warnings, hadSession,
		)
	}

	return ops.MutationResult{
		Success:   true,
		Name:      topic.Name,
		Vault:     vaultName,
		Warnings:  warnings,
		SessionID: sessionID,
	}, nil
}

// resumeInteractive sends the topic's interactive continuation through the wrapper.
// A row that already carried a recorded session id is resumed first; a fresh
// interactive start already spawned its child, so only the continuation is sent
// (the wrapper refuses a resume of a live child).
func (o *topicWorkOnOperation) resumeInteractive(
	ctx context.Context,
	vault *config.Vault,
	topic *domain.Topic,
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
		Name:      topic.Name,
		Vault:     vaultName,
		Warnings:  warnings,
		SessionID: sessionID,
	}
	if hadSession {
		if err := o.sessionAdapter.ResumeSession(
			ctx, sessionID, sessionDir, topic.Name, sessionRoleManager, launcher,
		); err != nil {
			return result, errors.Wrap(ctx, err, "resume interactive topic session")
		}
	}
	continuation := fmt.Sprintf(`%s "%s"`, vault.GetWorkOnGoalCommand(), topic.FilePath)
	if err := o.sessionAdapter.SendMessage(ctx, sessionID, continuation); err != nil {
		return result, errors.Wrap(ctx, err, "send interactive topic continuation")
	}
	if hadSession {
		startedAt := libtime.DateOrDateTime(o.currentDateTime.Now().Time())
		if _, err := persistTopicSessionID(
			ctx, vaultPath, topic.Name, sessionID, startedAt, o.topicStorage,
		); err != nil {
			return result, errors.Wrap(ctx, err, "persist topic session metrics")
		}
	}
	return result, nil
}

// applyTopicAssigneeMatrix updates the topic's assignee per the blank/equal/different
// rule so `topic work-on` never silently overrides a teammate's assignment.
//
// Returns a warning string when the topic already belongs to a different non-blank
// user (and the assignee is left unchanged); returns "" for the blank and
// already-self-assigned cases. Unlike the goal variant the write goes through
// SetField, which can fail, so the warning is paired with an error return.
func applyTopicAssigneeMatrix(
	ctx context.Context,
	topic *domain.Topic,
	assignee string,
) (string, error) {
	switch existing := topic.GetField("assignee"); existing {
	case "":
		if err := topic.SetField(ctx, "assignee", assignee); err != nil {
			return "", errors.Wrap(ctx, err, "set assignee")
		}
		return "", nil
	case assignee:
		return "", nil
	default:
		return fmt.Sprintf(
			"assignee not updated: topic owned by %s (current user: %s)",
			existing,
			assignee,
		), nil
	}
}

// persistTopicSessionID re-reads the topic from disk and writes back the session id
// according to the ownership rule: it stamps claude_session_id only when the field is
// still empty. The re-read is load-bearing because the topic file is a shared,
// concurrently-written vault file: writing the stale in-memory copy would revert
// concurrent changes. On the fresh-start path it runs before the opening turn is
// sent; on a resume it runs after the resume succeeds.
//
// Another session may claim the page in that window. When the re-read finds a
// different non-empty owner, that claimant keeps the stamp and the binding session is
// recorded in metrics_sessions at the start captured before the spawn, in the same
// single write. When the field already holds the binding id nothing is appended. The
// append rule deliberately differs from the task path: an uncontended topic bind adds
// no metrics_sessions entry.
//
// On failure it returns an empty id, never the one it was handed. The id is the Vault
// UI's signal that Resume will work; reporting an id whose write did not land would
// advertise a session that is not on disk. On success it returns the binding session id
// in every case — never the stored owner — because a caller that lost the race resumes
// its own session by design.
func persistTopicSessionID(
	ctx context.Context,
	vaultPath string,
	topicName string,
	sessionID string,
	startedAt libtime.DateOrDateTime,
	topicStorage storage.TopicStorage,
) (string, error) {
	refreshed, err := topicStorage.FindTopicByName(ctx, vaultPath, topicName)
	if err != nil {
		return "", errors.Wrap(ctx, err, "re-read topic after claude session")
	}
	switch stored := refreshed.GetField("claude_session_id"); stored {
	case "":
		if err := refreshed.SetField(ctx, "claude_session_id", sessionID); err != nil {
			return "", errors.Wrap(ctx, err, "save session id to topic")
		}
	case sessionID:
		// The binding session already owns the page; nothing to record.
	default:
		refreshed.AppendMetricsSession(domain.MetricsSession{
			SessionID: sessionID,
			StartedAt: startedAt,
		})
	}
	if err := topicStorage.WriteTopic(ctx, refreshed); err != nil {
		return "", errors.Wrap(ctx, err, "save session id to topic")
	}
	return sessionID, nil
}

// handleClaudeSession starts or resumes the Claude session for the topic.
//
// Fresh start: the wrapper spawns the child and returns its minted id; the id is
// persisted through persistTopicSessionID BEFORE the opening turn is sent. A failed
// spawn persists nothing; a failure after the spawn keeps the id.
//
// Resume: the recorded id is resumed and the opening turn sent; a failed resume or
// message keeps the recorded id, and a successful resume re-applies the ownership
// rule (stamp only when empty, append metrics only on a contested page).
func (o *topicWorkOnOperation) handleClaudeSession(
	ctx context.Context,
	topic *domain.Topic,
	vaultPath string,
	sessionDir string,
	vault *config.Vault,
	isInteractive bool,
) (string, error) {
	launcher := vault.GetClaudeScript()
	// The bootstrap always runs headless `claude --print`, which cannot answer
	// AskUserQuestion; --non-interactive tells the work-on command to take safe
	// defaults instead of prompting (prevents the 5m headless hang).
	//
	// There is no topic-specific slash command: the spec's Non-goals keep the topic
	// slash-command ladder out of scope, so the goal work-on command is reused.
	prompt := fmt.Sprintf(`%s "%s" --non-interactive`, vault.GetWorkOnGoalCommand(), topic.FilePath)
	if existing := topic.GetField("claude_session_id"); existing != "" {
		if isInteractive {
			return existing, nil
		}
		if o.sessionAdapter == nil {
			return "", errors.Errorf(
				ctx, "session adapter unavailable: cannot resume session %s", existing,
			)
		}
		slog.Info("resuming claude session", "topic", topic.Name, "session", existing)
		if err := o.sessionAdapter.ResumeSession(
			ctx, existing, sessionDir, topic.Name, sessionRoleManager, launcher,
		); err != nil {
			return existing, errors.Wrap(ctx, err, "resume claude session")
		}
		if err := o.sessionAdapter.SendMessage(ctx, existing, prompt); err != nil {
			return existing, errors.Wrap(ctx, err, "send work-on prompt")
		}
		startedAt := libtime.DateOrDateTime(o.currentDateTime.Now().Time())
		sessionID, err := persistTopicSessionID(
			ctx, vaultPath, topic.Name, existing, startedAt, o.topicStorage,
		)
		return sessionID, err
	}
	if o.sessionAdapter == nil {
		return "", ops.ErrStarterUnavailable
	}
	slog.Info("starting claude session", "topic", topic.Name)
	sessionID, err := o.sessionAdapter.StartSession(
		ctx, sessionDir, topic.Name, sessionRoleManager, launcher,
	)
	if err != nil {
		// A failed spawn persisted nothing, so there is nothing to undo.
		return "", errors.Wrap(ctx, err, "start claude session")
	}
	startedAt := libtime.DateOrDateTime(o.currentDateTime.Now().Time())
	if _, err := persistTopicSessionID(
		ctx, vaultPath, topic.Name, sessionID, startedAt, o.topicStorage,
	); err != nil {
		return sessionID, errors.Wrap(ctx, err, "persist topic session after spawn")
	}
	if err := o.sessionAdapter.SendMessage(ctx, sessionID, prompt); err != nil {
		// Keep the persisted id: the wrapper spawned the child.
		return sessionID, errors.Wrap(ctx, err, "send work-on prompt")
	}
	return sessionID, nil
}
