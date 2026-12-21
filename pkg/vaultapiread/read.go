// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package vaultapiread serves the board's single-row reads — one task, one goal,
// one topic — from vault-api instead of a local file read.
//
// It deliberately has no filesystem access: the document arrives from the
// vault-api client with its frontmatter already parsed, and a page the client
// reports missing comes back as pageerr.ErrNotFound so the route layer can
// answer 404 without importing vault-cli's storage package. The package is a
// leaf: it holds no state beyond what a constructor is given.
package vaultapiread

import (
	"context"
	stderrors "errors"
	"fmt"

	"github.com/bborbe/errors"

	"github.com/bborbe/vault-ui/pkg/pageerr"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// DocumentReader is the one vault-api read this package needs: the typed
// entity content endpoints, which carry the frontmatter map vault-api already
// parsed and the markdown body. vaultapi.Client satisfies it.
type DocumentReader interface {
	Document(
		ctx context.Context,
		vaultName string,
		kind vaultapi.DocumentKind,
		id string,
	) (*vaultapi.EntityDocument, error)
}

// mapReadError turns vault-api's not-found into vault-ui's sentinel and wraps
// every other error.
func mapReadError(ctx context.Context, err error) error {
	var notFound vaultapi.NotFoundError
	if stderrors.As(err, &notFound) {
		return pageerr.ErrNotFound
	}
	return errors.Wrap(ctx, err, "read page")
}

// stringFields renders the frontmatter map vault-api returned as the string map
// the show consumers read. A string is returned unchanged; every other value —
// including the time.Time an unquoted YAML datetime parses to — is rendered
// with %v.
func stringFields(frontmatter map[string]any) map[string]string {
	fields := make(map[string]string, len(frontmatter))
	for key, value := range frontmatter {
		fields[key] = stringify(value)
	}
	return fields
}

// stringify renders a frontmatter value as the string a caller reads. A string
// is returned unchanged; every other value — including the time.Time an
// unquoted YAML datetime parses to — is rendered with %v.
func stringify(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprintf("%v", value)
}

// deref returns the pointed-to value, or the empty string for nil.
func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
