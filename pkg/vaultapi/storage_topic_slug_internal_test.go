// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/storage"
)

// recordingTopicStorage answers only for the name it is told to accept and
// records every lookup it receives. A double that succeeds for any input would
// let the slug fallback pass without ever being exercised.
type recordingTopicStorage struct {
	accept string
	calls  []string
}

func (r *recordingTopicStorage) WriteTopic(ctx context.Context, topic *domain.Topic) error {
	return errors.New("not used by this test")
}

func (r *recordingTopicStorage) FindTopicByName(
	ctx context.Context, vaultPath string, name string,
) (*domain.Topic, error) {
	r.calls = append(r.calls, name)
	if name != r.accept {
		return nil, errors.New("topic not found: " + name)
	}
	return domain.NewTopic(map[string]any{"page_type": "topic"}, domain.FileMetadata{}, ""), nil
}

func (r *recordingTopicStorage) ListTopics(
	ctx context.Context, vaultPath string,
) ([]*domain.Topic, error) {
	return nil, errors.New("not used by this test")
}

var _ storage.TopicStorage = &recordingTopicStorage{}

// TestTopicStorageFindTopicByNameFallsBackToTheSlug pins the call site, not just
// the helper: the first lookup carries the slug the board sends and fails, the
// second carries the resolved page title and succeeds.
func TestTopicStorageFindTopicByNameFallsBackToTheSlug(t *testing.T) {
	vaultPath := t.TempDir()
	topicsDir := "23 Topics"
	if err := os.MkdirAll(filepath.Join(vaultPath, topicsDir), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	page := filepath.Join(vaultPath, topicsDir, "A Flag Starts the Work It Names.md")
	if err := os.WriteFile(page, []byte("---\npage_type: topic\n---\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	disk := &recordingTopicStorage{accept: "A Flag Starts the Work It Names"}
	topicStorage := NewTopicStorage(disk, nil, vaultPath, topicsDir, "private-personal")

	topic, err := topicStorage.FindTopicByName(
		context.Background(), vaultPath, "a-flag-starts-the-work-it-names",
	)
	if err != nil {
		t.Fatalf("want the slug to resolve through the fallback, got: %v", err)
	}
	if topic == nil {
		t.Fatal("want the resolved topic")
	}
	want := []string{"a-flag-starts-the-work-it-names", "A Flag Starts the Work It Names"}
	if len(disk.calls) != len(want) {
		t.Fatalf("calls = %v, want %v", disk.calls, want)
	}
	for i := range want {
		if disk.calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", disk.calls, want)
		}
	}
}

// TestTopicStorageFindTopicByNameDoesNotFallBackForAnUnknownSlug keeps the
// original lookup error and issues no second call when nothing slugs to the id.
func TestTopicStorageFindTopicByNameDoesNotFallBackForAnUnknownSlug(t *testing.T) {
	vaultPath := t.TempDir()
	topicsDir := "23 Topics"
	if err := os.MkdirAll(filepath.Join(vaultPath, topicsDir), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	disk := &recordingTopicStorage{accept: "unreachable"}
	topicStorage := NewTopicStorage(disk, nil, vaultPath, topicsDir, "private-personal")

	if _, err := topicStorage.FindTopicByName(
		context.Background(), vaultPath, "no-such-topic",
	); err == nil {
		t.Fatal("want an error for an unknown slug")
	}
	if len(disk.calls) != 1 {
		t.Fatalf("calls = %v, want a single lookup and no fallback", disk.calls)
	}
}
