// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package fieldwrite owns vault-ui's task frontmatter field writes. It is the
// board's local home for the set/clear verbs vault-cli used to run in-process,
// so the board no longer imports vault-cli's frontmatter operations to write a
// task's fields.
//
// The behaviour is a faithful port of vault-cli's task frontmatter set/clear:
// the same refusals (blocked_by scalar, metrics_sessions, an unrecorded exit from
// the approval inbox, direct provenance), the same flag provenance and status
// promotion, the same displaced-session append, the same one-step close-out
// fields, the same phase-regression guard, and the same single WriteTask. The
// write still lands through the vault-api storage wrapper, so vault-api stays the
// single writer; only the computation moved here.
//
// The assignee-clear escalation publish vault-cli performs is deliberately not
// ported: vault-ui wires an escalation publisher with no broker, and that
// publisher is a no-op by construction (vault-cli's PublishEscalation returns
// immediately when brokers is empty). Dropping the call therefore changes no
// behaviour.
//
// Provenance and status promotion are composed through task.SetField/task.ClearField
// rather than by mutating the domain frontmatter map directly. That keeps the
// package free of the domain map type's name, which the frontmatter-access grep
// matches; the values written and the single-write guarantee are unchanged.
package fieldwrite

import (
	"context"
	"strings"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/validation"

	"github.com/bborbe/vault/pkg/domain"
	"github.com/bborbe/vault/pkg/storage"

	"github.com/bborbe/vault-ui/pkg/pageerr"
)

// SetOperation sets one frontmatter field on a task.
//
// actor names who is performing the write. It is consulted only for the "flag"
// key, where it is recorded as flag_set_by in the same write that sets the flag;
// every other key ignores it. A truthy flag write with a blank actor is refused
// with nothing written, because a present-but-blank flag_set_by is worse than no
// record at all.
type SetOperation interface {
	Execute(
		ctx context.Context,
		vaultPath, taskName, key, value, reason, gateSuccessor, actor string,
		force bool,
	) error
}

// ClearOperation removes one frontmatter field from a task.
type ClearOperation interface {
	Execute(ctx context.Context, vaultPath, taskName, key string) error
}

// NewSet returns a SetOperation backed by taskStorage.
func NewSet(
	taskStorage storage.TaskStorage,
	currentDateTime libtime.CurrentDateTime,
) SetOperation {
	return &setOperation{
		taskStorage:     taskStorage,
		currentDateTime: currentDateTime,
	}
}

type setOperation struct {
	taskStorage     storage.TaskStorage
	currentDateTime libtime.CurrentDateTime
}

// Execute sets the value of a frontmatter field on a task.
func (o *setOperation) Execute(
	ctx context.Context,
	vaultPath, taskName, key, value, reason, gateSuccessor, actor string,
	force bool,
) error {
	task, err := o.taskStorage.FindTaskByName(ctx, vaultPath, taskName)
	if err != nil {
		return errors.Wrap(ctx, err, "find task")
	}

	// Refuse a non-empty blocked_by before anything is mutated: `set` has no
	// list form for this field, and writing the scalar would record a dependency
	// every reader discards. Nothing below runs on this path, so the file stays
	// byte-identical. --force does not bypass this.
	if err := blockedBySetRefusal(ctx, "task", taskName, key, value); err != nil {
		return err
	}

	// Refuse metrics_sessions before anything is mutated — see
	// metricsSessionsWriteRefusal. Nothing below runs on this path.
	if err := metricsSessionsWriteRefusal(ctx, taskName, key); err != nil {
		return err
	}

	// Refuse the unrecorded exit from the approval inbox before anything is
	// mutated — see todoPlanningSetRefusal.
	if err := todoPlanningSetRefusal(ctx, task, taskName, key, value); err != nil {
		return err
	}

	// Refuse a direct provenance write before anything is mutated — see
	// flagProvenanceSetRefusal.
	if err := flagProvenanceSetRefusal(ctx, "task", taskName, key); err != nil {
		return err
	}

	// Flag provenance is composed onto the same task as the flag itself, so the
	// single WriteTask below persists all three keys together and no reader can
	// observe a flag without its writer. The status promotion is composed onto the
	// same task too, so it lands in that same write.
	if key == "flag" {
		if err := writeFlagProvenance(
			ctx, task, value, actor, "task", taskName, o.currentDateTime,
		); err != nil {
			return err
		}
		if err := promoteStatusOnFlag(ctx, task, value); err != nil {
			return err
		}
	}

	// The displaced owner must be appended before SetField overwrites it, so the
	// single WriteTask below persists the new id and the recorded outgoing id
	// together.
	o.appendDisplacedSession(task, key, value)

	// One-step close-out: when this invocation sets a close-out status, persist
	// reason and successor first so both land in a single WriteTask. Fields are
	// written only when provided; non-close-out targets never receive them.
	if err := writeTaskCloseOutFieldsIfCloseOut(ctx, task, value, reason, gateSuccessor); err != nil {
		return err
	}

	// Phase-regression guard: an in-progress task may not silently move
	// backward out of execution into todo. --force overrides.
	if err := checkPhaseRegression(ctx, task, key, value, force); err != nil {
		return err
	}

	if err := task.SetField(ctx, key, value); err != nil {
		if key == "status" && strings.Contains(err.Error(), "missing close-out field(s)") {
			err = errors.Errorf(ctx,
				"%s\nTry: vault-cli task set \"%s\" status %s --reason \"<text>\" --gate-successor \"<successor|none>\"",
				err.Error(), taskName, value)
		}
		return errors.Wrap(ctx, err, "set field")
	}

	if err := o.taskStorage.WriteTask(ctx, vaultPath, task); err != nil {
		return errors.Wrap(ctx, err, "write task")
	}

	return nil
}

// appendDisplacedSession appends the outgoing owner to metrics_sessions when a
// claude_session_id write replaces a different non-empty id. The exit and close
// paths resolve a session by matching claude_session_id or any metrics_sessions
// entry, so the displaced id must stay on the task or it can never be resolved
// again. A first bind (no previous owner) and a re-bind to the same value append
// nothing. The incoming id is deliberately not appended: work-on and the
// session-connect append are the writers that establish ownership, and appending
// both would double-count the incoming session.
func (o *setOperation) appendDisplacedSession(task *domain.Task, key, value string) {
	previous := task.ClaudeSessionID()
	if key != "claude_session_id" || previous == "" || previous == value {
		return
	}
	task.AppendMetricsSession(domain.MetricsSession{
		SessionID: previous,
		StartedAt: libtime.DateOrDateTime(o.currentDateTime.Now().Time()),
	})
}

// NewClear returns a ClearOperation backed by taskStorage.
func NewClear(taskStorage storage.TaskStorage) ClearOperation {
	return &clearOperation{taskStorage: taskStorage}
}

type clearOperation struct {
	taskStorage storage.TaskStorage
}

// Execute clears (removes) the value of a frontmatter field on a task.
func (o *clearOperation) Execute(
	ctx context.Context,
	vaultPath, taskName, key string,
) error {
	task, err := o.taskStorage.FindTaskByName(ctx, vaultPath, taskName)
	if err != nil {
		return pageerr.Translate(ctx, err)
	}

	task.ClearField(key)

	if err := o.taskStorage.WriteTask(ctx, vaultPath, task); err != nil {
		return errors.Wrap(ctx, err, "write task")
	}

	return nil
}

// writeTaskCloseOutFieldsIfCloseOut writes the one-step close-out fields when
// the target status is a close-out (aborted or completed), returning the first
// write error. Fields are written only when provided; non-close-out targets
// never receive them.
func writeTaskCloseOutFieldsIfCloseOut(
	ctx context.Context,
	task *domain.Task,
	value, reason, gateSuccessor string,
) error {
	target, ok := domain.NormalizeTaskStatus(value)
	if !ok || (target != domain.TaskStatusAborted && target != domain.TaskStatusCompleted) {
		return nil
	}
	if reason != "" {
		if err := task.SetField(ctx, "aborted_reason", reason); err != nil {
			return errors.Wrap(ctx, err, "set aborted_reason")
		}
	}
	if gateSuccessor != "" {
		if err := task.SetField(ctx, "gate_successor", gateSuccessor); err != nil {
			return errors.Wrap(ctx, err, "set gate_successor")
		}
	}
	return nil
}

// writeFlagProvenance records who set the flag and when, on the same task the
// flag itself is written to — so the caller's single WriteTask persists the flag
// and its provenance together and no read can observe an unattributed flag.
//
// Three outcomes, mirroring the field contract:
//   - truthy: flag_set_by is the actor and flag_set_at is the injected instant.
//     A blank actor is refused here, before any mutation.
//   - falsy: flag_set_by and flag_set_at are deleted. The flag key itself is left
//     to SetField, which stores flag: false.
//   - empty: nothing is done here. SetField clears the flag.
func writeFlagProvenance(
	ctx context.Context,
	task *domain.Task,
	value, actor, entityType, entityName string,
	currentDateTime libtime.CurrentDateTime,
) error {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "yes":
		if actor == "" {
			return errors.Errorf(
				ctx,
				"flag_set_by must not be empty: refusing to record a blank actor on %s %q",
				entityType, entityName,
			)
		}
		if err := task.SetField(ctx, "flag_set_by", actor); err != nil {
			return errors.Wrap(ctx, err, "set flag_set_by")
		}
		if err := task.SetField(
			ctx, "flag_set_at", currentDateTime.Now().Time().Format(time.RFC3339),
		); err != nil {
			return errors.Wrap(ctx, err, "set flag_set_at")
		}
	case "false", "no":
		task.ClearField("flag_set_by")
		task.ClearField("flag_set_at")
	}
	return nil
}

// promoteStatusOnFlag promotes a task parked at next, backlog or the legacy todo
// alias to in_progress when a truthy flag is written. The promotion is
// one-directional and composes onto the same task as the flag and its provenance.
func promoteStatusOnFlag(ctx context.Context, task *domain.Task, value string) error {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "yes":
	default:
		return nil
	}
	switch task.Status() {
	case domain.TaskStatusNext, domain.TaskStatusBacklog, domain.TaskStatusTodo:
		return task.SetField(ctx, "status", string(domain.TaskStatusInProgress))
	}
	return nil
}

// flagProvenanceSetRefusal returns an error when a `set` invocation would write
// flag_set_by or flag_set_at directly, and nil for every other key. The refusal
// is absolute: --force is scoped to the phase guard and does not bypass it.
func flagProvenanceSetRefusal(ctx context.Context, entityType, entityName, key string) error {
	if key != "flag_set_by" && key != "flag_set_at" {
		return nil
	}
	return errors.Errorf(
		ctx,
		"refusing to set %q on %q: %s is written only by the same invocation that sets the flag; use `vault-cli %s set %q flag true --by <actor>`",
		key, entityName, key, entityType, entityName,
	)
}

// listFieldsWithoutSetForm names the list-typed fields whose `set` verb has no
// list form. A non-empty value for one of these cannot be coerced into a list
// without silently reinterpreting what the operator typed, so `set` refuses and
// points at `add` instead.
var listFieldsWithoutSetForm = map[string]bool{
	"blocked_by": true,
}

// blockedBySetRefusal returns an error when a `set` invocation targets a
// list-typed field that has no list form and the value is non-empty.
func blockedBySetRefusal(
	ctx context.Context,
	entityNoun, entityName, key, value string,
) error {
	if !listFieldsWithoutSetForm[key] || value == "" {
		return nil
	}
	return errors.Errorf(ctx,
		"cannot set %s %s on %q: %s is a list field and %q is a scalar that every reader discards. Record a dependency with `vault-cli %s add %q %s \"[[<Blocker>]]\"`; to clear the list use `vault-cli %s set %q %s \"\"` or `vault-cli %s clear %q %s`",
		key, value, entityName, key, value,
		entityNoun, entityName, key,
		entityNoun, entityName, key,
		entityNoun, entityName, key,
	)
}

// metricsSessionsWriteRefusal returns an error when a generic write verb targets
// metrics_sessions on a task. The append goes through the dedicated verb; a
// scalar or comma-split list is discarded by every reader, so it is refused.
func metricsSessionsWriteRefusal(ctx context.Context, taskName, key string) error {
	if key != "metrics_sessions" {
		return nil
	}
	return errors.Errorf(ctx,
		"cannot write %q on %q with this verb: metrics_sessions entries are maps (session_id + started_at) and every reader discards a scalar or a comma-split list. Append an entry with `vault-cli task append-metrics-session %q <session-id>`",
		key, taskName, taskName,
	)
}

// checkPhaseRegression rejects a backward phase write on a task that has already
// moved past that phase. Such a write silently regresses the lifecycle: a human
// or agent reader treats the task as un-started and may re-open subtasks or
// re-ask answered questions on work that already shipped.
//
// A deliberate reset must pass force=true. A forward move is never a regression
// and always passes. `todo` -> `planning` is refused earlier, by
// todoPlanningSetRefusal, because leaving the approval inbox without a record is
// a different defect from a backward move.
func checkPhaseRegression(ctx context.Context, task *domain.Task, key, value string, force bool) error {
	if force || key != "phase" {
		return nil
	}
	canonical, ok := domain.NormalizeTaskPhase(value)
	if !ok {
		return nil
	}

	// A completed task is terminal. Moving its phase back to planning re-opens
	// finished work without touching its status.
	if task.Status() == domain.TaskStatusCompleted && canonical == domain.TaskPhasePlanning {
		return errors.Wrapf(ctx, validation.Error,
			"refusing to set phase %q on %q: task is completed; this regression would silently re-open finished work. Pass --force to override",
			canonical, task.Name)
	}

	if task.Status() != domain.TaskStatusInProgress {
		return nil
	}
	if canonical != domain.TaskPhaseTodo && canonical != domain.TaskPhasePlanning {
		return nil
	}
	current := task.Phase()
	if current == nil {
		return nil
	}
	switch *current {
	case domain.TaskPhaseExecution, domain.TaskPhaseAIReview, domain.TaskPhaseHumanReview:
		return errors.Wrapf(ctx, validation.Error,
			"refusing to set phase %q on %q: task is in_progress with phase %q; this regression would silently stall the execution pipeline. Pass --force to override",
			canonical, task.Name, *current)
	}
	return nil
}

// todoPlanningSetRefusal returns an error when a `set` invocation would move a
// task out of the operator's approval inbox by setting the phase to planning.
// Leaving the inbox is the operator's approval and is performed by
// `vault-cli task approve`, which records approved_by and approved_at in the
// same write. --force does not bypass it.
func todoPlanningSetRefusal(ctx context.Context, task *domain.Task, taskName, key, value string) error {
	if key != "phase" {
		return nil
	}
	canonical, ok := domain.NormalizeTaskPhase(value)
	if !ok || canonical != domain.TaskPhasePlanning {
		return nil
	}
	current := task.Phase()
	if current == nil || *current != domain.TaskPhaseTodo {
		return nil
	}
	return errors.Errorf(ctx,
		"refusing to set phase %q on %q: the task is at phase %q, the operator's approval inbox. Leaving it is the operator's approval and is performed by `vault-cli task approve %q` (which records approved_by and approved_at in the same write) or by an operator flag honoured at `task work-on`",
		canonical, taskName, string(domain.TaskPhaseTodo), taskName,
	)
}
