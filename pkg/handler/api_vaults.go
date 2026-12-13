// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"net/http"

	"github.com/bborbe/vault-ui/pkg/board"
)

// NewVaultsHandler returns the GET /api/vaults handler.
func NewVaultsHandler(b board.Board) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		result, err := b.ListVaults(req.Context())
		if err != nil {
			writeBoardError(resp, err)
			return
		}
		if selftestDivergeVaultsResponse(resp, result) {
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// NewSourceStatusHandler returns the GET /api/source-status handler: whether the
// vault-api source's last poll failed, which the frontend renders as the
// "vault-api unavailable" banner — or as "vault-api starting" when the failure
// was vault-api answering its boot status — plus the attached vaults vault-api
// cannot index, which the frontend names in its own banner.
func NewSourceStatusHandler(b board.Board) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		unavailableVaults := b.SourceUnavailableVaults()
		if unavailableVaults == nil {
			// Always an array: a null would read as "unknown", and the frontend's
			// banner keys on emptiness.
			unavailableVaults = []string{}
		}
		writeJSON(resp, http.StatusOK, map[string]any{
			"unavailable":        b.SourceUnavailable(),
			"starting":           b.SourceStarting(),
			"unavailable_vaults": unavailableVaults,
		})
	})
}

// NewAssigneesHandler returns the GET /api/assignees handler.
func NewAssigneesHandler(b board.Board) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		result, err := b.ListAssignees(req.Context(), req.URL.Query()["vault"])
		if err != nil {
			writeBoardError(resp, err)
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}
