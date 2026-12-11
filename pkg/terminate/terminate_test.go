// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package terminate_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/terminate"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// The ids a take-over juggles: the card's own frontmatter id, and the fresh uuid
// a relaunch pins — resolvable only through the card's title.
const (
	cardID   = "0bc9bb57-7034-49b5-b73c-70fe0682e953"
	launchID = "7e486b43-535c-4aac-8e7b-bcaae7b3ab89"
	staleID  = "769563ff-e2ab-40f8-a0db-4098e7d72756"
)

// call is one Terminate the fake terminator was asked to perform.
type call struct {
	sessionID string
	name      string
}

// fakeTerminator answers with a fixed result and records every call.
type fakeTerminator struct {
	resolved   string
	terminated bool
	calls      []call
}

func (t *fakeTerminator) Terminate(
	_ context.Context, sessionID, name string,
) (string, bool) {
	t.calls = append(t.calls, call{sessionID: sessionID, name: name})
	return t.resolved, t.terminated
}

// wrapperRequest is what the fake wrapper recorded about one request.
type wrapperRequest struct {
	method      string
	path        string
	contentType string
	body        map[string]string
}

// fakeWrapper answers one terminate request and records what it received.
func fakeWrapper(
	status int, response string, recorded *wrapperRequest,
) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorded.method = r.Method
		recorded.path = r.URL.EscapedPath()
		recorded.contentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		recorded.body = map[string]string{}
		_ = json.Unmarshal(raw, &recorded.body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
}

var _ = Describe("TerminateResumedSession", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("reports a terminated session", func() {
		terminator := &fakeTerminator{resolved: cardID, terminated: true}

		Expect(terminate.TerminateResumedSession(ctx, terminator, cardID)).To(BeTrue())
		Expect(terminator.calls).To(Equal([]call{{sessionID: cardID}}))
	})

	It("reports false when nothing was signalled", func() {
		terminator := &fakeTerminator{resolved: cardID, terminated: false}

		Expect(terminate.TerminateResumedSession(ctx, terminator, cardID)).To(BeFalse())
		Expect(terminator.calls).To(Equal([]call{{sessionID: cardID}}))
	})
})

var _ = Describe("TerminateLaunchProcess", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("returns the id the wrapper resolved", func() {
		terminator := &fakeTerminator{resolved: launchID, terminated: true}

		id, terminated := terminate.TerminateLaunchProcess(ctx, terminator, cardID, "Some Task")

		Expect(id).To(Equal(launchID))
		Expect(terminated).To(BeTrue())
		// The title travels with the call: the wrapper uses it only when the id
		// is not registered.
		Expect(terminator.calls).To(Equal([]call{{sessionID: cardID, name: "Some Task"}}))
	})

	It("returns the caller's id with false when the wrapper resolves nothing", func() {
		terminator := &fakeTerminator{resolved: "", terminated: false}

		id, terminated := terminate.TerminateLaunchProcess(ctx, terminator, staleID, "Some Task")

		Expect(id).To(Equal(staleID))
		Expect(terminated).To(BeFalse())
	})
})

// This is the test the retired `ps` path could not pass: the termination must be
// an HTTP request to claude-wrapper, not a pid the board resolved and signalled
// itself. A take-over that still scanned `ps` would send nothing here.
var _ = Describe("WrapperTerminator", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("posts the session id to the wrapper's terminate endpoint", func() {
		recorded := &wrapperRequest{}
		srv := fakeWrapper(http.StatusOK,
			`{"session_id":"`+cardID+`","pid":4242,"terminated":true,`+
				`"result":"terminated","detail":"sent SIGTERM to pid 4242"}`, recorded)
		defer srv.Close()

		terminator := terminate.NewWrapperTerminator(wrapperapi.NewClient(srv.URL, nil))

		resolved, terminated := terminator.Terminate(ctx, cardID, "")

		Expect(recorded.method).To(Equal(http.MethodPost))
		Expect(recorded.path).To(Equal("/api/1.0/terminate"))
		Expect(recorded.contentType).To(Equal("application/json"))
		Expect(recorded.body).To(Equal(map[string]string{"session_id": cardID}))
		Expect(resolved).To(Equal(cardID))
		Expect(terminated).To(BeTrue())
	})

	It("sends the name fallback alongside the id", func() {
		recorded := &wrapperRequest{}
		srv := fakeWrapper(http.StatusOK,
			`{"session_id":"`+launchID+`","terminated":true,"result":"terminated"}`, recorded)
		defer srv.Close()

		terminator := terminate.NewWrapperTerminator(wrapperapi.NewClient(srv.URL, nil))

		resolved, terminated := terminator.Terminate(ctx, staleID, "Blocked-by dependencies")

		Expect(recorded.body).To(Equal(map[string]string{
			"session_id": staleID,
			"name":       "Blocked-by dependencies",
		}))
		Expect(resolved).To(Equal(launchID))
		Expect(terminated).To(BeTrue())
	})

	// A refusal is information, not a failure: the take-over goes on to launch.
	It("reports false for a refused terminate", func() {
		recorded := &wrapperRequest{}
		srv := fakeWrapper(http.StatusOK,
			`{"session_id":"`+cardID+`","terminated":false,"result":"already-gone"}`, recorded)
		defer srv.Close()

		terminator := terminate.NewWrapperTerminator(wrapperapi.NewClient(srv.URL, nil))

		resolved, terminated := terminator.Terminate(ctx, cardID, "")

		Expect(resolved).To(Equal(cardID))
		Expect(terminated).To(BeFalse())
	})

	// An unreachable wrapper must not turn a take-over into a failure, exactly as
	// the retired scanner swallowed its own error.
	It("reports false when the wrapper cannot be reached", func() {
		srv := fakeWrapper(http.StatusOK, `{}`, &wrapperRequest{})
		srv.Close()

		terminator := terminate.NewWrapperTerminator(wrapperapi.NewClient(srv.URL, nil))

		resolved, terminated := terminator.Terminate(ctx, cardID, "")

		Expect(resolved).To(Equal(cardID))
		Expect(terminated).To(BeFalse())
	})
})
