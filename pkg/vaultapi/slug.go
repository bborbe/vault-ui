// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"os"
	"path/filepath"
	"strings"
)

// Slugify reduces a page title to the identifier the board addresses it by:
// lowercase, every run of non-alphanumerics collapsed to one hyphen, no leading
// or trailing hyphen. "A Flag Starts the Work It Names" becomes
// "a-flag-starts-the-work-it-names", which is the id vault-api's goal list
// reports for that page.
func Slugify(title string) string {
	var builder strings.Builder
	previousHyphen := true
	for _, r := range strings.ToLower(title) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			builder.WriteRune(r)
			previousHyphen = false
		case !previousHyphen:
			builder.WriteRune('-')
			previousHyphen = true
		}
	}
	return strings.TrimSuffix(builder.String(), "-")
}

// ResolveSluggedFilename finds the page name whose slug matches id. The board
// addresses a goal by its slug while the file is named by its title, and
// vault-cli resolves by filename, so a slug lookup misses. Returns false when no
// page in the directory slugs to id, or when the directory cannot be read.
func ResolveSluggedFilename(vaultPath, dir, id string) (string, bool) {
	entries, err := os.ReadDir(filepath.Join(vaultPath, dir))
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".md")
		if Slugify(name) == id {
			return name, true
		}
	}
	return "", false
}
