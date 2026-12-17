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

	"github.com/bborbe/vault-ui/pkg/stop"
)

// NewStopHandler returns the POST /api/{tasks,goals,topics}/{id}/stop handler.
// kind is the wrapper's kind (task, goal or topic) and idVar the route's path
// variable. The wrapper's stop answer is returned verbatim with a 200 — a
// refusal is a wrapper verdict inside that body, not an HTTP error. A wrapper
// that cannot be reached answers 502.
func NewStopHandler(client stop.Client, kind, idVar string) http.Handler {
	return newStopHandler(client, kind, idVar, false)
}

// NewForceStopHandler returns the POST /api/{tasks,goals,topics}/{id}/force-stop
// handler: the operator's second press on Force Close. It calls the wrapper's
// stop endpoint with force=true, which closes the session with no guards, and
// answers exactly as the stop handler does.
func NewForceStopHandler(client stop.Client, kind, idVar string) http.Handler {
	return newStopHandler(client, kind, idVar, true)
}

func newStopHandler(client stop.Client, kind, idVar string, force bool) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		// The API server's WriteTimeout is the library's 30 s, but a stop waits on
		// close-worker.py, which the wrapper bounds at 4 minutes. Extend this one
		// response's deadline past the client's own timeout, the way events.go
		// lifts it for the SSE stream, instead of raising it for every route.
		_ = http.NewResponseController(resp).SetWriteDeadline(
			time.Now().Add(stop.DefaultTimeout + 10*time.Second))
		if !sameOrigin(req) {
			writeDetail(resp, http.StatusForbidden, "cross-origin stop request rejected")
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
		var (
			result *stop.Response
			err    error
		)
		if force {
			result, err = client.StopForce(req.Context(), vault, kind, name)
		} else {
			result, err = client.Stop(req.Context(), vault, kind, name)
		}
		if err != nil {
			var unavailable *stop.UnavailableError
			if stderrors.As(err, &unavailable) {
				glog.Warningf("stop %s %q in %q: %v", kind, name, vault, err)
				writeDetail(resp, http.StatusBadGateway, unavailable.Error())
				return
			}
			glog.Errorf("stop %s %q in %q: %v", kind, name, vault, err)
			writeDetail(resp, http.StatusInternalServerError, "Internal error")
			return
		}
		writeJSON(resp, http.StatusOK, result)
	})
}
