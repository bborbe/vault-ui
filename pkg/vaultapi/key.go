// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import "path/filepath"

// SnapshotKey identifies one indexed folder the board's snapshot store keys on:
// the vault's identity — its vault-api vault name — plus its root and
// vault-relative pages dir. It replaces the page index's key so the board no
// longer imports the page index.
//
// The vault name is part of the key because the store invalidates by vault name.
// A key built from the path alone would let two configured vaults that resolve
// to the same path share one entry while reading different revisions, and the
// second vault would silently be served the first's rows.
type SnapshotKey struct {
	VaultName string
	VaultPath string
	PagesDir  string
}

// NewSnapshotKey builds a SnapshotKey, cleaning the path parts like the
// page-index key did.
func NewSnapshotKey(vaultName, vaultPath, pagesDir string) SnapshotKey {
	return SnapshotKey{
		VaultName: vaultName,
		VaultPath: filepath.Clean(vaultPath),
		PagesDir:  filepath.Clean(pagesDir),
	}
}
