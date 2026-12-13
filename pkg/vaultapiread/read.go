// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package vaultapiread serves the board's single-row reads — one task, one goal,
// one topic — from vault-api instead of a local file read.
//
// It deliberately has no filesystem access: the page arrives as bytes from the
// vault-api client, and a page the client reports missing comes back as
// pageerr.ErrNotFound so the route layer can answer 404 without importing
// vault-cli's storage package. The package is a leaf: it holds no state beyond
// what a constructor is given.
package vaultapiread

import (
	"context"
	stderrors "errors"
	"fmt"
	"strings"

	"github.com/bborbe/errors"
	yamlv3 "go.yaml.in/yaml/v3"

	"github.com/bborbe/vault-ui/pkg/pageerr"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// PageReader is the one vault-api read this package needs. vaultapi.Client
// satisfies it.
type PageReader interface {
	Page(ctx context.Context, vaultName string, pagePath string) (*vaultapi.Page, error)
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

// parseFrontmatter reads a page's frontmatter block into a string map. A page
// without a leading block, or with an unterminated one, yields an empty map
// rather than an error: the callers only read the fields that are present.
func parseFrontmatter(content string) map[string]string {
	fields := map[string]string{}
	if !strings.HasPrefix(content, "---\n") {
		return fields
	}
	block := strings.TrimPrefix(content, "---\n")
	end := strings.Index(block, "\n---\n")
	if end < 0 {
		return fields
	}
	var raw map[string]any
	if err := yamlv3.Unmarshal([]byte(block[:end]), &raw); err != nil {
		return fields
	}
	for key, value := range raw {
		fields[key] = stringify(value)
	}
	return fields
}

// stringify renders a frontmatter value as the string a caller reads. A string
// is returned unchanged; every other value — including the time.Time an
// unquoted YAML datetime parses to — is rendered with %v, mirroring vault-cli's
// FrontmatterMap.GetString.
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
