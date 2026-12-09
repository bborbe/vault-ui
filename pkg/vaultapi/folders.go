// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"net/url"
)

// Folders is a vault's hierarchy directories as vault-api reports them: one
// ordered list plus the same names partitioned per category.
//
// It replaces the board's own vault-root scan, which existed only to answer
// "what is the Goals folder called here". Reading it from vault-api keeps the
// vault's directory layout in the one process that already indexes it.
type Folders struct {
	Vault      string   `json:"vault"`
	Folders    []string `json:"folders"`
	Themes     []string `json:"themes"`
	Objectives []string `json:"objectives"`
	Goals      []string `json:"goals"`
	Tasks      []string `json:"tasks"`
}

// GoalsFolder returns the first Goals folder name, or fallback when the vault
// reports none. The board needs a single folder name to derive a session's
// project directory from, and an empty answer is a vault shape the board still
// has to render.
func (f Folders) GoalsFolder(fallback string) string {
	if len(f.Goals) > 0 {
		return f.Goals[0]
	}
	return fallback
}

// Folders reads GET /api/v1/folders?vault={name}. An empty vaultName selects
// the service's primary vault, exactly as the page reads do.
func (c *client) Folders(ctx context.Context, vaultName string) (Folders, error) {
	var body Folders
	path := "/api/v1/folders"
	if vaultName != "" {
		path += "?" + url.Values{"vault": []string{vaultName}}.Encode()
	}
	if err := c.get(ctx, path, &body); err != nil {
		return Folders{}, err
	}
	return body, nil
}
