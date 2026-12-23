// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package wrapperapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

var _ = Describe("Client SessionTab", func() {
	call := func(status int, body string, action wrapperapi.SessionTabAction) (string, error) {
		path := ""
		srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			path = req.Method + " " + req.URL.Path
			resp.WriteHeader(status)
			_, _ = resp.Write([]byte(body))
		}))
		defer srv.Close()
		err := wrapperapi.NewClient(srv.URL, nil).SessionTab(context.Background(), "s1", action)
		return path, err
	}

	It("posts to the action's route", func() {
		path, err := call(200, `{}`, wrapperapi.SessionTabAttach)
		Expect(err).NotTo(HaveOccurred())
		Expect(path).To(Equal("POST /api/1.0/sessions/s1/attach"))

		path, err = call(200, `{}`, wrapperapi.SessionTabDetach)
		Expect(err).NotTo(HaveOccurred())
		Expect(path).To(Equal("POST /api/1.0/sessions/s1/detach"))
	})

	It("reports a refusal with the wrapper's reason", func() {
		_, err := call(409, `{"error":{"message":"not-dtach: closing its tab would end it"}}`, wrapperapi.SessionTabDetach)
		reason, refused := wrapperapi.IsRefused(err)
		Expect(refused).To(BeTrue())
		Expect(reason).To(Equal("closing its tab would end it"))

		_, err = call(404, `{"error":{"message":"session-gone: it ended"}}`, wrapperapi.SessionTabAttach)
		_, refused = wrapperapi.IsRefused(err)
		Expect(refused).To(BeTrue())
	})

	It("reports a named failure with its reason, apart from a refusal", func() {
		_, err := call(502, `{"error":{"message":"detach-failed: the tab is closed: it ended"}}`, wrapperapi.SessionTabDetach)
		reason, failed := wrapperapi.IsFailed(err)
		Expect(failed).To(BeTrue())
		Expect(reason).To(Equal("the tab is closed: it ended"))
	})

	It("does not read a wrapper without the route, or a failure, as a refusal", func() {
		for status, body := range map[int]string{
			404: `{"error":{"message":"unknown action: attach"}}`,
			502: `{"error":{"message":"attach-failed: boom"}}`,
		} {
			_, err := call(status, body, wrapperapi.SessionTabAttach)
			Expect(err).To(HaveOccurred())
			_, refused := wrapperapi.IsRefused(err)
			Expect(refused).To(BeFalse())
		}
	})
})
