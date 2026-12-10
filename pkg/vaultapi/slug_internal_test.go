// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSlugifyMatchesTheBoardsGoalIds(t *testing.T) {
	cases := map[string]string{
		"A Flag Starts the Work It Names":                                        "a-flag-starts-the-work-it-names",
		"A2A k8s Workers Are Prod-Ready":                                         "a2a-k8s-workers-are-prod-ready",
		"A Merge Promotes Itself Through Health Gates and Rolls Back on Failure": "a-merge-promotes-itself-through-health-gates-and-rolls-back-on-failure",
		"2026 futures and Options":                                               "2026-futures-and-options",
	}
	for title, want := range cases {
		if got := slugify(title); got != want {
			t.Fatalf("slugify(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestResolveSluggedFilenameFindsTheTitleNamedFile(t *testing.T) {
	dir := t.TempDir()
	goals := filepath.Join(dir, "24 Goals")
	if err := os.MkdirAll(goals, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	file := filepath.Join(goals, "A Flag Starts the Work It Names.md")
	if err := os.WriteFile(file, []byte("---\npage_type: goal\n---\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	name, ok := resolveSluggedFilename(dir, "24 Goals", "a-flag-starts-the-work-it-names")
	if !ok {
		t.Fatal("want the slug to resolve to the title-named file")
	}
	if name != "A Flag Starts the Work It Names" {
		t.Fatalf("resolved %q", name)
	}

	if _, ok := resolveSluggedFilename(dir, "24 Goals", "no-such-goal"); ok {
		t.Fatal("an unknown slug must not resolve")
	}
}
