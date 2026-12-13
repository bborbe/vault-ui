// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package dailynote builds the three operations that write a daily note —
// WorkOn, Defer and Complete — against vault-api's daily-note route.
//
// The operations are vault-cli's and are unchanged: they compute the page they
// want, and the storage they are handed turns that page into the single
// {section, entry, remove} write the route takes. Keeping the construction here
// rather than in the factory is what makes the daily note's write path one
// unit — the storage and the three ops that use it.
package dailynote

import (
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/bborbe/vault-cli/pkg/storage"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// Deps is everything the three operations need. It mirrors the factory's own
// dependency set for these ops, plus the vault-api writer and the vault identity
// the daily-note storage writes under.
type Deps struct {
	TaskStorage        storage.TaskStorage
	GoalStorage        storage.GoalStorage
	StorageConfig      *storage.Config
	CurrentDateTime    libtime.CurrentDateTime
	UUIDGenerator      func() string
	Starter            ops.ClaudeSessionStarter
	Resumer            ops.ClaudeResumer
	LauncherFactory    ops.LauncherFactory
	InteractionCounter ops.InteractionCounter
	GoalComplete       ops.GoalCompleteOperation
	Writer             vaultapi.Writer
	VaultPath          string
	VaultName          string
}

// Ops are the three daily-note-writing operations, ready to be placed in the
// vault-ui op set.
type Ops struct {
	WorkOn   ops.WorkOnOperation
	Defer    ops.DeferOperation
	Complete ops.CompleteOperation
}

// NewOps builds the three operations against a daily-note storage whose writes
// go through vault-api. Reads still come from disk: the ops need the page they
// are about to change.
func NewOps(deps Deps) Ops {
	store := vaultapi.NewDailyNoteStorage(
		storage.NewDailyNoteStorage(deps.StorageConfig),
		deps.Writer, deps.VaultPath, deps.VaultName,
	)
	return Ops{
		WorkOn: ops.NewWorkOnOperation(
			deps.TaskStorage, store, deps.GoalStorage, deps.CurrentDateTime,
			deps.UUIDGenerator, deps.Starter, deps.Resumer, deps.LauncherFactory, nil,
		),
		Defer: ops.NewDeferOperation(deps.TaskStorage, store, deps.CurrentDateTime),
		Complete: ops.NewCompleteOperation(
			deps.TaskStorage, store, deps.CurrentDateTime,
			deps.InteractionCounter, deps.GoalComplete,
		),
	}
}
