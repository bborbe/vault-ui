// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"net/url"

	"github.com/bborbe/errors"
)

// DocumentKind selects the vault-api content endpoint a document read targets.
type DocumentKind string

const (
	// DocumentKindTask reads GET /api/v1/tasks/{id}.
	DocumentKindTask DocumentKind = "task"
	// DocumentKindGoal reads GET /api/v1/goals/{id}/content.
	DocumentKindGoal DocumentKind = "goal"
	// DocumentKindTopic reads GET /api/v1/topics/{id}/content.
	DocumentKindTopic DocumentKind = "topic"
)

// EntityDocument is one entity page read through vault-api's typed content
// endpoints: the frontmatter map vault-api already parsed and the markdown body
// after it. Vault-ui reads these two fields and parses no frontmatter itself.
type EntityDocument struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Frontmatter map[string]any `json:"frontmatter"`
	Body        string         `json:"body"`
	Members     []string       `json:"members"`
}

// DocumentReader reads one entity's typed document from vault-api. Client
// satisfies it. It is separate from Client on the same terms as
// ReadinessClient: the list-only fakes need not answer it.
type DocumentReader interface {
	Document(
		ctx context.Context,
		vaultName string,
		kind DocumentKind,
		id string,
	) (*EntityDocument, error)
}

// Document reads one entity document from the content endpoint its kind names.
// A 404 becomes a NotFoundError; every other failure is a plain error.
func (c *client) Document(
	ctx context.Context,
	vaultName string,
	kind DocumentKind,
	id string,
) (*EntityDocument, error) {
	path, ok := documentPath(kind, id, vaultName)
	if !ok {
		return nil, errors.Errorf(ctx, "unknown document kind %q", kind)
	}
	var body EntityDocument
	if err := c.get(ctx, path, &body); err != nil {
		return nil, err
	}
	return &body, nil
}

// documentPath builds the content endpoint path for kind, with the id escaped
// and the vault query parameter appended only when one is configured.
func documentPath(kind DocumentKind, id, vaultName string) (string, bool) {
	escaped := url.PathEscape(id)
	switch kind {
	case DocumentKindTask:
		return "/api/v1/tasks/" + escaped + vaultQuery(vaultName), true
	case DocumentKindGoal:
		return "/api/v1/goals/" + escaped + "/content" + vaultQuery(vaultName), true
	case DocumentKindTopic:
		return "/api/v1/topics/" + escaped + "/content" + vaultQuery(vaultName), true
	default:
		return "", false
	}
}
