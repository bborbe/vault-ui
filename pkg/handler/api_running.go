// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"net/http"

	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/mutations"
)

// NewRunningReadHandler returns the GET /api/{tasks,goals,topics}/{id}/running
// handler: one row's page state read directly from the vault-api source,
// independent of the list and row-state paths, and whether a write to the row is
// still queued.
func NewRunningReadHandler(b board.Board, m mutations.Service, kind string) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		id := pathVar(req, kind+"_id")
		// Asked before the page is read: a write applied in between then reads as
		// pending with its new values, never as settled with the old ones.
		pending := m.WritePending(vault, kind, id)
		result, err := b.RunningRead(req.Context(), vault, kind, id)
		if err != nil {
			writeBoardError(resp, err)
			return
		}
		result.WritePending = pending
		writeJSON(resp, http.StatusOK, result)
	})
}
