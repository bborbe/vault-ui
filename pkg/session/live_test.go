// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package session_test

import (
	"context"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/session"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// livenessServer returns a test server that answers every request with status
// and body.
func livenessServer(status int, body string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

var _ = Describe("WrapperLiveIDs", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("keeps only the live entries", func() {
		body := `[{"session_id":"a","liveness":"live"},` +
			`{"session_id":"b","liveness":"not-live"},` +
			`{"session_id":"c","liveness":"live"}]`
		srv := livenessServer(http.StatusOK, body)
		defer srv.Close()

		ids, known := session.NewWrapperLiveIDs(wrapperapi.NewClient(srv.URL, nil)).
			LiveSessionIDs(ctx)

		Expect(known).To(BeTrue())
		Expect(ids).To(Equal([]string{"a", "c"}))
	})

	It("includes a live entry with no pid and no heartbeat", func() {
		body := `[{"session_id":"a","liveness":"live","source":"registry"}]`
		srv := livenessServer(http.StatusOK, body)
		defer srv.Close()

		ids, known := session.NewWrapperLiveIDs(wrapperapi.NewClient(srv.URL, nil)).
			LiveSessionIDs(ctx)

		Expect(known).To(BeTrue())
		Expect(ids).To(Equal([]string{"a"}))
	})

	It("reports unknown on a 500", func() {
		srv := livenessServer(http.StatusInternalServerError, `{}`)
		defer srv.Close()

		ids, known := session.NewWrapperLiveIDs(wrapperapi.NewClient(srv.URL, nil)).
			LiveSessionIDs(ctx)

		Expect(known).To(BeFalse())
		Expect(ids).NotTo(BeNil())
		Expect(ids).To(BeEmpty())
	})

	It("reports unknown on a transport failure", func() {
		srv := livenessServer(http.StatusOK, `[]`)
		srv.Close()

		ids, known := session.NewWrapperLiveIDs(wrapperapi.NewClient(srv.URL, nil)).
			LiveSessionIDs(ctx)

		Expect(known).To(BeFalse())
		Expect(ids).NotTo(BeNil())
		Expect(ids).To(BeEmpty())
	})

	It("reports a known empty set for an empty array", func() {
		srv := livenessServer(http.StatusOK, `[]`)
		defer srv.Close()

		ids, known := session.NewWrapperLiveIDs(wrapperapi.NewClient(srv.URL, nil)).
			LiveSessionIDs(ctx)

		Expect(known).To(BeTrue())
		Expect(ids).NotTo(BeNil())
		Expect(ids).To(BeEmpty())
	})
})

var _ = Describe("WrapperTypes", func() {
	It("reads a session the wrapper runs as headless and any other as interactive", func() {
		body := `[{"id":"worker","state":"generating","mode":"headless"},` +
			`{"id":"reopened","state":"exited","mode":"headless"}]`
		srv := livenessServer(http.StatusOK, body)
		defer srv.Close()

		types := session.NewWrapperTypes(wrapperapi.NewClient(srv.URL, nil)).
			ResolveTypes(context.Background(), []string{"worker", "reopened", "tab"})

		Expect(types).To(Equal(map[string]string{
			"worker":   session.TypeHeadless,
			"reopened": session.TypeInteractive,
			"tab":      session.TypeInteractive,
		}))
	})

	It("answers for no session when the wrapper cannot be read", func() {
		srv := livenessServer(http.StatusBadGateway, "")
		defer srv.Close()

		types := session.NewWrapperTypes(wrapperapi.NewClient(srv.URL, nil)).
			ResolveTypes(context.Background(), []string{"a"})

		Expect(types).NotTo(BeNil())
		Expect(types).To(BeEmpty())
	})

	It("asks nothing when no session is live", func() {
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			defer GinkgoRecover()
			Fail("no request expected")
		}))
		defer srv.Close()

		Expect(session.NewWrapperTypes(wrapperapi.NewClient(srv.URL, nil)).
			ResolveTypes(context.Background(), nil)).To(BeEmpty())
	})
})
