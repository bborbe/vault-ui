// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"net/http"

	"github.com/bborbe/vault-ui/pkg/board"
)

// NewRunningReadHandler returns the GET /api/{tasks,goals,topics}/{id}/running
// handler: one row's page state read directly from the vault-api source,
// independent of the list and row-state paths.
func NewRunningReadHandler(b board.Board, kind string) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		result, err := b.RunningRead(
			req.Context(), vault, kind, pathVar(req, kind+"_id"),
		)
		if err != nil {
			writeBoardError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}
