// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	stderrors "errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/reconcile"
)

// NewReconcileHandler returns the POST /api/{tasks,goals,topics}/{id}/reconcile
// handler: the card's session-toggle nudge. The card has already written the
// page's `running` field; this asks claude-wrapper to compare the page's wanted
// state with the row's actual session state and open, close or leave it alone.
// The wrapper's answer is returned verbatim with a 200 — a refusal is a wrapper
// verdict inside that body, not an HTTP error. A wrapper that cannot be reached
// answers 502.
func NewReconcileHandler(client reconcile.Client, kind, idVar string) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		// The reconcile can run a guarded close (the wrapper bounds one stop at 4
		// minutes) or open a session, so this one response's deadline is lifted past
		// the client's own timeout, as the stop handler does.
		_ = http.NewResponseController(resp).SetWriteDeadline(
			time.Now().Add(reconcile.DefaultTimeout + 10*time.Second))
		if !sameOrigin(req) {
			writeDetail(resp, http.StatusForbidden, "cross-origin reconcile request rejected")
			return
		}
		vault, ok := requireVault(resp, req)
		if !ok {
			return
		}
		name := pathVar(req, idVar)
		if name == "" || strings.HasPrefix(name, "-") {
			writeDetail(resp, http.StatusBadRequest, "Invalid id")
			return
		}
		result, err := client.Reconcile(req.Context(), vault, kind, name)
		if err != nil {
			var unavailable *reconcile.UnavailableError
			if stderrors.As(err, &unavailable) {
				glog.Warningf("reconcile %s %q in %q: %v", kind, name, vault, err)
				writeDetail(resp, http.StatusBadGateway, unavailable.Error())
				return
			}
			glog.Errorf("reconcile %s %q in %q: %v", kind, name, vault, err)
			writeDetail(resp, http.StatusInternalServerError, "Internal error")
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}
