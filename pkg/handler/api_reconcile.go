// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"bytes"
	"encoding/json"
	stderrors "errors"
	"io"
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
// An optional JSON body `{"now": true}` carries the one-shot force flag the
// card's Force stop sends; the wrapper then force-closes the row's session
// mid-turn. The wrapper's answer is returned verbatim with a 200 — a refusal is
// a wrapper verdict inside that body, not an HTTP error. A wrapper that cannot
// be reached answers 502. A body with a `request_id` is answered 202 at once
// instead, and the wrapper's answer follows as a reconcile_result event: a
// session can take minutes to start, and a browser has only six connections to
// the board, so a handful of open requests would block every other click.
// poller, when set, is asked to refresh the row states
// at once, so the card shows the wrapper's answer without a poll-interval wait.
func NewReconcileHandler(
	client reconcile.Client, kind, idVar string, poller RowStatePoller,
	background BackgroundReconciler,
) http.Handler {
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
		options, ok := readReconcileOptions(resp, req)
		if !ok {
			return
		}
		if options.RequestID != "" {
			background.Start(req.Context(), options.RequestID, vault, kind, name, options.Now)
			writeJSON(resp, http.StatusAccepted, map[string]string{
				"status": "accepted", "request_id": options.RequestID,
			})
			return
		}
		result, err := client.Reconcile(req.Context(), vault, kind, name, options.Now)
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
		if poller != nil {
			poller.RequestRefresh()
		}
		writeJSON(resp, http.StatusOK, result)
	})
}

// maxRequestIDLength bounds the id a client picks for its reconcile, which is
// echoed to every open board.
const maxRequestIDLength = 128

// reconcileOptions is the optional JSON body of a reconcile request.
type reconcileOptions struct {
	// Now is the one-shot force flag.
	Now bool `json:"now"`
	// RequestID asks for a 202 and names the reconcile_result event that follows.
	RequestID string `json:"request_id"`
}

// readReconcileOptions reads the optional JSON body. An absent or empty body is
// the zero value; a malformed one is a 422 and reports false.
func readReconcileOptions(
	resp http.ResponseWriter, req *http.Request,
) (reconcileOptions, bool) {
	var options reconcileOptions
	if req.Body == nil {
		return options, true
	}
	raw, err := io.ReadAll(req.Body)
	if err != nil {
		writeValidation(resp, []validationItem{{
			Type: "json_invalid",
			Loc:  []string{"body"},
			Msg:  "JSON decode error",
		}})
		return options, false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return options, true
	}
	if err := json.Unmarshal(raw, &options); err != nil {
		writeValidation(resp, []validationItem{{
			Type: "json_invalid",
			Loc:  []string{"body"},
			Msg:  "JSON decode error",
		}})
		return options, false
	}
	if len(options.RequestID) > maxRequestIDLength {
		writeDetail(resp, http.StatusBadRequest, "request_id is too long")
		return options, false
	}
	return options, true
}

// NewForceStopHandler returns the POST /api/{tasks,goals,topics}/{id}/force-stop
// handler: the operator's second press on Force Close. It calls claude-wrapper's
// reconcile endpoint with the one-shot now flag set, which force-closes the
// row's session mid-turn, and answers exactly as the reconcile handler does.
func NewForceStopHandler(
	client reconcile.Client, kind, idVar string, poller RowStatePoller,
) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		// A force close runs the wrapper's close path, so this one response's
		// deadline is lifted past the client's own timeout, as the reconcile
		// handler does.
		_ = http.NewResponseController(resp).SetWriteDeadline(
			time.Now().Add(reconcile.DefaultTimeout + 10*time.Second))
		if !sameOrigin(req) {
			writeDetail(resp, http.StatusForbidden, "cross-origin force-stop request rejected")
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
		result, err := client.Reconcile(req.Context(), vault, kind, name, true)
		if err != nil {
			var unavailable *reconcile.UnavailableError
			if stderrors.As(err, &unavailable) {
				glog.Warningf("force-stop %s %q in %q: %v", kind, name, vault, err)
				writeDetail(resp, http.StatusBadGateway, unavailable.Error())
				return
			}
			glog.Errorf("force-stop %s %q in %q: %v", kind, name, vault, err)
			writeDetail(resp, http.StatusInternalServerError, "Internal error")
			return
		}
		if poller != nil {
			poller.RequestRefresh()
		}
		writeJSON(resp, http.StatusOK, result)
	})
}
