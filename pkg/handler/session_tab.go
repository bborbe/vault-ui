// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"net/http"

	"github.com/bborbe/vault-ui/pkg/mutations"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// NewSessionTabHandler returns the POST /api/{tasks,goals,topics}/{id}/attach and
// /detach handler. kind is `task`, `goal` or `topic`.
func NewSessionTabHandler(
	m mutations.Service, kind string, action wrapperapi.SessionTabAction,
) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		if err := m.SessionTab(
			req.Context(), vault, kind, pathVar(req, kind+"_id"), action, sameOrigin(req),
		); err != nil {
			writeMutationError(resp, err)
			return
		}
		resp.WriteHeader(http.StatusNoContent)
	})
}
