// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapiread

import (
	"context"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/ops"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// taskShow serves the single-task read from the source cache with a by-name
// page fallback. The cache holds the rows the board polls, so a warm task costs
// no HTTP; it omits aborted rows and completions older than its lookback, which
// the page fallback covers.
type taskShow struct {
	reader      DocumentReader
	source      *vaultapi.Source
	vaultName   string
	tasksFolder string
}

// NewTaskShow returns the single-task read served from the source cache with a
// by-name document fallback. vaultName is the vault's identity at vault-api
// (not the board's config key); tasksFolder is the vault's tasks directory
// (e.g. "Tasks").
func NewTaskShow(
	reader DocumentReader,
	source *vaultapi.Source,
	vaultName, tasksFolder string,
) ops.ShowOperation {
	return &taskShow{
		reader:      reader,
		source:      source,
		vaultName:   vaultName,
		tasksFolder: tasksFolder,
	}
}

// Execute returns one task's detail. vaultPath and vaultName are the caller's
// view of the vault and are ignored: the source and the client are keyed by the
// vault-api identity this read was constructed with, while the op-set caller
// passes the board's config key.
func (s *taskShow) Execute(
	ctx context.Context,
	vaultPath, vaultName, taskName string,
) (ops.TaskDetail, error) {
	if s.source != nil {
		for _, task := range s.source.Tasks(s.vaultName) {
			if task.Title == taskName || vaultapi.Slugify(task.Title) == taskName {
				return ops.TaskDetail{
					Name:            task.Title,
					Status:          normalizeStatus(task.Status),
					Phase:           task.Phase,
					Assignee:        task.Assignee,
					ClaudeSessionID: deref(task.ClaudeSessionID),
					Vault:           task.Vault,
				}, nil
			}
		}
	}
	if s.reader == nil {
		return ops.TaskDetail{}, errors.Errorf(ctx, "no vault-api page reader configured")
	}
	doc, err := s.reader.Document(ctx, s.vaultName, vaultapi.DocumentKindTask, taskName)
	if err != nil {
		return ops.TaskDetail{}, mapReadError(ctx, err)
	}
	fields := stringFields(doc.Frontmatter)
	name := doc.Title
	if name == "" {
		name = taskName
	}
	return ops.TaskDetail{
		Name:            name,
		Status:          normalizeStatus(fields["status"]),
		Phase:           fields["phase"],
		Assignee:        fields["assignee"],
		ClaudeSessionID: fields["claude_session_id"],
		Vault:           s.vaultName,
		Content:         doc.Body,
		FilePath:        s.tasksFolder + "/" + name + ".md",
	}, nil
}

// normalizeStatus maps the legacy todo status to its canonical value. vault-cli
// reads a row on disk as `status: todo` as `next` — `todo` is an accepted alias,
// not a status of its own — and callers depend on that: approveAndQueue promotes
// a row to `next` only when the read reports `next` or `backlog`, so returning
// the raw value would silently stop an approved inbox row from leaving the todo
// bucket.
func normalizeStatus(status string) string {
	if status == "todo" {
		return "next"
	}
	return status
}
