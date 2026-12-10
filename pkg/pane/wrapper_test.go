// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pane_test

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/pane"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// wrapperServer answers every request with status and body and counts requests.
func wrapperServer(status int, body string) (*httptest.Server, *int) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	return server, &requests
}

// paneResolverFor wires a wrapper resolver to a canned server.
func paneResolverFor(status int, body string) (pane.Resolver, *int) {
	server, requests := wrapperServer(status, body)
	DeferCleanup(server.Close)
	return pane.NewWrapperResolver(wrapperapi.NewClient(server.URL, server.Client())), requests
}

// jumperFor wires a wrapper jumper to a canned server.
func jumperFor(status int, body string) (pane.Jumper, *int) {
	server, requests := wrapperServer(status, body)
	DeferCleanup(server.Close)
	return pane.NewWrapperJumper(wrapperapi.NewClient(server.URL, server.Client())), requests
}

var _ = Describe("WrapperResolver", func() {
	It("returns the pane id from a 200 body", func() {
		resolver, _ := paneResolverFor(http.StatusOK,
			`{"session_id":"s1","pane_id":"7","window_id":2,"tab_name":"work"}`)

		paneID, ok := resolver.Resolve(context.Background(), "s1")
		Expect(ok).To(BeTrue())
		Expect(paneID).To(Equal("7"))
	})

	It("returns (\"\", false) for a no-pane answer", func() {
		resolver, _ := paneResolverFor(http.StatusNotFound,
			`{"error":{"code":"Not Found","message":"no-pane: session has no pane"}}`)

		paneID, ok := resolver.Resolve(context.Background(), "s1")
		Expect(ok).To(BeFalse())
		Expect(paneID).To(BeEmpty())
	})

	It("returns (\"\", false) for a not_found answer", func() {
		resolver, _ := paneResolverFor(http.StatusNotFound,
			`{"error":{"code":"Not Found","message":"session \"s1\" not found"}}`)

		paneID, ok := resolver.Resolve(context.Background(), "s1")
		Expect(ok).To(BeFalse())
		Expect(paneID).To(BeEmpty())
	})

	It("returns (\"\", false) for a 500", func() {
		resolver, _ := paneResolverFor(http.StatusInternalServerError, `oops`)

		paneID, ok := resolver.Resolve(context.Background(), "s1")
		Expect(ok).To(BeFalse())
		Expect(paneID).To(BeEmpty())
	})

	It("returns (\"\", false) for an empty session id without a request", func() {
		resolver, requests := paneResolverFor(http.StatusOK,
			`{"session_id":"s1","pane_id":"7"}`)

		paneID, ok := resolver.Resolve(context.Background(), "")
		Expect(ok).To(BeFalse())
		Expect(paneID).To(BeEmpty())
		Expect(*requests).To(Equal(0))
	})

	It("returns only the resolved ids from ResolveAll", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case strings.Contains(r.URL.Path, "/s1/pane"):
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"session_id":"s1","pane_id":"7"}`))
			case strings.Contains(r.URL.Path, "/s3/pane"):
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"session_id":"s3","pane_id":"9"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(
					`{"error":{"code":"Not Found","message":"no-pane: session has no pane"}}`))
			}
		}))
		DeferCleanup(server.Close)
		resolver := pane.NewWrapperResolver(wrapperapi.NewClient(server.URL, server.Client()))

		resolved := resolver.ResolveAll(context.Background(), []string{"s1", "s2", "s3"})

		Expect(resolved).To(Equal(map[string]string{"s1": "7", "s3": "9"}))
	})

	It("makes zero requests for an empty slice", func() {
		resolver, requests := paneResolverFor(http.StatusOK, `{}`)

		resolved := resolver.ResolveAll(context.Background(), nil)

		Expect(resolved).NotTo(BeNil())
		Expect(resolved).To(BeEmpty())
		Expect(*requests).To(Equal(0))
	})
})

var _ = Describe("WrapperJumper", func() {
	It("returns nil for activated true", func() {
		jumper, _ := jumperFor(http.StatusOK,
			`{"session_id":"s1","pane_id":"7","activated":true}`)

		Expect(jumper.Jump(context.Background(), "s1")).To(Succeed())
	})

	It("returns ErrNoPane for a no-pane answer", func() {
		jumper, _ := jumperFor(http.StatusNotFound,
			`{"error":{"code":"Not Found","message":"no-pane: session has no pane"}}`)

		err := jumper.Jump(context.Background(), "s1")
		Expect(err).To(HaveOccurred())
		Expect(stderrors.Is(err, pane.ErrNoPane)).To(BeTrue())
	})

	It("returns a non-nil error for activated false", func() {
		jumper, _ := jumperFor(http.StatusOK,
			`{"session_id":"s1","pane_id":"7","activated":false}`)

		err := jumper.Jump(context.Background(), "s1")
		Expect(err).To(HaveOccurred())
		Expect(stderrors.Is(err, pane.ErrNoPane)).To(BeFalse())
	})

	It("returns a non-ErrNoPane error for a 502 jump-failed body", func() {
		jumper, _ := jumperFor(http.StatusBadGateway,
			`{"error":{"code":"jump-failed","message":"activation failed"}}`)

		err := jumper.Jump(context.Background(), "s1")
		Expect(err).To(HaveOccurred())
		Expect(stderrors.Is(err, pane.ErrNoPane)).To(BeFalse())
	})
})
