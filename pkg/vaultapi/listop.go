// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"slices"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault/pkg/ops"

	"github.com/bborbe/vault-ui/pkg/standdown"
)

// NewListOperation returns an ops.ListOperation backed by the source's cache.
// The board's call sites pass the folder they want, and one operation serves
// tasks, goals and topics alike: the folder selects the cached list, and each
// item is mapped onto vault-cli's TaskListItem so the board's row derivation is
// unchanged.
func NewListOperation(
	source *Source,
	vaultName string,
	tasksFolder string,
	goalsFolder string,
	topicsFolder string,
) ops.ListOperation {
	return &listOperation{
		source:       source,
		vaultName:    vaultName,
		tasksFolder:  tasksFolder,
		goalsFolder:  goalsFolder,
		topicsFolder: topicsFolder,
	}
}

type listOperation struct {
	source       *Source
	vaultName    string
	tasksFolder  string
	goalsFolder  string
	topicsFolder string
}

// Execute implements ops.ListOperation. The board passes showAll=true and no
// filters, so every cached item for the vault is returned and the board applies
// its own visibility rules; a caller that does filter is honoured here too.
// pagesDir selects the kind — reading every kind from the task list is the bug
// this switch exists to prevent.
func (l *listOperation) Execute(
	ctx context.Context,
	_ string,
	vaultName string,
	pagesDir string,
	statusFilters []string,
	_ bool,
	assigneeFilter string,
	goalFilter string,
	_ bool,
) ([]ops.TaskListItem, error) {
	name := l.vaultName
	if name == "" {
		name = vaultName
	}
	switch {
	case l.topicsFolder != "" && pagesDir == l.topicsFolder:
		return l.topics(name, statusFilters, assigneeFilter), nil
	case l.goalsFolder != "" && pagesDir == l.goalsFolder:
		return l.goals(name, statusFilters, assigneeFilter), nil
	case l.tasksFolder == "" || pagesDir == l.tasksFolder:
		return l.tasks(name, statusFilters, assigneeFilter, goalFilter), nil
	default:
		// An unknown folder must not fall through to the task list: serving one
		// kind's rows under another kind's view is the defect this switch fixes.
		return nil, errors.Errorf(ctx, "list %q: not a task, goal or topic folder", pagesDir)
	}
}

// TaskListItem maps one task onto vault-cli's list item, applying the
// pending-write overlay exactly as the cached list path does. The poll's list
// path and the on-demand aborted path share it so a row derives identically
// whichever way it arrived.
func TaskListItem(source *Source, vaultName string, t Task) ops.TaskListItem {
	v := source.pending.Apply(vaultName, KindTask, t.Title, OverlayValues{
		Flag: t.Flag, Assignee: t.Assignee, Phase: t.Phase, Status: t.Status,
		ClaudeSessionID: deref(t.ClaudeSessionID),
	})
	return ops.TaskListItem{
		Name:              t.Title,
		Status:            v.Status,
		Assignee:          v.Assignee,
		Priority:          t.Priority,
		Vault:             t.Vault,
		DeferDate:         deref(t.DeferDate),
		PlannedDate:       deref(t.PlannedDate),
		DueDate:           deref(t.DueDate),
		ClaudeSessionID:   v.ClaudeSessionID,
		ClaudeSessionHost: sessionHost(t.ClaudeSessionID, t.ClaudeSessionHost, v.ClaudeSessionID),
		Phase:             v.Phase,
		ModifiedDate:      t.UpdatedAt,
		CompletedDate:     deref(t.CompletedDate),
		Goals:             t.Goals,
		Flag:              v.Flag,
		FlagSetBy:         t.FlagSetBy,
		FlagSetAt:         deref(t.FlagSetAt),
		// The re-flag ordering is folded in here: the library's TaskListItem dropped
		// StopDate, so the raw stop_date and flag provenance are applied where the
		// vault-api wire still carries them.
		Stopped: standdown.NewOrder().Stopped(standdown.Mark{
			Stopped:   t.Stopped,
			StopDate:  deref(t.StopDate),
			Flag:      v.Flag,
			FlagSetBy: t.FlagSetBy,
			FlagSetAt: deref(t.FlagSetAt),
		}),
		BlockedBy: t.BlockedBy,
	}
}

// sessionHost returns the host vault-api reported, or "" (unknown) when a
// pending write replaced or cleared the session id it was reported with: that
// host describes the previous session. A host without an id describes none.
func sessionHost(reportedID, reportedHost *string, currentID string) string {
	if currentID == "" || deref(reportedID) != currentID {
		return ""
	}
	return deref(reportedHost)
}

// OverlayTaskItem returns the item with its pending board-write fields laid
// over it, without consuming the pending entry. It is the read path's
// counterpart to TaskListItem's build-time overlay: a warm task-list snapshot
// serves rows built before a write, so the board applies this to them before
// filtering and rendering. It uses PendingValues, not Apply, because Apply's
// drop-on-match would consume the entry on a row the build path already
// overlaid and let the next rebuild republish the pre-write row.
func OverlayTaskItem(source *Source, vaultName string, item ops.TaskListItem) ops.TaskListItem {
	v := source.pending.PendingValues(vaultName, KindTask, item.Name, OverlayValues{
		Flag: item.Flag, Assignee: item.Assignee, Phase: item.Phase, Status: item.Status,
		ClaudeSessionID: item.ClaudeSessionID,
	})
	item.Flag = v.Flag
	item.Assignee = v.Assignee
	item.Phase = v.Phase
	item.Status = v.Status
	if item.ClaudeSessionID != v.ClaudeSessionID {
		item.ClaudeSessionHost = ""
	}
	item.ClaudeSessionID = v.ClaudeSessionID
	return item
}

// tasks maps the vault's cached tasks onto list items.
func (l *listOperation) tasks(
	name string,
	statusFilters []string,
	assigneeFilter string,
	goalFilter string,
) []ops.TaskListItem {
	items := make([]ops.TaskListItem, 0)
	for _, t := range l.source.Tasks(name) {
		item := TaskListItem(l.source, name, t)
		if !matchesFilters(item.Status, item.Assignee, item.Goals, statusFilters, assigneeFilter, goalFilter) {
			continue
		}
		items = append(items, item)
	}
	return items
}

// goals maps the vault's cached goals onto list items. A goal carries its
// assignee and priority like a task, so the assignee filter and the card's
// assignee/priority render; its phase is carried so the board can group goals
// into phase columns.
func (l *listOperation) goals(
	name string,
	statusFilters []string,
	assigneeFilter string,
) []ops.TaskListItem {
	items := make([]ops.TaskListItem, 0)
	for _, g := range l.source.Goals(name) {
		v := l.source.pending.Apply(name, KindGoal, g.Title, OverlayValues{
			Flag: g.Flag, Assignee: g.Assignee, Phase: g.Phase, Status: g.Status,
			ClaudeSessionID: deref(g.ClaudeSessionID),
		})
		g.Flag, g.Assignee, g.Phase, g.Status = v.Flag, v.Assignee, v.Phase, v.Status
		host := sessionHost(g.ClaudeSessionID, g.ClaudeSessionHost, v.ClaudeSessionID)
		g.ClaudeSessionID = &v.ClaudeSessionID
		if !matchesFilters(g.Status, g.Assignee, nil, statusFilters, assigneeFilter, "") {
			continue
		}
		items = append(items, ops.TaskListItem{
			Name:              g.Title,
			Status:            g.Status,
			Phase:             g.Phase,
			Assignee:          g.Assignee,
			Priority:          g.Priority,
			Vault:             g.Vault,
			ClaudeSessionID:   deref(g.ClaudeSessionID),
			ClaudeSessionHost: host,
			DeferDate:         deref(g.DeferDate),
			// A goal's finish date lives under `completed:`; carried in the
			// item's CompletedDate so the board windows every kind by one field.
			CompletedDate: g.Completed,
			Flag:          g.Flag,
			FlagSetBy:     g.FlagSetBy,
			FlagSetAt:     deref(g.FlagSetAt),
			Stopped: standdown.NewOrder().Stopped(standdown.Mark{
				Stopped:   g.Stopped,
				StopDate:  deref(g.StopDate),
				Flag:      g.Flag,
				FlagSetBy: g.FlagSetBy,
				FlagSetAt: deref(g.FlagSetAt),
			}),
		})
	}
	return items
}

// topics maps the vault's cached topics onto list items. A topic carries no
// priority in vault-api's projection today, so it stays zero unless the API adds
// one; its Goals list is what the topic detail view
// resolves against, and its phase is carried for the phase columns.
func (l *listOperation) topics(
	name string,
	statusFilters []string,
	assigneeFilter string,
) []ops.TaskListItem {
	items := make([]ops.TaskListItem, 0)
	for _, t := range l.source.Topics(name) {
		v := l.source.pending.Apply(name, KindTopic, t.Title, OverlayValues{
			Flag: t.Flag, Assignee: t.Assignee, Phase: t.Phase, Status: t.Status,
			ClaudeSessionID: deref(t.ClaudeSessionID),
		})
		t.Flag, t.Assignee, t.Phase, t.Status = v.Flag, v.Assignee, v.Phase, v.Status
		host := sessionHost(t.ClaudeSessionID, t.ClaudeSessionHost, v.ClaudeSessionID)
		t.ClaudeSessionID = &v.ClaudeSessionID
		if !matchesFilters(t.Status, t.Assignee, nil, statusFilters, assigneeFilter, "") {
			continue
		}
		items = append(items, ops.TaskListItem{
			Name:              t.Title,
			Status:            t.Status,
			Phase:             t.Phase,
			Assignee:          t.Assignee,
			Priority:          t.Priority,
			Vault:             t.Vault,
			ClaudeSessionID:   deref(t.ClaudeSessionID),
			ClaudeSessionHost: host,
			DeferDate:         deref(t.DeferDate),
			CompletedDate:     t.Completed,
			Goals:             t.Goals,
			Flag:              t.Flag,
			FlagSetBy:         t.FlagSetBy,
		})
	}
	return items
}

// matchesFilters applies the optional list filters.
func matchesFilters(
	status string,
	assignee string,
	goals []string,
	statusFilters []string,
	assigneeFilter string,
	goalFilter string,
) bool {
	if len(statusFilters) > 0 && !slices.Contains(statusFilters, status) {
		return false
	}
	if assigneeFilter != "" && assignee != assigneeFilter {
		return false
	}
	if goalFilter != "" && !slices.Contains(goals, goalFilter) {
		return false
	}
	return true
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
