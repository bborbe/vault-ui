// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"

	"github.com/golang/glog"
	"github.com/google/uuid"

	"github.com/bborbe/vault-ui/pkg/pane"
)

// Row-state vocabulary as claude-wrapper answers it.
const (
	rowStateNoSession = "no session"
	rowStateUnknown   = "unknown"
)

// rowStateTimeout bounds one per-row row-state HTTP call. It reuses
// pane.DefaultBatchTimeout (10s) so a hung wrapper cannot hold a board build.
const rowStateTimeout = pane.DefaultBatchTimeout

// rowStateConcurrency bounds how many row-state lookups are in flight at once,
// reusing pane.DefaultResolveConcurrency (8), the pane batch's cap.
const rowStateConcurrency = pane.DefaultResolveConcurrency

// rowStateFields is the subset of the wrapper's per-row answer the board renders.
type rowStateFields struct {
	sessionState *string
	sessionType  *string
	jumpPane     *string
}

// resolveRowState asks claude-wrapper for one card's session state and maps the
// answer verbatim onto the wire fields. A nil RowStateSource leaves every field
// nil (tests only). A row the gate skips — empty kind/name, empty or non-UUID
// session id, or a finished status — costs no wrapper call and reads the
// literal `no session`. A failed call reads `unknown`. Calls are bounded by
// rowStateConcurrency and carry a per-call rowStateTimeout.
func (b *board) resolveRowState(
	ctx context.Context,
	vault Vault,
	kind, name, sessionID, status string,
) rowStateFields {
	if b.rowStates == nil {
		return rowStateFields{}
	}
	if kind == "" || name == "" || sessionID == "" ||
		uuid.Validate(sessionID) != nil || finishedStatuses[status] {
		return rowStateFields{sessionState: sessionStatePtr(rowStateNoSession)}
	}
	timeout := b.rowStateTimeout
	if timeout <= 0 {
		timeout = rowStateTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if b.rowStateSlots != nil {
		select {
		case b.rowStateSlots <- struct{}{}:
			defer func() { <-b.rowStateSlots }()
		case <-callCtx.Done():
			return rowStateFields{sessionState: sessionStatePtr(rowStateUnknown)}
		}
	}
	answer, err := b.rowStates.RowState(callCtx, vault.VaultName, kind, name)
	if err != nil {
		glog.V(4).Infof(
			"row-state for %s/%s/%s failed: %v", vault.VaultName, kind, name, err,
		)
		return rowStateFields{sessionState: sessionStatePtr(rowStateUnknown)}
	}
	return rowStateFields{
		sessionState: sessionStatePtr(answer.State),
		sessionType:  strPtr(answer.SessionType),
		jumpPane:     strPtr(answer.Pane),
	}
}

// sessionStatePtr returns a pointer to the wrapper's state string verbatim,
// including the literal `no session`.
func sessionStatePtr(state string) *string {
	value := state
	return &value
}
