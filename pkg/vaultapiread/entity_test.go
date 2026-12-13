// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapiread_test

import (
	"context"
	"testing"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultapiread"
)

const entityFixture = "---\nstatus: in_progress\nphase: execution\nassignee: bborbe\n" +
	"claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd\n" +
	"claude_session_started: 2026-12-12T12:00:00Z\n---\n"

func TestShowEntityCarriesFrontmatterFields(t *testing.T) {
	reader := &fakeReader{pages: map[string]*vaultapi.Page{
		"Goals/Show Fixture Goal.md": {
			Name:    "Show Fixture Goal",
			Vault:   "private-personal",
			Path:    "Goals/Show Fixture Goal.md",
			Content: entityFixture + "# Show Fixture Goal\n",
		},
		"23 Topics/Show Fixture Topic.md": {
			Name:    "Show Fixture Topic",
			Vault:   "private-personal",
			Path:    "23 Topics/Show Fixture Topic.md",
			Content: entityFixture + "# Show Fixture Topic\n",
		},
	}}
	ctx := context.Background()

	goal, err := vaultapiread.NewGoalShow(reader, nil, "private-personal", "Goals").
		Execute(ctx, "/vault", "config-key", "Show Fixture Goal")
	if err != nil {
		t.Fatalf("goal read: unexpected error: %v", err)
	}
	t.Logf("goal fields=%v", goal.Fields)
	assertEntityFields(t, "goal", goal.Name, goal.Vault, goal.Fields)

	topic, err := vaultapiread.NewTopicShow(reader, nil, "private-personal", "23 Topics").
		Execute(ctx, "/vault", "config-key", "Show Fixture Topic")
	if err != nil {
		t.Fatalf("topic read: unexpected error: %v", err)
	}
	t.Logf("topic fields=%v", topic.Fields)
	assertEntityFields(t, "topic", topic.Name, topic.Vault, topic.Fields)
}

// assertEntityFields checks the name, the vault and every frontmatter field the
// named consumers read.
func assertEntityFields(
	t *testing.T,
	kind, name, vault string,
	fields map[string]string,
) {
	t.Helper()
	wantName := "Show Fixture Goal"
	if kind == "topic" {
		wantName = "Show Fixture Topic"
	}
	if name != wantName {
		t.Fatalf("%s Name: want %q, got %q", kind, wantName, name)
	}
	if vault != "private-personal" {
		t.Fatalf("%s Vault: want %q, got %q", kind, "private-personal", vault)
	}
	for key, want := range map[string]string{
		"status":            "in_progress",
		"phase":             "execution",
		"assignee":          "bborbe",
		"claude_session_id": "3f2a1c4e-0000-4000-8000-00000000abcd",
	} {
		if got := fields[key]; got != want {
			t.Fatalf("%s Fields[%q]: want %q, got %q", kind, key, want, got)
		}
	}
	if fields["claude_session_started"] == "" {
		t.Fatalf("%s Fields[claude_session_started]: must be parsed out of the page", kind)
	}
}
