// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// recordingTopicPageReader answers only for the name it is told to accept and
// records every lookup it receives. A double that succeeds for any input would
// let the slug fallback pass without ever being exercised.
type recordingTopicPageReader struct {
	accept string
	calls  []string
}

func (r *recordingTopicPageReader) Page(
	_ context.Context, _ string, pagePath string,
) (*Page, error) {
	name := strings.TrimSuffix(filepath.Base(pagePath), ".md")
	r.calls = append(r.calls, name)
	if name != r.accept {
		return nil, NotFoundError{Message: "topic not found: " + name}
	}
	return &Page{Name: name, Path: pagePath, Content: "---\npage_type: topic\n---\n"}, nil
}

var _ PageReader = &recordingTopicPageReader{}

// TestTopicStorageFindTopicByNameFallsBackToTheSlug pins the call site, not just
// the helper: the first lookup carries the slug the board sends and fails, the
// second carries the resolved page title and succeeds.
func TestTopicStorageFindTopicByNameFallsBackToTheSlug(t *testing.T) {
	vaultPath := t.TempDir()
	topicsDir := "23 Topics"
	source := NewSourceFromData(
		nil,
		nil,
		[]Topic{{Title: "A Flag Starts the Work It Names", Vault: "private-personal"}},
		nil,
	)

	reader := &recordingTopicPageReader{accept: "A Flag Starts the Work It Names"}
	topicStorage := NewTopicStorage(
		reader, source, nil, vaultPath, topicsDir, "private-personal",
	)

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
	if len(reader.calls) != len(want) {
		t.Fatalf("calls = %v, want %v", reader.calls, want)
	}
	for i := range want {
		if reader.calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", reader.calls, want)
		}
	}
}

// TestTopicStorageFindTopicByNameDoesNotFallBackForAnUnknownSlug keeps the
// original lookup error and issues no second call when nothing slugs to the id.
func TestTopicStorageFindTopicByNameDoesNotFallBackForAnUnknownSlug(t *testing.T) {
	vaultPath := t.TempDir()
	topicsDir := "23 Topics"
	source := NewSourceFromData(
		nil,
		nil,
		[]Topic{{Title: "A Flag Starts the Work It Names", Vault: "private-personal"}},
		nil,
	)

	reader := &recordingTopicPageReader{accept: "unreachable"}
	topicStorage := NewTopicStorage(
		reader, source, nil, vaultPath, topicsDir, "private-personal",
	)

	if _, err := topicStorage.FindTopicByName(
		context.Background(), vaultPath, "no-such-topic",
	); err == nil {
		t.Fatal("want an error for an unknown slug")
	}
	if len(reader.calls) != 1 {
		t.Fatalf("calls = %v, want a single lookup and no fallback", reader.calls)
	}
}

// TestTopicStorageFindTopicByNameNilSourceKeepsTheLookupError pins the
// nil-source branch: the direct lookup miss is returned and no second page
// request is made.
func TestTopicStorageFindTopicByNameNilSourceKeepsTheLookupError(t *testing.T) {
	vaultPath := t.TempDir()
	topicsDir := "23 Topics"

	reader := &recordingTopicPageReader{accept: "unreachable"}
	topicStorage := NewTopicStorage(
		reader, nil, nil, vaultPath, topicsDir, "private-personal",
	)

	if _, err := topicStorage.FindTopicByName(
		context.Background(), vaultPath, "a-flag-starts-the-work-it-names",
	); err == nil {
		t.Fatal("want the original lookup error with no source")
	}
	if len(reader.calls) != 1 {
		t.Fatalf("calls = %v, want a single lookup and no fallback", reader.calls)
	}
}
