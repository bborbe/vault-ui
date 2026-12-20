// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pane_test

import (
	"context"
	stderrors "errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	libtime "github.com/bborbe/time"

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

	It("reuses a cached pane within the TTL and asks again after it expires", func() {
		server, requests := wrapperServer(http.StatusOK,
			`{"session_id":"s1","pane_id":"7","window_id":2,"tab_name":"work"}`)
		DeferCleanup(server.Close)
		clock := libtime.NewCurrentDateTime()
		clock.SetNow(libtime.DateTime(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)))
		resolver := pane.NewWrapperResolverWithCache(
			wrapperapi.NewClient(server.URL, server.Client()), 30*time.Second, clock,
		)

		paneID, ok := resolver.Resolve(context.Background(), "s1")
		Expect(ok).To(BeTrue())
		Expect(paneID).To(Equal("7"))
		Expect(*requests).To(Equal(1))

		// Within the TTL the cached answer is served without a wrapper call.
		clock.SetNow(libtime.DateTime(time.Date(2026, 12, 20, 12, 0, 20, 0, time.UTC)))
		paneID, ok = resolver.Resolve(context.Background(), "s1")
		Expect(ok).To(BeTrue())
		Expect(paneID).To(Equal("7"))
		Expect(*requests).To(Equal(1))

		// Past the TTL the resolver asks claude-wrapper again.
		clock.SetNow(libtime.DateTime(time.Date(2026, 12, 20, 12, 0, 31, 0, time.UTC)))
		_, ok = resolver.Resolve(context.Background(), "s1")
		Expect(ok).To(BeTrue())
		Expect(*requests).To(Equal(2))
	})

	It("caches a no-pane answer but not a transport failure", func() {
		noPaneServer, noPaneRequests := wrapperServer(http.StatusNotFound,
			`{"error":{"code":"Not Found","message":"no-pane: session has no pane"}}`)
		DeferCleanup(noPaneServer.Close)
		noPane := pane.NewWrapperResolver(wrapperapi.NewClient(noPaneServer.URL, noPaneServer.Client()))
		_, ok := noPane.Resolve(context.Background(), "headless")
		Expect(ok).To(BeFalse())
		_, ok = noPane.Resolve(context.Background(), "headless")
		Expect(ok).To(BeFalse())
		Expect(*noPaneRequests).To(Equal(1), "a definite no-pane answer is cached")

		failingServer, failingRequests := wrapperServer(http.StatusInternalServerError, `oops`)
		DeferCleanup(failingServer.Close)
		failing := pane.NewWrapperResolver(wrapperapi.NewClient(failingServer.URL, failingServer.Client()))
		_, ok = failing.Resolve(context.Background(), "s1")
		Expect(ok).To(BeFalse())
		_, ok = failing.Resolve(context.Background(), "s1")
		Expect(ok).To(BeFalse())
		Expect(*failingRequests).To(Equal(2), "a transport failure must not be cached")
	})

	It("resolves a batch concurrently within the concurrency bound", func() {
		// Each lookup sleeps so the wall time shows whether the batch ran in
		// groups or one after another: 16 ids at 100ms each costs ~200ms at a
		// bound of 8 and ~1.6s sequentially.
		const lookupDelay = 100 * time.Millisecond
		var mu sync.Mutex
		inFlight, maxInFlight := 0, 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			inFlight++
			if inFlight > maxInFlight {
				maxInFlight = inFlight
			}
			mu.Unlock()
			defer func() {
				mu.Lock()
				inFlight--
				mu.Unlock()
			}()
			time.Sleep(lookupDelay)
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/1.0/sessions/"), "/pane")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, `{"session_id":%q,"pane_id":%q}`, id, "pane-"+id)
		}))
		DeferCleanup(server.Close)
		resolver := pane.NewWrapperResolver(wrapperapi.NewClient(server.URL, server.Client()))

		ids := make([]string, 16)
		for i := range ids {
			ids[i] = fmt.Sprintf("s%d", i)
		}
		start := time.Now()
		resolved := resolver.ResolveAll(context.Background(), ids)
		elapsed := time.Since(start)

		Expect(resolved).To(HaveLen(len(ids)))
		for _, id := range ids {
			Expect(resolved[id]).To(Equal("pane-" + id))
		}
		mu.Lock()
		max := maxInFlight
		mu.Unlock()
		Expect(max).To(BeNumerically(">", 1), "lookups must overlap, not run sequentially")
		Expect(max).To(BeNumerically("<=", pane.DefaultResolveConcurrency),
			"the in-flight bound must hold")
		Expect(elapsed).To(BeNumerically("<", 800*time.Millisecond),
			"a bounded-concurrency batch must not pay the sequential cost")
	})

	It("returns the partial results when the batch budget runs out", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "/fast/pane") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"session_id":"fast","pane_id":"7"}`))
				return
			}
			// Hold the slow lookup until the request context is cancelled, so
			// a batch that ignored cancellation would block the full 2s.
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"session_id":"slow","pane_id":"9"}`))
		}))
		DeferCleanup(server.Close)
		resolver := pane.NewWrapperResolver(wrapperapi.NewClient(server.URL, server.Client()))

		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		start := time.Now()
		resolved := resolver.ResolveAll(ctx, []string{"fast", "slow"})
		elapsed := time.Since(start)

		Expect(resolved).To(Equal(map[string]string{"fast": "7"}))
		Expect(elapsed).To(BeNumerically("<", 1500*time.Millisecond),
			"the batch must stop when its context runs out, not wait for the slow lookup")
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
