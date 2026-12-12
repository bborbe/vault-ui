// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"testing"
)

// dailyNoteCall is one recorded PUT.
type dailyNoteCall struct {
	section string
	entry   string
	remove  bool
}

// dailyNoteRecorder answers a canned action and records every call.
type dailyNoteRecorder struct {
	// Writer is embedded nil; only WriteDailyNote is ever called.
	Writer
	calls  []dailyNoteCall
	action DailyNoteAction
}

func (w *dailyNoteRecorder) WriteDailyNote(
	_ context.Context,
	_ string,
	_ string,
	section string,
	entry string,
	remove bool,
) (DailyNoteAction, error) {
	w.calls = append(w.calls, dailyNoteCall{section: section, entry: entry, remove: remove})
	return w.action, nil
}

// memoryDailyNote is a storage.DailyNoteStorage that records whether its write
// was ever called. A write landing here would mean the page was rewritten
// locally, which is the behaviour the adapter exists to remove.
type memoryDailyNote struct {
	content     string
	writeCalled bool
}

func (s *memoryDailyNote) ReadDailyNote(
	_ context.Context,
	_ string,
	_ string,
) (string, error) {
	return s.content, nil
}

func (s *memoryDailyNote) WriteDailyNote(
	_ context.Context,
	_ string,
	_ string,
	content string,
) error {
	s.writeCalled = true
	s.content = content
	return nil
}

func TestDailyNoteChangesReplacesUnderTheLineHeading(t *testing.T) {
	previous := "## Should\n- [ ] [[Alpha]]\n- [ ] [[Beta]]\n## Must\n- [ ] [[Gamma]]\n"
	next := "## Should\n- [ ] [[Alpha]]\n- [/] [[Beta]]\n## Must\n- [ ] [[Gamma]]\n"

	changes, err := dailyNoteChanges(context.Background(), previous, next)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(changes) != 1 {
		t.Fatalf("want 1 change, got %d", len(changes))
	}
	if changes[0].section != "Should" {
		t.Fatalf("want section Should, got %q", changes[0].section)
	}
	if changes[0].entry != "- [/] [[Beta]]" {
		t.Fatalf("want the replaced line, got %q", changes[0].entry)
	}
	if changes[0].remove {
		t.Fatal("a replacement must not be a removal")
	}
}

func TestDailyNoteChangesInsertsUnderTheHeadingAbove(t *testing.T) {
	previous := "## Should\n- [ ] [[Alpha]]\n"
	next := "## Should\n- [ ] [[Alpha]]\n- [ ] [[Beta]]\n"

	changes, err := dailyNoteChanges(context.Background(), previous, next)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(changes) != 1 || changes[0].section != "Should" || changes[0].entry != "- [ ] [[Beta]]" {
		t.Fatalf("unexpected change set: %+v", changes)
	}
}

func TestDailyNoteChangesRemovesTheLine(t *testing.T) {
	previous := "## Should\n- [ ] [[Alpha]]\n- [ ] [[Beta]]\n"
	next := "## Should\n- [ ] [[Alpha]]\n"

	changes, err := dailyNoteChanges(context.Background(), previous, next)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(changes) != 1 {
		t.Fatalf("want 1 change, got %d", len(changes))
	}
	if !changes[0].remove || changes[0].entry != "- [ ] [[Beta]]" {
		t.Fatalf("want a removal of Beta, got %+v", changes[0])
	}
	if changes[0].section != "Should" {
		t.Fatalf("want section Should, got %q", changes[0].section)
	}
}

func TestDailyNoteChangesUsesSentinelWhenNoHeadingExists(t *testing.T) {
	previous := "- [ ] [[Alpha]]\n"
	next := "- [ ] [[Alpha]]\n- [ ] [[Beta]]\n"

	changes, err := dailyNoteChanges(context.Background(), previous, next)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(changes) != 1 {
		t.Fatalf("want 1 change, got %d", len(changes))
	}
	if changes[0].section != noHeadingSection {
		t.Fatalf("want sentinel %q, got %q", noHeadingSection, changes[0].section)
	}
}

func TestDailyNoteChangesRefusesAWholePageRewrite(t *testing.T) {
	previous := "## Should\n- [ ] [[Alpha]]\n- [ ] [[Beta]]\n"
	next := "## Should\n- [x] [[Alpha]]\n- [x] [[Beta]]\n"

	if _, err := dailyNoteChanges(context.Background(), previous, next); err == nil {
		t.Fatal("want an error for a two-line change, got nil")
	}
}

func TestDailyNoteStorageSendsOnePutAndNeverWritesDisk(t *testing.T) {
	disk := &memoryDailyNote{content: "## Should\n- [ ] [[Alpha]]\n- [ ] [[Beta]]\n"}
	writer := &dailyNoteRecorder{action: DailyNoteReplaced}
	store := NewDailyNoteStorage(disk, writer, "/vault", "private-personal")

	err := store.WriteDailyNote(
		context.Background(), "/vault", "2026-12-12",
		"## Should\n- [ ] [[Alpha]]\n- [/] [[Beta]]\n",
	)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if disk.writeCalled {
		t.Fatal("the disk store must never be written — the route is the only writer")
	}
	if len(writer.calls) != 1 {
		t.Fatalf("want exactly 1 PUT, got %d", len(writer.calls))
	}
	if writer.calls[0].section != "Should" || writer.calls[0].entry != "- [/] [[Beta]]" {
		t.Fatalf("unexpected body: %+v", writer.calls[0])
	}
	if writer.calls[0].remove {
		t.Fatal("a replacement must not be sent as a removal")
	}
}

func TestDailyNoteStorageRepeatedRemoveIsIdempotent(t *testing.T) {
	disk := &memoryDailyNote{content: "## Should\n- [ ] [[Alpha]]\n"}
	writer := &dailyNoteRecorder{action: DailyNoteUnchanged}
	store := NewDailyNoteStorage(disk, writer, "/vault", "private-personal")
	next := "## Should\n"

	for i := 0; i < 2; i++ {
		if err := store.WriteDailyNote(
			context.Background(), "/vault", "2026-12-12", next,
		); err != nil {
			t.Fatalf("write %d: unexpected error: %v", i, err)
		}
	}

	if len(writer.calls) != 2 {
		t.Fatalf("want 2 PUTs (the route decides), got %d", len(writer.calls))
	}
	for i, call := range writer.calls {
		if !call.remove {
			t.Fatalf("call %d: want remove=true, got %+v", i, call)
		}
	}
}
