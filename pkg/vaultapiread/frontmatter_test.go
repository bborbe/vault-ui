// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapiread

import "testing"

func TestParseFrontmatter(t *testing.T) {
	normal := parseFrontmatter("---\nstatus: in_progress\nphase: execution\n---\n# Body\n")
	if normal["status"] != "in_progress" || normal["phase"] != "execution" {
		t.Fatalf("normal block not parsed: %+v", normal)
	}

	datetime := parseFrontmatter("---\nclaude_session_started: 2026-12-12T12:00:00Z\n---\n")
	if datetime["claude_session_started"] == "" {
		t.Fatalf("an unquoted datetime must still yield a value: %+v", datetime)
	}

	if none := parseFrontmatter("# No frontmatter\n"); len(none) != 0 {
		t.Fatalf("want an empty map without a frontmatter block, got %+v", none)
	}

	if unterminated := parseFrontmatter("---\nstatus: next\n"); len(unterminated) != 0 {
		t.Fatalf("want an empty map for an unterminated block, got %+v", unterminated)
	}
}
