// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/google/uuid"

	"github.com/bborbe/vault-ui/pkg/factory"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	vaultuiopsmocks "github.com/bborbe/vault-ui/pkg/vaultuiops/mocks"
)

// sentinelReader answers every page read with a name the disk does not carry, so
// a read that still went through vault-cli's storage returns the disk name and
// the test fails.
type sentinelReader struct{}

func (s *sentinelReader) Page(_ context.Context, _, pagePath string) (*vaultapi.Page, error) {
	name := strings.TrimSuffix(path.Base(pagePath), ".md")
	return &vaultapi.Page{
		Name:    "Sentinel " + name,
		Vault:   "private-personal",
		Path:    pagePath,
		Content: "---\nstatus: in_progress\n---\n",
	}, nil
}

func (s *sentinelReader) Document(
	_ context.Context, _ string, _ vaultapi.DocumentKind, id string,
) (*vaultapi.EntityDocument, error) {
	return &vaultapi.EntityDocument{
		Title:       "Sentinel " + id,
		Frontmatter: map[string]any{"status": "in_progress"},
		Body:        "# Sentinel\n",
	}, nil
}

// TestOpSetReadsUseClient proves the three single-row reads answer from the
// vault-api reader rather than from a vault file: a decoy task exists on disk,
// and every read must return the sentinel's name instead.
func TestOpSetReadsUseClient(t *testing.T) {
	vaultDir := t.TempDir()
	for _, dir := range []string{"Tasks", "Goals", "23 Topics"} {
		if err := os.MkdirAll(filepath.Join(vaultDir, dir), 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(
		filepath.Join(vaultDir, "Tasks", "Disk Task.md"),
		[]byte("---\nstatus: next\n---\n# Disk Task\n"), 0o600,
	); err != nil {
		t.Fatalf("write decoy: %v", err)
	}

	vault := &config.Vault{
		Path:      vaultDir,
		Name:      "test",
		TasksDir:  "Tasks",
		GoalsDir:  "Goals",
		TopicsDir: "23 Topics",
	}
	set := factory.CreateOpSet(
		vault,
		"private-personal",
		libtime.NewCurrentDateTime(),
		ops.NewEscalationPublisher("", "", ops.NewKafkaNotificationSenderFactory()),
		&vaultuiopsmocks.SessionAdapter{},
		ops.NewInteractionCounter("", ""),
		uuid.NewString,
		newDiskWriter(vault),
		&sentinelReader{},
		nil,
	)

	ctx := context.Background()
	task, err := set.Show.Execute(ctx, vaultDir, "test", "Disk Task")
	if err != nil {
		t.Fatalf("task read: unexpected error: %v", err)
	}
	t.Logf("task Name=%q", task.Name)
	if task.Name != "Sentinel Disk Task" {
		t.Fatalf("task read did not use the vault-api reader: Name=%q", task.Name)
	}

	goal, err := set.GoalShow.Execute(ctx, vaultDir, "test", "Disk Goal")
	if err != nil {
		t.Fatalf("goal read: unexpected error: %v", err)
	}
	t.Logf("goal Name=%q", goal.Name)
	if goal.Name != "Sentinel Disk Goal" {
		t.Fatalf("goal read did not use the vault-api reader: Name=%q", goal.Name)
	}

	topic, err := set.TopicShow.Execute(ctx, vaultDir, "test", "Disk Topic")
	if err != nil {
		t.Fatalf("topic read: unexpected error: %v", err)
	}
	t.Logf("topic Name=%q", topic.Name)
	if topic.Name != "Sentinel Disk Topic" {
		t.Fatalf("topic read did not use the vault-api reader: Name=%q", topic.Name)
	}
}
