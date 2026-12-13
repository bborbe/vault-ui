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

var _ = Describe("WrapperLiveNames", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("maps a uniquely named live session to its id", func() {
		body := `[{"session_id":"a","liveness":"live","name":"alpha"},` +
			`{"session_id":"b","liveness":"live","name":"beta"}]`
		srv := livenessServer(http.StatusOK, body)
		defer srv.Close()

		names, known := session.NewWrapperLiveNames(wrapperapi.NewClient(srv.URL, nil))(ctx)

		Expect(known).To(BeTrue())
		Expect(names).To(Equal(map[string]string{"alpha": "a", "beta": "b"}))
	})

	It("omits a name carried by more than one live session", func() {
		body := `[{"session_id":"a","liveness":"live","name":"dup"},` +
			`{"session_id":"b","liveness":"live","name":"dup"},` +
			`{"session_id":"c","liveness":"live","name":"unique"}]`
		srv := livenessServer(http.StatusOK, body)
		defer srv.Close()

		names, known := session.NewWrapperLiveNames(wrapperapi.NewClient(srv.URL, nil))(ctx)

		Expect(known).To(BeTrue())
		Expect(names).To(Equal(map[string]string{"unique": "c"}))
	})

	It("skips not-live entries and entries with no name", func() {
		body := `[{"session_id":"a","liveness":"not-live","name":"dead"},` +
			`{"session_id":"b","liveness":"live","name":""}]`
		srv := livenessServer(http.StatusOK, body)
		defer srv.Close()

		names, known := session.NewWrapperLiveNames(wrapperapi.NewClient(srv.URL, nil))(ctx)

		Expect(known).To(BeTrue())
		Expect(names).To(BeEmpty())
	})

	It("reports unknown on a wrapper error", func() {
		srv := livenessServer(http.StatusInternalServerError, `{}`)
		defer srv.Close()

		names, known := session.NewWrapperLiveNames(wrapperapi.NewClient(srv.URL, nil))(ctx)

		Expect(known).To(BeFalse())
		Expect(names).NotTo(BeNil())
		Expect(names).To(BeEmpty())
	})
})
