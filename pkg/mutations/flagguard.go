// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"

	"github.com/bborbe/vault-cli/pkg/domain"

	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// phasePastTodo reports whether a phase is at or beyond planning, mirroring
// vault-api's own predicate (pkg/rules/rules.go phasePastTodo): an unset and an
// unknown phase are both not past todo, because a task without a phase has
// never been approved either.
func phasePastTodo(phase string) bool {
	switch domain.TaskPhase(phase) {
	case domain.TaskPhasePlanning,
		domain.TaskPhaseExecution,
		domain.TaskPhaseInProgress,
		domain.TaskPhaseAIReview,
		domain.TaskPhaseHumanReview,
		domain.TaskPhaseDone:
		return true
	case domain.TaskPhaseTodo:
		return false
	}
	return false
}

// flagPhaseGuard refuses a task flag write whose composed status promotion
// vault-api will refuse. A truthy flag promotes a task parked at next, backlog
// or the legacy todo alias to in_progress (fieldwrite.promoteStatusOnFlag), and
// vault-api refuses that edge while the phase is not past todo — so answering
// 409 here keeps the refusal on the request path, beside the phase route's own
// guards, instead of in an asynchronous write_failed frame minutes later. A row
// the read cannot resolve, or one whose status composes no promotion at all, is
// left to the write, which reports its own failure.
//
// The status set mirrors promoteStatusOnFlag's switch. TaskDetail.Status is
// already normalized, so a raw todo arrives as next; the todo case is kept as a
// defensive mirror of the promotion's own predicate, not as a live path.
func (s *service) flagPhaseGuard(
	ctx context.Context, resolved vaultconfig.Vault, taskID string,
) *HTTPError {
	task, err := s.opsForVault(resolved).Show.Execute(
		ctx, resolved.Path, resolved.Name, taskID,
	)
	if err != nil {
		return nil
	}
	if phasePastTodo(task.Phase) {
		return nil
	}
	switch domain.TaskStatus(task.Status) {
	case domain.TaskStatusNext, domain.TaskStatusBacklog, domain.TaskStatusTodo:
	default:
		return nil
	}
	return newHTTPError(
		409,
		"approval_required: refusing status transition \""+task.Status+
			"\" -> \"in_progress\" while phase is \""+task.Phase+
			"\": a task enters \"in_progress\" only after approval; "+
			"use POST /api/v1/tasks/{id}/approve",
	)
}
