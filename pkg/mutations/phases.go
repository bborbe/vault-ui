// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/ops"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// phaseApprover resolves the identity recorded as approved_by on a goal's or
// topic's approval. A task resolves it inside its own approve operation; goals
// and topics take the same configured current user, falling back to the
// operator role when none is configured — neither kind requires an owner, so
// there is no one else to name.
func (s *service) phaseApprover(ctx context.Context) string {
	cfg, err := s.deps.Config.Load(ctx)
	if err != nil || cfg.CurrentUser == "" {
		return "operator"
	}
	return cfg.CurrentUser
}

// isInboxPhase reports whether an item's phase is the approval inbox.
//
// An absent phase is the inbox for an open item: the board renders such a card in
// its Todo column, and it has never been approved, so the drag to Planning must
// run the approval rather than a plain phase write. A finished row is not the
// inbox even with no phase, because approving it would pair a terminal status with
// a planning phase — the pair vault-cli's phase-regression check refuses.
//
// A literal "todo" keeps its previous behaviour for every status, so this widens
// the inbox and never narrows it.
//
// It is consulted for tasks only. A goal or topic with no phase is written by the
// plain set path — vault-cli's entity setter explicitly exempts a missing phase
// key — and its approve operation still requires a literal todo, so widening the
// inbox there would turn a working drag into a refused approval.
func isInboxPhase(phase, status string) bool {
	if phase == "todo" {
		return true
	}
	return phase == "" && !isTerminalStatus(status)
}

// isTerminalStatus reports whether a page status is completed or aborted.
func isTerminalStatus(status string) bool {
	return status == string(domain.GoalStatusCompleted) ||
		status == string(domain.GoalStatusAborted)
}

// phaseTarget is one kind's phase-writing operations. The per-kind fork lives
// here and nowhere else — UpdatePhase's write body is shared by all three, the
// same shape UpdateFlag already uses.
//
// read reports the item's current phase and status so the write can decide two
// things: whether the move is the operator's approval (todo → planning), and
// whether the paired status write must preserve a hold. A failed read leaves
// both empty, which the write treats the way the task-only route always has —
// no approval branch, and a status write that promotes to in_progress.
type phaseTarget struct {
	read      func(ctx context.Context) (phase, status string, err error)
	setPhase  func(ctx context.Context, value string) error
	setStatus func(ctx context.Context, value string) error
	approve   func(ctx context.Context, answers []domain.OpenAnswer) error
	written   func(context.Context)
}

// phaseTargetFor resolves a kind to its phase operations. The second result is
// false for a kind the board does not serve.
func (s *service) phaseTargetFor(vault vaultconfig.Vault, kind, itemID string) (phaseTarget, bool) {
	set := s.opsForVault(vault)
	switch kind {
	case "task":
		return phaseTarget{
			read: func(ctx context.Context) (string, string, error) {
				task, err := set.Show.Execute(ctx, vault.Path, vault.Name, itemID)
				if err != nil {
					return "", "", err
				}
				return task.Phase, task.Status, nil
			},
			setPhase: func(ctx context.Context, value string) error {
				return set.SetField.Execute(
					ctx, vault.Path, itemID, "phase", value, "", "", "", false,
				)
			},
			setStatus: func(ctx context.Context, value string) error {
				return set.SetField.Execute(
					ctx, vault.Path, itemID, "status", value, "", "", "", false,
				)
			},
			approve: func(ctx context.Context, answers []domain.OpenAnswer) error {
				return s.approveTask(ctx, vault, set, itemID, answers)
			},
			written: s.taskWritten(vault, itemID),
		}, true
	case "goal":
		return phaseTarget{
			read:     entityPhaseReader(set.GoalShow, vault.Path, vault.Name, itemID),
			setPhase: entityPhaseSetter(set.GoalSet, vault.Path, itemID),
			setStatus: func(ctx context.Context, value string) error {
				return set.GoalSet.Execute(ctx, vault.Path, itemID, "status", value, "", "", "")
			},
			approve: func(ctx context.Context, _ []domain.OpenAnswer) error {
				_, err := set.GoalApprove.Execute(
					ctx, vault.Path, itemID, vault.Name, s.phaseApprover(ctx),
				)
				return errors.Wrap(ctx, err, "approve goal")
			},
			written: s.goalWritten(vault, itemID),
		}, true
	case "topic":
		return phaseTarget{
			read:     entityPhaseReader(set.TopicShow, vault.Path, vault.Name, itemID),
			setPhase: entityPhaseSetter(set.TopicSet, vault.Path, itemID),
			setStatus: func(ctx context.Context, value string) error {
				return set.TopicSet.Execute(ctx, vault.Path, itemID, "status", value, "", "", "")
			},
			approve: func(ctx context.Context, _ []domain.OpenAnswer) error {
				_, err := set.TopicApprove.Execute(
					ctx, vault.Path, itemID, vault.Name, s.phaseApprover(ctx),
				)
				return errors.Wrap(ctx, err, "approve topic")
			},
			written: s.topicWritten(vault, itemID),
		}, true
	}
	return phaseTarget{}, false
}

// entityPhaseReader adapts a goal's or topic's show operation to the read slot:
// the entity result carries its frontmatter as a field map rather than a typed
// struct, so the phase and status come out by key.
func entityPhaseReader(
	show ops.EntityShowOperation, vaultPath, vaultName, itemID string,
) func(ctx context.Context) (string, string, error) {
	return func(ctx context.Context) (string, string, error) {
		entity, err := show.Execute(ctx, vaultPath, vaultName, itemID)
		if err != nil {
			return "", "", err
		}
		return entity.Fields["phase"], entity.Fields["status"], nil
	}
}

// entityPhaseSetter adapts a goal's or topic's set operation to the phase write
// slot.
func entityPhaseSetter(
	set ops.EntitySetOperation, vaultPath, itemID string,
) func(ctx context.Context, value string) error {
	return func(ctx context.Context, value string) error {
		return set.Execute(ctx, vaultPath, itemID, "phase", value, "", "", "")
	}
}

// UpdatePhase queues an item's phase update, then its status to match. The
// route answers 202 before the vault is written.
//
// Kind selects the frontmatter operation family — "task", "goal" or "topic" —
// and every kind shares one write body; the per-kind fork lives only in
// phaseTargetFor. The board's drag gesture is the same for all three, so the
// write is too.
//
// The one exception is the todo → planning move, which is the operator's
// approval and has its own command per kind: it runs the kind's approve
// operation instead of writing phase and status by hand. Only a task carries
// open questions, so only a task's approval records answers; a goal or topic
// request carrying answers is refused rather than silently dropping them.
func (s *service) UpdatePhase(
	ctx context.Context, kind, vault, itemID string, req api.UpdatePhaseRequest,
) (api.PhaseUpdateResponse, error) {
	if kind == "" {
		kind = "task"
	}
	if guard := requireSafeID(itemID, kind+"_id"); guard != nil {
		return api.PhaseUpdateResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.PhaseUpdateResponse{}, err
	}
	if !ok {
		return api.PhaseUpdateResponse{}, newHTTPError(400, unknownVault(vault))
	}
	// Reject an unknown kind before building the op set: the fork below
	// resolves every operation a vault can offer, which an unroutable kind has
	// no use for.
	switch kind {
	case "task", "goal", "topic":
	default:
		return api.PhaseUpdateResponse{}, newHTTPError(400, "unknown kind: "+kind)
	}
	switch kind {
	case "goal":
		if guard := s.requireGoal(ctx, resolved, itemID); guard != nil {
			return api.PhaseUpdateResponse{}, guard
		}
	case "topic":
		if guard := s.requireTopic(ctx, resolved, itemID); guard != nil {
			return api.PhaseUpdateResponse{}, guard
		}
	}
	target, ok := s.phaseTargetFor(resolved, kind, itemID)
	if !ok {
		return api.PhaseUpdateResponse{}, newHTTPError(400, "unknown kind: "+kind)
	}
	if kind == "task" {
		if guard := s.approveOwnerGuard(ctx, resolved, itemID, req.Phase, req.Answers); guard != nil {
			return api.PhaseUpdateResponse{}, guard
		}
	} else if len(req.Answers) > 0 {
		return api.PhaseUpdateResponse{}, newHTTPError(
			400,
			"answers can only be recorded by a task's todo → planning approval; a "+
				kind+" has no open questions",
		)
	}
	write := func(ctx context.Context) error {
		phase, status, readErr := target.read(ctx)
		approves := phase == "todo" || (kind == "task" && isInboxPhase(phase, status))
		if readErr == nil && req.Phase == "planning" && approves {
			if approveErr := target.approve(ctx, req.Answers); approveErr != nil {
				return approveErr
			}
			s.recordPending(resolved, kind, itemID, vaultapi.PendingFields{
				Phase: strPtr(req.Phase),
			})
			return nil
		}
		if setErr := target.setPhase(ctx, req.Phase); setErr != nil {
			return newHTTPError(500, setErr.Error())
		}
		newStatus := ""
		if req.Phase == "done" {
			newStatus = "completed"
		} else {
			currentStatus := ""
			if readErr == nil {
				currentStatus = status
			}
			if currentStatus != "hold" {
				newStatus = "in_progress"
			}
		}
		if newStatus != "" {
			if setErr := target.setStatus(ctx, newStatus); setErr != nil {
				return newHTTPError(500, setErr.Error())
			}
		}
		pending := vaultapi.PendingFields{Phase: strPtr(req.Phase)}
		if newStatus != "" {
			pending.Status = strPtr(newStatus)
		}
		s.recordPending(resolved, kind, itemID, pending)
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, kind, itemID, write, target.written,
	); err != nil {
		return api.PhaseUpdateResponse{}, err
	}
	return api.PhaseUpdateResponse{Status: "success", TaskID: itemID, Phase: req.Phase}, nil
}
