// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	stderrors "errors"
	"net/http"

	"github.com/golang/glog"
	"github.com/gorilla/mux"

	"github.com/bborbe/vault-ui/pkg/pageview"
)

// NewPageContentHandler returns the GET /api/pages/{vault}/{path} handler: the
// page title and rendered body HTML, which the React page view renders. It
// claims every method and refuses non-GET with 405 so a write verb reaches this
// handler instead of the static catch-all. A missing vault or page is a 404;
// any other failure is a 500.
func NewPageContentHandler(pages pageview.Service) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			writeDetail(resp, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		vars := mux.Vars(req)
		vault := vars["vault"]
		pagePath := vars["path"]
		page, err := pages.RenderBody(req.Context(), vault, pagePath)
		if err != nil {
			var notFound pageview.NotFoundError
			if stderrors.As(err, &notFound) {
				writeNotFound(resp)
				return
			}
			glog.Errorf("render page body %s/%s: %v", vault, pagePath, err)
			writeDetail(resp, http.StatusInternalServerError, "Internal Server Error")
			return
		}
		writeJSON(resp, http.StatusOK, page)
	})
}
