// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	stderrors "errors"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault/pkg/domain"
	"github.com/bborbe/vault/pkg/storage"
)

// PageReader is the one vault-api read the daily-note storage needs. Client
// satisfies it.
type PageReader interface {
	Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)
}

// The wrappers below put vault-api on the persistence boundary. vault-cli's
// operations keep computing a write — the guards, the phase advance, the
// assignee matrix, the session spawn — and then call WriteTask/WriteGoal/
// WriteTopic with the resulting page. That call is where the page would have hit
// the disk; here it is turned into the equivalent vault-api request instead, so
// vault-api stays the single writer and the write lands through git-rest with a
// change event.
//
// Reads go through vault-api's typed entity content endpoints too. The read a
// write operation needs — find the entity it is about to change, diff it — is a
// live document request that returns the frontmatter map vault-api already
// parsed plus the markdown body, so no non-test code reads a vault page from
// disk or parses frontmatter itself.

// NewTaskStorage returns a storage.TaskStorage whose reads go through reader and
// whose writes go through w. vaultPath is the vault the storage is configured
// for; it is retained for the finder signature. tasksDir is the vault's tasks
// directory, used to resolve a name to a page path when the source has no row.
func NewTaskStorage(
	reader DocumentReader,
	source *Source,
	w Writer,
	vaultPath, tasksDir, vault string,
) storage.TaskStorage {
	return &taskStorage{
		reader:    reader,
		source:    source,
		writer:    w,
		vaultPath: vaultPath,
		tasksDir:  tasksDir,
		vault:     vault,
	}
}

type taskStorage struct {
	reader    DocumentReader
	source    *Source
	writer    Writer
	vaultPath string
	tasksDir  string
	vault     string
}

// WriteTask sends the changed frontmatter to vault-api instead of writing the
// file. A change carrying approved_by is the approve verb — vault-api refuses
// that key through PATCH — so it goes to POST …/approve, which writes the record,
// the phase and the owner exactly as vault-cli's approve does.
func (s *taskStorage) WriteTask(ctx context.Context, vaultPath string, task *domain.Task) error {
	if vaultPath == "" {
		vaultPath = s.vaultPath
	}
	prev, _ := s.FindTaskByName(ctx, vaultPath, task.Name)
	fields, cleared := changedFields(previousMap(prev), task.RawMap())
	// vault-cli records the flag's provenance alongside it, but vault-api writes
	// flag_set_by and flag_set_at itself from the flag value and refuses them as
	// named fields — a 400 unknown_field. They are never sent, whether or not the
	// flag value itself moved (a re-toggle writes only the timestamp).
	delete(fields, "flag_set_by")
	delete(fields, "flag_set_at")
	cleared = dropCascadedFlagProvenance(cleared)
	cleared = dropCascadedSessionHost(fields, cleared)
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

// FindTaskByName reads the task document from vault-api. When the source holds
// a row for name it is used to resolve the document id and page path;
// otherwise the name is read as the document id in the tasks directory, the old
// disk lookup's case.
func (s *taskStorage) FindTaskByName(
	ctx context.Context, vaultPath string, name string,
) (*domain.Task, error) {
	if s.source != nil {
		for _, row := range s.source.Tasks(s.vault) {
			if row.Title != name && Slugify(row.Title) != name && row.ID != name {
				continue
			}
			pagePath := row.Path
			if pagePath == "" {
				pagePath = s.tasksDir + "/" + row.Title + ".md"
			}
			doc, err := s.reader.Document(ctx, s.vault, DocumentKindTask, rowID(row.ID, row.Title))
			if err != nil {
				return nil, findError(ctx, err, name)
			}
			return taskFromDocument(s.vaultPath, pagePath, doc), nil
		}
	}
	doc, err := s.reader.Document(ctx, s.vault, DocumentKindTask, name)
	if err != nil {
		return nil, findError(ctx, err, name)
	}
	return taskFromDocument(s.vaultPath, s.tasksDir+"/"+name+".md", doc), nil
}

// ListTasks reads every task page through the reader, skipping an unreadable
// page the way vault-cli's ListTasks does. It reads the source's rows so the
// full frontmatter reaches the caller.
func (s *taskStorage) ListTasks(ctx context.Context, vaultPath string) ([]*domain.Task, error) {
	tasks, _, err := s.listTasks(ctx)
	return tasks, err
}

// ListTasksStrict reads every task page and fails on the first unreadable page.
func (s *taskStorage) ListTasksStrict(
	ctx context.Context, vaultPath string,
) ([]*domain.Task, error) {
	if s.source == nil {
		return nil, nil
	}
	rows := s.source.Tasks(s.vault)
	tasks := make([]*domain.Task, 0, len(rows))
	for _, row := range rows {
		doc, docErr := s.reader.Document(ctx, s.vault, DocumentKindTask, rowID(row.ID, row.Title))
		if docErr != nil {
			return nil, errors.Wrapf(ctx, docErr, "read task %s", row.Path)
		}
		pagePath := row.Path
		if pagePath == "" {
			pagePath = s.tasksDir + "/" + row.Title + ".md"
		}
		tasks = append(tasks, taskFromDocument(s.vaultPath, pagePath, doc))
	}
	return tasks, nil
}

// ListTasksTolerant reads every task page and names the ones it skipped.
func (s *taskStorage) ListTasksTolerant(
	ctx context.Context, vaultPath string,
) ([]*domain.Task, []string, error) {
	return s.listTasks(ctx)
}

// listTasks reads every task page from the source's rows, returning the
// readable set and the names of the pages it skipped. A nil source serves no
// tasks rather than panicking.
func (s *taskStorage) listTasks(
	ctx context.Context,
) ([]*domain.Task, []string, error) {
	if s.source == nil {
		return nil, nil, nil
	}
	rows := s.source.Tasks(s.vault)
	tasks := make([]*domain.Task, 0, len(rows))
	var skipped []string
	for _, row := range rows {
		doc, docErr := s.reader.Document(ctx, s.vault, DocumentKindTask, rowID(row.ID, row.Title))
		if docErr != nil {
			skipped = append(skipped, row.Title)
			continue
		}
		pagePath := row.Path
		if pagePath == "" {
			pagePath = s.tasksDir + "/" + row.Title + ".md"
		}
		tasks = append(tasks, taskFromDocument(s.vaultPath, pagePath, doc))
	}
	return tasks, skipped, nil
}

// NewGoalStorage returns a storage.GoalStorage whose reads go through reader and
// whose writes go through w. source supplies the goal titles a slug lookup
// resolves against; goalsDir is the vault's goals directory, used to address the
// page once a title is known.
func NewGoalStorage(
	reader DocumentReader, source *Source, w Writer, vaultPath, goalsDir, vault string,
) storage.GoalStorage {
	return &goalStorage{
		reader:    reader,
		source:    source,
		writer:    w,
		vaultPath: vaultPath,
		goalsDir:  goalsDir,
		vault:     vault,
	}
}

type goalStorage struct {
	reader    DocumentReader
	source    *Source
	writer    Writer
	vaultPath string
	goalsDir  string
	vault     string
}

// WriteGoal sends the changed frontmatter to vault-api.
func (s *goalStorage) WriteGoal(ctx context.Context, goal *domain.Goal) error {
	prev, _ := s.FindGoalByName(ctx, s.vaultPath, goal.Name)
	fields, cleared := changedFields(previousMap(prev), goal.RawMap())
	// vault-cli records the flag's provenance alongside it, but vault-api's
	// goal/topic PATCH writes flag_set_by and flag_set_at itself from the flag
	// value and refuses them as named fields (entityAllowedFields excludes both).
	// They are never sent, whether or not the flag value itself moved.
	delete(fields, "flag_set_by")
	delete(fields, "flag_set_at")
	cleared = dropCascadedFlagProvenance(cleared)
	cleared = dropCascadedSessionHost(fields, cleared)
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

// FindGoalByName reads the goal document from vault-api. When the name does not
// resolve it is retried as a slug: the board addresses a goal by slug while the
// file is named by title, and every goal write fails at this lookup otherwise.
func (s *goalStorage) FindGoalByName(
	ctx context.Context, vaultPath string, name string,
) (*domain.Goal, error) {
	doc, err := s.reader.Document(ctx, s.vault, DocumentKindGoal, name)
	if err == nil {
		title := s.resolvedTitle(name)
		return goalFromDocument(s.vaultPath, s.goalsDir+"/"+title+".md", doc), nil
	}
	if s.source != nil {
		rows := s.source.Goals(s.vault)
		titles := make([]string, 0, len(rows))
		for _, row := range rows {
			titles = append(titles, row.Title)
		}
		if resolved, ok := ResolveSluggedFilename(titles, name); ok {
			if bySlug, slugErr := s.reader.Document(
				ctx, s.vault, DocumentKindGoal, resolved,
			); slugErr == nil {
				return goalFromDocument(s.vaultPath, s.goalsDir+"/"+resolved+".md", bySlug), nil
			}
		}
	}
	return nil, findError(ctx, err, name)
}

// resolvedTitle maps a goal id (title, slug or identifier) to the page title the
// source cache knows, so the built entity carries its real name. An id the
// source does not hold is returned unchanged.
func (s *goalStorage) resolvedTitle(name string) string {
	if s.source == nil {
		return name
	}
	for _, row := range s.source.Goals(s.vault) {
		if row.Title == name || Slugify(row.Title) == name || row.ID == name {
			return row.Title
		}
	}
	return name
}

// NewTopicStorage returns a storage.TopicStorage whose reads go through reader
// and whose writes go through w. source resolves a board id to a page path for
// the list reads; topicsDir is the vault's topics directory, used to resolve a
// slug to the page name when the caller addressed the topic by slug.
func NewTopicStorage(
	reader DocumentReader, source *Source, w Writer, vaultPath, topicsDir, vault string,
) storage.TopicStorage {
	return &topicStorage{
		reader:    reader,
		source:    source,
		writer:    w,
		vaultPath: vaultPath,
		topicsDir: topicsDir,
		vault:     vault,
	}
}

type topicStorage struct {
	reader    DocumentReader
	source    *Source
	writer    Writer
	vaultPath string
	topicsDir string
	vault     string
}

// WriteTopic sends the changed frontmatter to vault-api.
func (s *topicStorage) WriteTopic(ctx context.Context, topic *domain.Topic) error {
	prev, _ := s.FindTopicByName(ctx, s.vaultPath, topic.Name)
	fields, cleared := changedFields(previousMap(prev), topic.RawMap())
	// The provenance keys are vault-api's to write from the flag value, on the
	// same terms as WriteGoal.
	delete(fields, "flag_set_by")
	delete(fields, "flag_set_at")
	cleared = dropCascadedFlagProvenance(cleared)
	cleared = dropCascadedSessionHost(fields, cleared)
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

// FindTopicByName reads the topic document from vault-api. When the name does
// not resolve it is retried as a slug: the board addresses a topic by slug
// while the file is named by title, and every topic write fails at this lookup
// otherwise.
func (s *topicStorage) FindTopicByName(
	ctx context.Context, vaultPath string, name string,
) (*domain.Topic, error) {
	doc, err := s.reader.Document(ctx, s.vault, DocumentKindTopic, name)
	if err == nil {
		title := s.resolvedTitle(name)
		return topicFromDocument(s.vaultPath, s.topicsDir+"/"+title+".md", doc), nil
	}
	if s.source != nil {
		rows := s.source.Topics(s.vault)
		titles := make([]string, 0, len(rows))
		for _, row := range rows {
			titles = append(titles, row.Title)
		}
		if resolved, ok := ResolveSluggedFilename(titles, name); ok {
			if bySlug, slugErr := s.reader.Document(
				ctx, s.vault, DocumentKindTopic, resolved,
			); slugErr == nil {
				return topicFromDocument(s.vaultPath, s.topicsDir+"/"+resolved+".md", bySlug), nil
			}
		}
	}
	return nil, findError(ctx, err, name)
}

// resolvedTitle maps a topic id (title, slug or identifier) to the page title
// the source cache knows, so the built entity carries its real name. An id the
// source does not hold is returned unchanged.
func (s *topicStorage) resolvedTitle(name string) string {
	if s.source == nil {
		return name
	}
	for _, row := range s.source.Topics(s.vault) {
		if row.Title == name || Slugify(row.Title) == name || row.ID == name {
			return row.Title
		}
	}
	return name
}

// ListTopics reads every topic page through the reader, walking the source's
// rows. An unreadable page is skipped, matching vault-cli's ListTopics. A nil
// source serves no topics rather than panicking.
func (s *topicStorage) ListTopics(
	ctx context.Context, vaultPath string,
) ([]*domain.Topic, error) {
	if s.source == nil {
		return nil, nil
	}
	rows := s.source.Topics(s.vault)
	topics := make([]*domain.Topic, 0, len(rows))
	for _, row := range rows {
		doc, docErr := s.reader.Document(ctx, s.vault, DocumentKindTopic, rowID(row.ID, row.Title))
		if docErr != nil {
			continue
		}
		pagePath := row.Path
		if pagePath == "" {
			pagePath = s.topicsDir + "/" + row.Title + ".md"
		}
		topics = append(topics, topicFromDocument(s.vaultPath, pagePath, doc))
	}
	return topics, nil
}

// documentName returns the page name a document read carries: the title
// vault-api returns when it has one, otherwise the page path's base name.
func documentName(pagePath string, doc *EntityDocument) string {
	if doc != nil && doc.Title != "" {
		return doc.Title
	}
	return strings.TrimSuffix(path.Base(pagePath), ".md")
}

// taskFromDocument builds the vault-cli task from a vault-api document: the
// frontmatter map vault-api already parsed and the markdown body. FilePath is
// the absolute path the WorkOn launch prompt embeds, so vaultPath is joined
// with the vault-relative page path.
func taskFromDocument(vaultPath, pagePath string, doc *EntityDocument) *domain.Task {
	return domain.NewTask(
		doc.Frontmatter,
		domain.FileMetadata{
			Name:     documentName(pagePath, doc),
			FilePath: filepath.Join(vaultPath, pagePath),
		},
		domain.Content(doc.Body),
	)
}

// goalFromDocument builds the vault-cli goal from a vault-api document, joining
// vaultPath with the vault-relative page path for the absolute FilePath.
func goalFromDocument(vaultPath, pagePath string, doc *EntityDocument) *domain.Goal {
	return domain.NewGoal(
		doc.Frontmatter,
		domain.FileMetadata{
			Name:     documentName(pagePath, doc),
			FilePath: filepath.Join(vaultPath, pagePath),
		},
		domain.Content(doc.Body),
	)
}

// topicFromDocument builds the vault-cli topic from a vault-api document,
// joining vaultPath with the vault-relative page path for the absolute FilePath.
func topicFromDocument(vaultPath, pagePath string, doc *EntityDocument) *domain.Topic {
	return domain.NewTopic(
		doc.Frontmatter,
		domain.FileMetadata{
			Name:     documentName(pagePath, doc),
			FilePath: filepath.Join(vaultPath, pagePath),
		},
		domain.Content(doc.Body),
	)
}

// findError maps a vault-api not-found to vault-cli's ErrNotFound so callers that
// classify a miss with errors.Is keep working; every other error passes through.
func findError(ctx context.Context, err error, name string) error {
	var notFound NotFoundError
	if stderrors.As(err, &notFound) {
		return errors.Wrapf(ctx, storage.ErrNotFound, "%s", name)
	}
	return err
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

// dropCascadedSessionHost removes claude_session_host from the clear list.
//
// The vault library drops the host whenever the session id changes or goes away.
// vault-api does the same inside the id's own DELETE or PATCH, and it refuses a
// DELETE of the host with 400 field_not_clearable, which would fail the whole
// session clear. When only the host goes away, it is blanked in the PATCH, which
// vault-api stores as a removal.
func dropCascadedSessionHost(fields map[string]any, cleared []string) []string {
	const hostKey = "claude_session_host"
	if !slices.Contains(cleared, hostKey) {
		return cleared
	}
	if _, replaced := fields[sessionResetField]; !replaced &&
		!slices.Contains(cleared, sessionResetField) {
		fields[hostKey] = ""
	}
	return slices.DeleteFunc(cleared, func(key string) bool { return key == hostKey })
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
// body when it does. Content carries the markdown body alone: vault-api already
// parsed the frontmatter out of the page and the body is what its document
// endpoints return.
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
	return nextContent, true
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
