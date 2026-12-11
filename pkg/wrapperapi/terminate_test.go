// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package wrapperapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// terminateTarget is the id these specs terminate. It is deliberately not the
// package's shared sessionID, so a change to one spec's fixture cannot silently
// move another's.
const terminateTarget = "3f0f8a52-2b21-4d5e-9a37-1c0b7e6d4f10"

// terminateCall is what the fake wrapper recorded about one request.
type terminateCall struct {
	method      string
	path        string
	contentType string
	body        map[string]string
}

// terminateServer answers every request with status and body, recording the
// request it received.
func terminateServer(
	status int, body string, recorded *terminateCall,
) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorded.method = r.Method
		recorded.path = r.URL.EscapedPath()
		recorded.contentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		recorded.body = map[string]string{}
		_ = json.Unmarshal(raw, &recorded.body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

var _ = Describe("Client.Terminate", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("posts the session id and decodes the answer", func() {
		recorded := &terminateCall{}
		srv := terminateServer(http.StatusOK,
			`{"session_id":"`+terminateTarget+`","pid":4242,"terminated":true,`+
				`"result":"terminated","detail":"sent SIGTERM to pid 4242"}`, recorded)
		defer srv.Close()

		answer, err := wrapperapi.NewClient(srv.URL, nil).Terminate(ctx, terminateTarget, "")

		Expect(err).NotTo(HaveOccurred())
		Expect(recorded.method).To(Equal(http.MethodPost))
		Expect(recorded.path).To(Equal("/api/1.0/terminate"))
		Expect(recorded.contentType).To(Equal("application/json"))
		Expect(recorded.body).To(Equal(map[string]string{"session_id": terminateTarget}))
		Expect(answer.SessionID).To(Equal(terminateTarget))
		Expect(answer.PID).To(Equal(4242))
		Expect(answer.Terminated).To(BeTrue())
		Expect(answer.Result).To(Equal(wrapperapi.Terminated))
	})

	It("sends the name fallback when one is given", func() {
		recorded := &terminateCall{}
		srv := terminateServer(http.StatusOK,
			`{"session_id":"`+terminateTarget+`","terminated":true,"result":"terminated"}`,
			recorded)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).
			Terminate(ctx, "stale-id", "Blocked-by dependencies")

		Expect(err).NotTo(HaveOccurred())
		Expect(recorded.body).To(Equal(map[string]string{
			"session_id": "stale-id",
			"name":       "Blocked-by dependencies",
		}))
	})

	It("decodes a refusal token", func() {
		recorded := &terminateCall{}
		srv := terminateServer(http.StatusOK,
			`{"session_id":"`+terminateTarget+`","terminated":false,`+
				`"result":"refused:ambiguous-name"}`, recorded)
		defer srv.Close()

		answer, err := wrapperapi.NewClient(srv.URL, nil).Terminate(ctx, terminateTarget, "")

		Expect(err).NotTo(HaveOccurred())
		Expect(answer.Terminated).To(BeFalse())
		Expect(answer.Result).To(Equal("refused:ambiguous-name"))
	})

	It("returns an error for a server fault", func() {
		recorded := &terminateCall{}
		srv := terminateServer(http.StatusInternalServerError,
			`{"error":{"code":"Internal Server Error","message":"boom"}}`, recorded)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).Terminate(ctx, terminateTarget, "")

		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("500"))
	})
})
