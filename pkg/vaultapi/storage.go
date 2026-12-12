// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/storage"
)

// The wrappers below put vault-api on the persistence boundary. vault-cli's
// operations keep computing a write — the guards, the phase advance, the
// assignee matrix, the session spawn — and then call WriteTask/WriteGoal/
// WriteTopic with the resulting page. That call is where the page would have hit
// the disk; here it is turned into the equivalent vault-api request instead, so
// vault-api stays the single writer and the write lands through git-rest with a
// change event.
//
// Reads delegate to the disk storage. The board already reads through vault-api's
// list endpoints; the reads a write operation needs (find the page it is about to
// change, diff it) stay local because they must see the file the operation just
// read, not a cached index row.

// NewTaskStorage returns a storage.TaskStorage whose writes go through w.
// vaultPath is the vault the storage is configured for; it is the path the
// diffing read uses.
func NewTaskStorage(disk storage.TaskStorage, w Writer, vaultPath, vault string) storage.TaskStorage {
	return &taskStorage{disk: disk, writer: w, vaultPath: vaultPath, vault: vault}
}

type taskStorage struct {
	disk      storage.TaskStorage
	writer    Writer
	vaultPath string
	vault     string
}

// WriteTask sends the changed frontmatter to vault-api instead of writing the
// file. A change carrying approved_by is the approve verb — vault-api refuses
// that key through PATCH — so it goes to POST …/approve, which writes the record,
// the phase and the owner exactly as vault-cli's approve does.
func (s *taskStorage) WriteTask(ctx context.Context, task *domain.Task) error {
	prev, _ := s.disk.FindTaskByName(ctx, s.vaultPath, task.Name)
	fields, cleared := changedFields(previousMap(prev), task.RawMap())
	// vault-cli records the flag's provenance alongside it, but vault-api writes
	// flag_set_by and flag_set_at itself from the flag value and refuses them as
	// named fields — a 400 unknown_field. They are never sent, whether or not the
	// flag value itself moved (a re-toggle writes only the timestamp).
	delete(fields, "flag_set_by")
	delete(fields, "flag_set_at")
	cleared = dropCascadedFlagProvenance(cleared)
	if body, changed := changedBody(prev, string(task.Content)); changed {
		fields["body"] = body
	}
	id := rowID(task.TaskIdentifier(), task.Name)
	if approvedBy, ok := fields["approved_by"].(string); ok && approvedBy != "" {
		return s.writer.ApproveTask(ctx, s.vault, id, approvedBy)
	}
	for _, key := range cleared {
		if err := s.writer.DeleteTaskField(ctx, s.vault, id, key); err != nil {
			return err
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return s.writer.PatchTask(ctx, s.vault, id, fields)
}

// FindTaskByName reads from the disk storage.
func (s *taskStorage) FindTaskByName(
	ctx context.Context, vaultPath string, name string,
) (*domain.Task, error) {
	return s.disk.FindTaskByName(ctx, vaultPath, name)
}

// ListTasks reads from the disk storage.
func (s *taskStorage) ListTasks(ctx context.Context, vaultPath string) ([]*domain.Task, error) {
	return s.disk.ListTasks(ctx, vaultPath)
}

// ListTasksStrict reads from the disk storage.
func (s *taskStorage) ListTasksStrict(
	ctx context.Context, vaultPath string,
) ([]*domain.Task, error) {
	return s.disk.ListTasksStrict(ctx, vaultPath)
}

// ListTasksTolerant reads from the disk storage.
func (s *taskStorage) ListTasksTolerant(
	ctx context.Context, vaultPath string,
) ([]*domain.Task, []string, error) {
	return s.disk.ListTasksTolerant(ctx, vaultPath)
}

// NewGoalStorage returns a storage.GoalStorage whose writes go through w.
// goalsDir is the vault's goals directory, used to resolve a slug to the page
// name when the caller addressed the goal by slug.
func NewGoalStorage(
	disk storage.GoalStorage, w Writer, vaultPath, goalsDir, vault string,
) storage.GoalStorage {
	return &goalStorage{disk: disk, writer: w, vaultPath: vaultPath, goalsDir: goalsDir, vault: vault}
}

type goalStorage struct {
	disk      storage.GoalStorage
	writer    Writer
	vaultPath string
	goalsDir  string
	vault     string
}

// WriteGoal sends the changed frontmatter to vault-api.
func (s *goalStorage) WriteGoal(ctx context.Context, goal *domain.Goal) error {
	prev, _ := s.disk.FindGoalByName(ctx, s.vaultPath, goal.Name)
	fields, cleared := changedFields(previousMap(prev), goal.RawMap())
	// vault-cli records the flag's provenance alongside it, but vault-api's
	// goal/topic PATCH writes flag_set_by and flag_set_at itself from the flag
	// value and refuses them as named fields (entityAllowedFields excludes both).
	// They are never sent, whether or not the flag value itself moved.
	delete(fields, "flag_set_by")
	delete(fields, "flag_set_at")
	cleared = dropCascadedFlagProvenance(cleared)
	id := rowID(identifierOf(goal.RawMap(), "goal_identifier"), goal.Name)
	if approvedBy, ok := fields["approved_by"].(string); ok && approvedBy != "" {
		return s.writer.ApproveGoal(ctx, s.vault, id, approvedBy)
	}
	for _, key := range cleared {
		if err := s.writer.DeleteGoalField(ctx, s.vault, id, key); err != nil {
			return err
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return s.writer.PatchGoal(ctx, s.vault, id, fields)
}

// FindGoalByName reads from the disk storage. When the name does not resolve it
// is retried as a slug: the board addresses a goal by slug while the file is
// named by title, and every goal write fails at this lookup otherwise.
func (s *goalStorage) FindGoalByName(
	ctx context.Context, vaultPath string, name string,
) (*domain.Goal, error) {
	goal, err := s.disk.FindGoalByName(ctx, vaultPath, name)
	if err == nil {
		return goal, nil
	}
	if resolved, ok := ResolveSluggedFilename(vaultPath, s.goalsDir, name); ok {
		if bySlug, slugErr := s.disk.FindGoalByName(ctx, vaultPath, resolved); slugErr == nil {
			return bySlug, nil
		}
	}
	return nil, err
}

// NewTopicStorage returns a storage.TopicStorage whose writes go through w.
// topicsDir is the vault's topics directory, used to resolve a slug to the page
// name when the caller addressed the topic by slug.
func NewTopicStorage(
	disk storage.TopicStorage, w Writer, vaultPath, topicsDir, vault string,
) storage.TopicStorage {
	return &topicStorage{
		disk:      disk,
		writer:    w,
		vaultPath: vaultPath,
		topicsDir: topicsDir,
		vault:     vault,
	}
}

type topicStorage struct {
	disk      storage.TopicStorage
	writer    Writer
	vaultPath string
	topicsDir string
	vault     string
}

// WriteTopic sends the changed frontmatter to vault-api.
func (s *topicStorage) WriteTopic(ctx context.Context, topic *domain.Topic) error {
	prev, _ := s.disk.FindTopicByName(ctx, s.vaultPath, topic.Name)
	fields, cleared := changedFields(previousMap(prev), topic.RawMap())
	// The provenance keys are vault-api's to write from the flag value, on the
	// same terms as WriteGoal.
	delete(fields, "flag_set_by")
	delete(fields, "flag_set_at")
	cleared = dropCascadedFlagProvenance(cleared)
	id := rowID(identifierOf(topic.RawMap(), "topic_identifier"), topic.Name)
	for _, key := range cleared {
		if err := s.writer.DeleteTopicField(ctx, s.vault, id, key); err != nil {
			return err
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return s.writer.PatchTopic(ctx, s.vault, id, fields)
}

// FindTopicByName reads from the disk storage. When the name does not resolve
// it is retried as a slug: the board addresses a topic by slug while the file is
// named by title, and every topic write fails at this lookup otherwise.
func (s *topicStorage) FindTopicByName(
	ctx context.Context, vaultPath string, name string,
) (*domain.Topic, error) {
	topic, err := s.disk.FindTopicByName(ctx, vaultPath, name)
	if err == nil {
		return topic, nil
	}
	if resolved, ok := ResolveSluggedFilename(vaultPath, s.topicsDir, name); ok {
		if bySlug, slugErr := s.disk.FindTopicByName(ctx, vaultPath, resolved); slugErr == nil {
			return bySlug, nil
		}
	}
	return nil, err
}

// ListTopics reads from the disk storage.
func (s *topicStorage) ListTopics(
	ctx context.Context, vaultPath string,
) ([]*domain.Topic, error) {
	return s.disk.ListTopics(ctx, vaultPath)
}

// previousMap returns the previous page's frontmatter, or an empty map when the
// page could not be read. An unreadable previous state makes every key look new,
// which sends the whole map — a create-shaped write the endpoints accept.
func previousMap(previous any) map[string]any {
	switch page := previous.(type) {
	case *domain.Task:
		if page != nil {
			return page.RawMap()
		}
	case *domain.Goal:
		if page != nil {
			return page.RawMap()
		}
	case *domain.Topic:
		if page != nil {
			return page.RawMap()
		}
	}
	return map[string]any{}
}

// changedFields returns the keys whose value differs between previous and next,
// and separately the keys the write removed. A removal is not a field write:
// vault-api clears a key through DELETE …/fields/{key}, and a null in a PATCH
// leaves the key alone, so folding the two together would silently drop every
// clear. task_identifier and the page's own identity fields are never sent:
// vault-api refuses task_identifier through PATCH, and an identity change is not
// a field write.
func changedFields(previous, next map[string]any) (map[string]any, []string) {
	fields := map[string]any{}
	for key, value := range next {
		if identityField(key) {
			continue
		}
		if before, ok := previous[key]; ok && reflect.DeepEqual(before, value) {
			continue
		}
		fields[key] = value
	}
	var cleared []string
	for key := range previous {
		if identityField(key) {
			continue
		}
		if _, ok := next[key]; !ok {
			cleared = append(cleared, key)
		}
	}
	sort.Strings(cleared)
	return fields, cleared
}

// dropCascadedFlagProvenance removes flag_set_by/flag_set_at from the clear list
// when the flag itself is being cleared in the same write.
//
// vault-api's DELETE of `flag` removes both provenance keys in that one write
// (handler.delete_field.go clearKeyAndFlagProvenance), so a separate DELETE for
// them is redundant — and harmful. The guard that admits a provenance clear
// re-reads the document from the vault working tree, and that tree only learns of
// the flag clear when git-ai-sync pulls the git-rest commit, seconds to minutes
// later. Sent back-to-back, the provenance DELETE reads a `flag: true` the first
// request already cleared and vault-api answers 400 field_not_clearable: the
// board's unflag is refused even though the flag is gone on the remote. Keeping
// the cascade to the one `flag` request removes the read that can be stale.
func dropCascadedFlagProvenance(cleared []string) []string {
	if !slices.Contains(cleared, "flag") {
		return cleared
	}
	return slices.DeleteFunc(cleared, func(key string) bool {
		return key == "flag_set_by" || key == "flag_set_at"
	})
}

// identityField reports a page's own identity keys, which a PATCH must never
// name: vault-api refuses task_identifier, and an identity change is not a field
// write.
func identityField(key string) bool {
	switch key {
	case "task_identifier", "goal_identifier", "topic_identifier":
		return true
	}
	return false
}

// changedBody reports whether the markdown body differs, and returns the new
// body when it does. Content carries the whole file (frontmatter block
// included); the body is everything after the closing delimiter.
func changedBody(prev any, nextContent string) (string, bool) {
	var previousContent string
	switch page := prev.(type) {
	case *domain.Task:
		if page != nil {
			previousContent = string(page.Content)
		}
	}
	if previousContent == nextContent {
		return "", false
	}
	return bodyOf(nextContent), true
}

// bodyOf returns the markdown after the frontmatter block. A file with no
// frontmatter block is all body.
func bodyOf(content string) string {
	trimmed := strings.TrimPrefix(content, "---\n")
	if trimmed == content {
		return content
	}
	if end := strings.Index(trimmed, "\n---\n"); end >= 0 {
		return trimmed[end+len("\n---\n"):]
	}
	return ""
}

// rowID is the id a write endpoint resolves: the stable identifier when the page
// carries one, else the page name.
func rowID(identifier, name string) string {
	if identifier != "" {
		return identifier
	}
	return name
}

// identifierOf reads a page's stable identifier from its raw frontmatter.
func identifierOf(raw map[string]any, key string) string {
	value, _ := raw[key].(string)
	return value
}
