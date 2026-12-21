// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package entitywrite owns vault-ui's goal and topic frontmatter writes. It is
// the board's local home for the set/clear verbs vault-cli used to run in
// process, so the board no longer constructs vault-cli's frontmatter operations
// to write a goal's or topic's fields.
//
// The behaviour is a faithful port of vault-cli's goal and topic frontmatter
// set/clear: the same refusals (a blocked_by scalar, a direct provenance write,
// an unrecorded exit from the approval inbox), the same one-step close-out
// fields, the same displaced-session append, the same flag provenance and status
// promotion, and the same single WriteGoal / WriteTopic. The write still lands
// through the vault-api storage wrapper, so vault-api stays the single writer;
// only the computation moved here.
package entitywrite

import (
	"context"
	"strings"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
	"github.com/google/uuid"

	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/bborbe/vault-cli/pkg/storage"
)

// NewGoalSet returns the goal set operation backed by goalStorage.
func NewGoalSet(
	goalStorage storage.GoalStorage,
	currentDateTime libtime.CurrentDateTime,
) ops.EntitySetOperation {
	return &goalSetOperation{
		goalStorage:     goalStorage,
		currentDateTime: currentDateTime,
	}
}

type goalSetOperation struct {
	goalStorage     storage.GoalStorage
	currentDateTime libtime.CurrentDateTime
}

// Execute sets the value of a frontmatter field on the named goal.
func (o *goalSetOperation) Execute(
	ctx context.Context,
	vaultPath, entityName, key, value, reason, gateSuccessor, actor string,
) error {
	goal, err := o.goalStorage.FindGoalByName(ctx, vaultPath, entityName)
	if err != nil {
		return errors.Wrap(ctx, err, "find goal")
	}

	// Read the owner before any mutation: the append below must record the id
	// that SetField is about to overwrite.
	previous := goal.ClaudeSessionID()

	// Refuse a non-empty blocked_by before anything is mutated, so the goal file
	// stays byte-identical on the refusal path.
	if err := blockedBySetRefusal(ctx, "goal", entityName, key, value); err != nil {
		return err
	}

	// Refuse a direct provenance write before anything is mutated.
	if err := flagProvenanceSetRefusal(ctx, "goal", entityName, key); err != nil {
		return err
	}

	// Refuse a direct todo -> planning move before anything is mutated.
	if err := goalTodoPlanningSetRefusal(ctx, goal, entityName, key, value); err != nil {
		return err
	}

	// One-step close-out: when this invocation sets a close-out goal status,
	// persist reason and successor first so both land in a single WriteGoal.
	if err := writeGoalCloseOutFieldsIfCloseOut(ctx, goal, key, value, reason, gateSuccessor); err != nil {
		return err
	}

	// The displaced owner must be appended before SetField overwrites it, so the
	// single WriteGoal below persists the new id and the recorded outgoing id
	// together.
	if displacesSessionOwner(key, previous, value) {
		goal.AppendMetricsSession(domain.MetricsSession{
			SessionID: previous,
			StartedAt: libtime.DateOrDateTime(o.currentDateTime.Now().Time()),
		})
	}

	// Flag provenance is composed onto the same map as the flag itself, so the
	// single WriteGoal below persists all three keys together.
	if key == "flag" {
		if err := writeFlagProvenance(
			ctx, goal,
			value, actor, "goal", entityName, o.currentDateTime,
		); err != nil {
			return err
		}
		promoteStatusOnFlag(goal, value)
	}

	if err := goal.SetField(ctx, key, value); err != nil {
		if key == "status" && strings.Contains(err.Error(), "missing close-out field(s)") {
			err = errors.Errorf(ctx,
				"%s\nTry: vault-cli goal set \"%s\" status %s --reason \"<text>\" --gate-successor \"<successor|none>\"",
				err.Error(), entityName, value)
		}
		return errors.Wrap(ctx, err, "set field")
	}
	if err := o.goalStorage.WriteGoal(ctx, goal); err != nil {
		return errors.Wrap(ctx, err, "write goal")
	}
	return nil
}

// NewTopicSet returns the topic set operation backed by topicStorage.
func NewTopicSet(
	topicStorage storage.TopicStorage,
	currentDateTime libtime.CurrentDateTime,
) ops.EntitySetOperation {
	return &topicSetOperation{
		topicStorage:    topicStorage,
		currentDateTime: currentDateTime,
	}
}

type topicSetOperation struct {
	topicStorage    storage.TopicStorage
	currentDateTime libtime.CurrentDateTime
}

// Execute sets the value of a frontmatter field on the named topic.
//
// reason and gateSuccessor carry no meaning for topics: there is no blocked_by
// list contract and no close-out status, so neither is consulted here. actor is
// consulted only for the "flag" key, where it is recorded as flag_set_by.
func (o *topicSetOperation) Execute(
	ctx context.Context,
	vaultPath, entityName, key, value, _, _, actor string,
) error {
	topic, err := o.topicStorage.FindTopicByName(ctx, vaultPath, entityName)
	if err != nil {
		return errors.Wrap(ctx, err, "find topic")
	}

	// Refuse a direct provenance write before anything is mutated.
	if err := flagProvenanceSetRefusal(ctx, "topic", entityName, key); err != nil {
		return err
	}

	// Read the owner before any mutation: the append below must record the id
	// that SetField is about to overwrite.
	previous := topic.GetField("claude_session_id")

	// Refuse a direct todo -> planning move before anything is mutated.
	if err := topicTodoPlanningSetRefusal(ctx, topic, entityName, key, value); err != nil {
		return err
	}

	// The displaced owner must be appended before SetField overwrites it, so the
	// single WriteTopic below persists the new id and the recorded outgoing id
	// together.
	if displacesSessionOwner(key, previous, value) {
		topic.AppendMetricsSession(domain.MetricsSession{
			SessionID: previous,
			StartedAt: libtime.DateOrDateTime(o.currentDateTime.Now().Time()),
		})
	}

	// Flag provenance is composed onto the same map as the flag itself, so the
	// single WriteTopic below persists all three keys together.
	if key == "flag" {
		if err := writeFlagProvenance(
			ctx, topic,
			value, actor, "topic", entityName, o.currentDateTime,
		); err != nil {
			return err
		}
	}

	if err := topic.SetField(ctx, key, value); err != nil {
		return errors.Wrap(ctx, err, "set field")
	}
	if err := o.topicStorage.WriteTopic(ctx, topic); err != nil {
		return errors.Wrap(ctx, err, "write topic")
	}
	return nil
}

// NewGoalClear returns the goal clear operation backed by goalStorage.
func NewGoalClear(goalStorage storage.GoalStorage) ops.EntityClearOperation {
	return &goalClearOperation{goalStorage: goalStorage}
}

type goalClearOperation struct {
	goalStorage storage.GoalStorage
}

// Execute clears the value of a frontmatter field on the named goal.
func (o *goalClearOperation) Execute(
	ctx context.Context,
	vaultPath, entityName, key string,
) error {
	goal, err := o.goalStorage.FindGoalByName(ctx, vaultPath, entityName)
	if err != nil {
		return errors.Wrap(ctx, err, "find goal")
	}
	goal.ClearField(key)
	if err := o.goalStorage.WriteGoal(ctx, goal); err != nil {
		return errors.Wrap(ctx, err, "write goal")
	}
	return nil
}

// NewTopicClear returns the topic clear operation backed by topicStorage.
func NewTopicClear(topicStorage storage.TopicStorage) ops.EntityClearOperation {
	return &topicClearOperation{topicStorage: topicStorage}
}

type topicClearOperation struct {
	topicStorage storage.TopicStorage
}

// Execute clears the value of a frontmatter field on the named topic.
func (o *topicClearOperation) Execute(ctx context.Context, vaultPath, entityName, key string) error {
	topic, err := o.topicStorage.FindTopicByName(ctx, vaultPath, entityName)
	if err != nil {
		return errors.Wrap(ctx, err, "find topic")
	}
	topic.ClearField(key)
	if err := o.topicStorage.WriteTopic(ctx, topic); err != nil {
		return errors.Wrap(ctx, err, "write topic")
	}
	return nil
}

// writeGoalCloseOutFieldsIfCloseOut writes the one-step close-out fields when
// the target goal status is a close-out (aborted or completed). Fields are
// written only when provided; non-close-out targets never receive them. A
// close-out also writes the terminal phase in the same in-memory mutation as
// the close-out fields, so the caller's single WriteGoal persists all of them
// together.
func writeGoalCloseOutFieldsIfCloseOut(
	ctx context.Context,
	goal *domain.Goal,
	key, value, reason, gateSuccessor string,
) error {
	if key != "status" {
		return nil
	}
	target := domain.GoalStatus(value)
	if target != domain.GoalStatusAborted && target != domain.GoalStatusCompleted {
		return nil
	}
	if reason != "" {
		if err := goal.SetField(ctx, "aborted_reason", reason); err != nil {
			return errors.Wrap(ctx, err, "set aborted_reason")
		}
	}
	if gateSuccessor != "" {
		if err := goal.SetField(ctx, "gate_successor", gateSuccessor); err != nil {
			return errors.Wrap(ctx, err, "set gate_successor")
		}
	}
	goal.SetPhase(domain.GoalPhaseDone.Ptr())
	return nil
}

// displacesSessionOwner reports whether a claude_session_id write replaces a
// real owner and therefore must append the outgoing id to metrics_sessions.
//
// The exit and close paths resolve a session by matching claude_session_id or
// any metrics_sessions entry, so a displaced owner has to stay on the page or it
// can never be resolved again. It returns true only when all hold: the key is
// claude_session_id; the stored value is non-empty; the new value is non-empty;
// the stored value parses as a uuid; and the stored value differs from the new
// one. The uuid clause exists because a non-uuid stored value is a session
// display name, which the name -> uuid resolve rewrites under its real id, and
// recording that would be a bogus take-over.
func displacesSessionOwner(key, previous, value string) bool {
	if key != "claude_session_id" || previous == "" || value == "" || previous == value {
		return false
	}
	if _, err := uuid.Parse(previous); err != nil {
		return false
	}
	return true
}

// writeFlagProvenance records who set the flag and when, on the same map the
// flag itself is written to, so the caller's single WriteGoal / WriteTopic
// persists the flag and its provenance together.
//
// Three outcomes: truthy writes flag_set_by and flag_set_at, refusing a blank
// actor before any mutation; falsy deletes both keys; empty does nothing here.
func writeFlagProvenance(
	ctx context.Context,
	frontmatter fieldSetter,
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
		frontmatter.Set("flag_set_by", actor)
		frontmatter.Set("flag_set_at", currentDateTime.Now().Time())
	case "false", "no":
		frontmatter.Delete("flag_set_by")
		frontmatter.Delete("flag_set_at")
	}
	return nil
}

// fieldSetter is the frontmatter mutation surface a flag write needs; both
// domain.Goal and domain.Topic satisfy it through their embedded frontmatter.
type fieldSetter interface {
	Set(key string, value any)
	Delete(key string)
}

// promoteStatusOnFlag promotes a goal parked at next, backlog or the legacy todo
// alias to in_progress when a truthy flag is written. The promotion is
// one-directional and composes onto the same map as the flag and its provenance.
func promoteStatusOnFlag(goal *domain.Goal, value string) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "yes":
	default:
		return
	}
	switch strings.ToLower(strings.TrimSpace(goal.GetString("status"))) {
	case string(domain.TaskStatusNext), string(domain.TaskStatusBacklog), string(domain.TaskStatusTodo):
		goal.Set("status", string(domain.TaskStatusInProgress))
	}
}

// flagProvenanceSetRefusal returns an error when a set invocation would write
// flag_set_by or flag_set_at directly, and nil for every other key.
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

// blockedBySetRefusal returns an error when a set invocation targets
// blocked_by, a list field with no scalar set form, and the value is non-empty.
func blockedBySetRefusal(
	ctx context.Context,
	entityNoun, entityName, key, value string,
) error {
	if key != "blocked_by" || value == "" {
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

// goalTodoPlanningSetRefusal returns an error when a goal set invocation would
// move a goal out of the operator's approval inbox by setting the phase to
// planning. A goal with no phase key is exempt.
func goalTodoPlanningSetRefusal(
	ctx context.Context,
	goal *domain.Goal,
	goalName, key, value string,
) error {
	if key != "phase" {
		return nil
	}
	if domain.GoalPhase(value) != domain.GoalPhasePlanning {
		return nil
	}
	current := goal.Phase()
	if current == nil || *current != domain.GoalPhaseTodo {
		return nil
	}
	return errors.Errorf(ctx,
		"refusing to set phase %q on goal %q: the goal is at phase %q, the operator's approval inbox. Leaving it is the operator's approval and is performed by `vault-cli goal approve %q`, which records approved_by and approved_at in the same write",
		domain.GoalPhasePlanning, goalName, string(domain.GoalPhaseTodo), goalName,
	)
}

// topicTodoPlanningSetRefusal is the topic arm of goalTodoPlanningSetRefusal:
// the same single (field, value, current-phase) triple, the same exemption for a
// missing phase key.
func topicTodoPlanningSetRefusal(
	ctx context.Context,
	topic *domain.Topic,
	topicName, key, value string,
) error {
	if key != "phase" {
		return nil
	}
	if domain.TopicPhase(value) != domain.TopicPhasePlanning {
		return nil
	}
	current := topic.Phase()
	if current == nil || *current != domain.TopicPhaseTodo {
		return nil
	}
	return errors.Errorf(ctx,
		"refusing to set phase %q on topic %q: the topic is at phase %q, the operator's approval inbox. Leaving it is the operator's approval and is performed by `vault-cli topic approve %q`, which records approved_by and approved_at in the same write",
		domain.TopicPhasePlanning, topicName, string(domain.TopicPhaseTodo), topicName,
	)
}
