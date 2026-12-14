// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/storage"
)

// DailyNoteAction is what a daily-note write did, as vault-api reports it. The
// route answers with this instead of the page, so a caller can tell a replace
// from a no-op without re-reading the file.
type DailyNoteAction string

// The four actions PUT /api/v1/daily-notes/{date} can report.
const (
	DailyNoteAppended  DailyNoteAction = "appended"
	DailyNoteReplaced  DailyNoteAction = "replaced"
	DailyNoteRemoved   DailyNoteAction = "removed"
	DailyNoteUnchanged DailyNoteAction = "unchanged"
)

// noHeadingSection is the sentinel sent when the page carries no `##`/`###`
// heading. The route rejects an empty section (400 invalid_body) and matches a
// section as a `## <name>` prefix, so a name no heading can equal leaves the
// search window at the whole page and appends at end of file — the same
// fallback vault-cli's own daily-note write uses.
const noHeadingSection = "-"

// WriteDailyNote issues PUT /api/v1/daily-notes/{date} for one entry and returns
// what the route reports it did. The body is {section, entry, remove}; the route
// splices on the entry's leading wikilink, so two tasks under one heading never
// collide and a retry replaces rather than appends.
func (c *client) WriteDailyNote(
	ctx context.Context,
	vault string,
	date string,
	section string,
	entry string,
	remove bool,
) (DailyNoteAction, error) {
	if strings.TrimSpace(section) == "" {
		return "", errors.Errorf(ctx, "daily note section must not be empty")
	}
	payload := map[string]any{"section": section, "entry": entry, "remove": remove}
	var response struct {
		Action DailyNoteAction `json:"action"`
	}
	path := vaultPath(vault, "/api/v1/daily-notes/"+url.PathEscape(date))
	if err := c.writeInto(ctx, http.MethodPut, path, payload, &response); err != nil {
		return "", err
	}
	return response.Action, nil
}

// NewDailyNoteStorage returns a storage.DailyNoteStorage whose reads go through
// reader and whose writes go through vault-api — the same shape as
// NewTaskStorage, so vault-api stays the single writer and reader for a vault.
// dailyDir is the vault's daily-notes directory.
//
// The write is derived, not passed through: vault-cli's ops hand this a whole
// page and the route takes one line, so the adapter diffs the page it just read
// against the page it was handed and sends the single line that moved. A change
// that is not one line is refused rather than approximated — a whole-page
// overwrite is the exact behaviour this adapter exists to remove.
func NewDailyNoteStorage(
	reader PageReader,
	w Writer,
	vaultPath string,
	dailyDir string,
	vault string,
) storage.DailyNoteStorage {
	return &dailyNoteStorage{
		reader:    reader,
		writer:    w,
		vaultPath: vaultPath,
		dailyDir:  dailyDir,
		vault:     vault,
	}
}

type dailyNoteStorage struct {
	reader    PageReader
	writer    Writer
	vaultPath string
	dailyDir  string
	vault     string
}

// ReadDailyNote reads the page from vault-api. A daily note that does not exist
// yet reads as empty previous content, so the first write of a day still works.
func (s *dailyNoteStorage) ReadDailyNote(
	ctx context.Context,
	vaultPath string,
	date string,
) (string, error) {
	page, err := s.reader.Page(ctx, s.vault, s.dailyDir+"/"+date+".md")
	if err != nil {
		var notFound NotFoundError
		if stderrors.As(err, &notFound) {
			return "", nil
		}
		return "", errors.Wrap(ctx, err, "read daily note")
	}
	return page.Content, nil
}

// WriteDailyNote sends the one line that changed to vault-api instead of writing
// the page.
func (s *dailyNoteStorage) WriteDailyNote(
	ctx context.Context,
	vaultPath string,
	date string,
	content string,
) error {
	previous, err := s.ReadDailyNote(ctx, vaultPath, date)
	if err != nil {
		return errors.Wrap(ctx, err, "read daily note before write")
	}
	changes, err := dailyNoteChanges(ctx, previous, content)
	if err != nil {
		return err
	}
	for _, change := range changes {
		if _, err := s.writer.WriteDailyNote(
			ctx, s.vault, date, change.section, change.entry, change.remove,
		); err != nil {
			return err
		}
	}
	return nil
}

// dailyNoteChange is one entry moving on one page.
type dailyNoteChange struct {
	section string
	entry   string
	remove  bool
}

// dailyNoteChanges derives the writes that turn previous into next.
//
// The three daily-note ops each move exactly one line: WorkOn and Complete
// rewrite the task's own checkbox, Defer removes it from one date and inserts it
// on another. A page that does not exist yet is the one case the route cannot
// reproduce in full — it writes the entry alone, without the header vault-cli
// creates — so the entry is extracted from the content the op built.
func dailyNoteChanges(
	ctx context.Context,
	previous string,
	next string,
) ([]dailyNoteChange, error) {
	if previous == "" {
		entry, index := firstEntryLine(next)
		if entry == "" {
			return nil, errors.Errorf(
				ctx, "daily note created without a checkbox entry: %q", next,
			)
		}
		return []dailyNoteChange{{
			section: headingAbove(strings.Split(next, "\n"), index),
			entry:   entry,
		}}, nil
	}
	oldLines := strings.Split(previous, "\n")
	newLines := strings.Split(next, "\n")
	prefix := commonPrefix(oldLines, newLines)
	suffix := commonSuffix(oldLines, newLines, prefix)
	oldMiddle := oldLines[prefix : len(oldLines)-suffix]
	newMiddle := newLines[prefix : len(newLines)-suffix]
	switch {
	case len(oldMiddle) == 0 && len(newMiddle) == 0:
		return nil, nil
	case len(oldMiddle) == 1 && len(newMiddle) == 1:
		return []dailyNoteChange{{
			section: headingAbove(oldLines, prefix),
			entry:   newMiddle[0],
		}}, nil
	case len(oldMiddle) == 0 && len(newMiddle) == 1:
		return []dailyNoteChange{{
			section: headingAbove(newLines, prefix),
			entry:   newMiddle[0],
		}}, nil
	case len(oldMiddle) == 1 && len(newMiddle) == 0:
		return []dailyNoteChange{{
			section: headingAbove(oldLines, prefix),
			entry:   oldMiddle[0],
			remove:  true,
		}}, nil
	default:
		return nil, errors.Errorf(
			ctx, "daily note write changed %d lines to %d; expected one",
			len(oldMiddle), len(newMiddle),
		)
	}
}

// commonPrefix returns the number of leading lines the two pages share.
func commonPrefix(oldLines, newLines []string) int {
	limit := len(oldLines)
	if len(newLines) < limit {
		limit = len(newLines)
	}
	index := 0
	for index < limit && oldLines[index] == newLines[index] {
		index++
	}
	return index
}

// commonSuffix returns the number of trailing lines the two pages share, never
// overlapping the prefix.
func commonSuffix(oldLines, newLines []string, prefix int) int {
	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix {
		if oldLines[len(oldLines)-1-suffix] != newLines[len(newLines)-1-suffix] {
			break
		}
		suffix++
	}
	return suffix
}

// headingAbove returns the section name a line at index sits under, or the
// no-heading sentinel when the page carries none above it.
func headingAbove(lines []string, index int) string {
	for i := index - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "### ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "### "))
		}
		if strings.HasPrefix(trimmed, "## ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
		}
	}
	return noHeadingSection
}

// firstEntryLine returns the first checkbox line carrying a wikilink and its
// index. The route keys on that wikilink, so a line without one cannot be
// written at all.
func firstEntryLine(content string) (string, int) {
	for index, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "- [") {
			continue
		}
		if strings.Contains(trimmed, "[[") {
			return line, index
		}
	}
	return "", -1
}
