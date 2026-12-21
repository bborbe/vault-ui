// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapiread

import (
	"context"
	"sort"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/ops"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// entityShow serves a single goal or topic read. It always makes one document
// request: the list endpoint does not carry claude_session_started, so the read
// takes the frontmatter vault-api already parsed from the page.
type entityShow struct {
	reader    DocumentReader
	vaultName string
	folder    string
	kind      vaultapi.DocumentKind
	// lookup resolves the id a route sends to the page's title. Routes address a
	// goal or topic by its slug as often as by its title, and vault-cli's
	// FindGoalByName resolved that by reading the directory; this read is
	// disk-free, so it resolves against the source cache instead. Nil when there
	// is no cache (the cleanup sweep), where the caller addresses by title.
	lookup func(id string) (title string, ok bool)
}

// NewGoalShow returns the single-goal read, served from the vault-api goal
// document endpoint. vaultName is the vault's identity at vault-api; goalsFolder
// is the vault's goals directory (e.g. "Goals"). source may be nil, in which
// case an id is taken to be the page title.
func NewGoalShow(
	reader DocumentReader,
	source *vaultapi.Source,
	vaultName, goalsFolder string,
) ops.EntityShowOperation {
	show := &entityShow{
		reader:    reader,
		vaultName: vaultName,
		folder:    goalsFolder,
		kind:      vaultapi.DocumentKindGoal,
	}
	if source != nil {
		show.lookup = func(id string) (string, bool) {
			for _, goal := range source.Goals(vaultName) {
				if goal.Title == id || vaultapi.Slugify(goal.Title) == id {
					return goal.Title, true
				}
			}
			return "", false
		}
	}
	return show
}

// NewTopicShow returns the single-topic read on the same terms as NewGoalShow.
func NewTopicShow(
	reader DocumentReader,
	source *vaultapi.Source,
	vaultName, topicsFolder string,
) ops.EntityShowOperation {
	show := &entityShow{
		reader:    reader,
		vaultName: vaultName,
		folder:    topicsFolder,
		kind:      vaultapi.DocumentKindTopic,
	}
	if source != nil {
		show.lookup = func(id string) (title string, ok bool) {
			for _, topic := range source.Topics(vaultName) {
				if topic.Title == id || vaultapi.Slugify(topic.Title) == id {
					return topic.Title, true
				}
			}
			return "", false
		}
	}
	return show
}

// Execute returns one goal's or topic's detail. vaultPath and vaultName are the
// caller's view of the vault and are ignored, for the same reason the task read
// ignores them: the client is keyed by the vault-api identity this read was
// constructed with.
func (s *entityShow) Execute(
	ctx context.Context,
	vaultPath, vaultName, entityName string,
) (ops.EntityShowResult, error) {
	if s.reader == nil {
		return ops.EntityShowResult{}, errors.Errorf(ctx, "no vault-api page reader configured")
	}
	title := entityName
	if s.lookup != nil {
		if resolved, ok := s.lookup(entityName); ok {
			title = resolved
		}
	}
	doc, err := s.reader.Document(ctx, s.vaultName, s.kind, title)
	if err != nil {
		return ops.EntityShowResult{}, mapReadError(ctx, err)
	}
	fields := stringFields(doc.Frontmatter)
	name := doc.Title
	if name == "" {
		name = title
	}
	return ops.EntityShowResult{
		Name:       name,
		FilePath:   s.folder + "/" + name + ".md",
		Vault:      s.vaultName,
		Fields:     fields,
		FieldOrder: sortedKeys(fields),
		Content:    doc.Body,
	}, nil
}

// sortedKeys returns the map's keys in ascending order. FieldOrder is
// informational; the consumers read the map.
func sortedKeys(fields map[string]string) []string {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
