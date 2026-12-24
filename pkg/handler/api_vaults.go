// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"net/http"

	"github.com/bborbe/vault-ui/pkg/api"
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

// NewSourceStatusHandler returns the GET /api/source-status handler: the
// vault-api source's banner level — "unavailable" for the red banner,
// "degraded" for the amber slow-or-reconnecting one, "starting" when the
// outage is vault-api answering its boot status — plus the attached vaults
// vault-api cannot index and those it is still indexing, which the frontend names
// in a banner of their own each.
func NewSourceStatusHandler(b board.Board) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		writeJSON(resp, http.StatusOK, map[string]any{
			"unavailable":        b.SourceUnavailable(),
			"degraded":           b.SourceDegraded(),
			"starting":           b.SourceStarting(),
			"unavailable_vaults": nonNilNames(b.SourceUnavailableVaults()),
			"indexing_vaults":    nonNilNames(b.SourceIndexingVaults()),
		})
	})
}

// nonNilNames makes a list always serialise as an array: a null would read as
// "unknown", and the frontend's banners key on emptiness.
func nonNilNames(names []string) []string {
	if names == nil {
		return []string{}
	}
	return names
}

// NewPendingWritesHandler returns the GET /api/pending-writes handler: the
// board writes vault-api has not confirmed yet, named the same way a
// write_failed frame names them so the page can build its key the same way.
func NewPendingWritesHandler(b board.Board) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		pending, err := b.PendingWrites(req.Context())
		if err != nil {
			writeBoardError(resp, err)
			return
		}
		if pending == nil {
			// Always an array: a null would read as "no pending writes" only by
			// accident, and the frontend keys on the list.
			pending = []api.PendingWriteResponse{}
		}
		writeJSON(resp, http.StatusOK, api.PendingWritesResponse{PendingWrites: pending})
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
