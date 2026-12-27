// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultui

import (
	"github.com/bborbe/vault/pkg/ops"
	"github.com/bborbe/vault/pkg/storage"

	"github.com/bborbe/vault-ui/pkg/fieldwrite"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// OpSet is the full set of operations the backend needs, wired once from a
// single vault. The operation interfaces are vault-cli's types; the ten
// work/defer/complete/answer operations are implemented by pkg/vaultuiops.
//
// TaskStorage and GoalStorage are the same stores the operations are built
// from, exposed so a route can load a *domain.Task and resolve its launcher.
type OpSet struct {
	TaskStorage   storage.TaskStorage
	GoalStorage   storage.GoalStorage
	Show          ops.ShowOperation
	SetField      fieldwrite.SetOperation
	ClearField    fieldwrite.ClearOperation
	UnflagStop    vaultapi.UnflagStopOperation
	ModeRun       vaultapi.ModeRunOperation
	Approve       ops.TaskApproveOperation
	GoalApprove   ops.GoalApproveOperation
	TopicApprove  ops.TopicApproveOperation
	Answer        ops.TaskAnswerOperation
	Defer         ops.DeferOperation
	Complete      ops.CompleteOperation
	GoalSet       ops.EntitySetOperation
	GoalClear     ops.EntityClearOperation
	GoalDefer     ops.GoalDeferOperation
	GoalComplete  ops.GoalCompleteOperation
	TopicShow     ops.EntityShowOperation
	GoalShow      ops.EntityShowOperation
	TopicSet      ops.EntitySetOperation
	TopicClear    ops.EntityClearOperation
	TopicDefer    ops.TopicDeferOperation
	TopicComplete ops.TopicCompleteOperation
}
