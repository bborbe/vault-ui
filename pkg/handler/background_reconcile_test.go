// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing/fstest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/reconcile"
)

// heldReconciler answers a reconcile only once release is closed.
type heldReconciler struct {
	started chan string
	release chan struct{}
	err     error
}

func (h *heldReconciler) Reconcile(
	ctx context.Context, vault, kind, name string, now bool,
) (*reconcile.Response, error) {
	h.started <- name
	select {
	case <-h.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if h.err != nil {
		return nil, h.err
	}
	return &reconcile.Response{Vault: vault, Kind: kind, Name: name, Result: "opened"}, nil
}

var _ = Describe("a reconcile with a request_id", func() {
	var (
		client *heldReconciler
		router http.Handler
		typed  <-chan events.Event
	)

	BeforeEach(func() {
		client = &heldReconciler{started: make(chan string, 32), release: make(chan struct{})}
		hub := events.NewHub()
		var unsubscribe func()
		typed, unsubscribe = hub.SubscribeEvents()
		DeferCleanup(unsubscribe)
		router = handler.CreateHTTPRouter(
			&fakeBoard{}, &fakeMutations{},
			fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
			hub, newStubPageService(), client, nil,
		)
	})

	// post sends one reconcile whose request context ends with the answer, as a
	// real server's does.
	post := func(name, body string) *httptest.ResponseRecorder {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequestWithContext(
			ctx, http.MethodPost, "/api/tasks/"+name+"/reconcile?vault=v", strings.NewReader(body),
		))
		return recorder
	}
	receive := func() handler.ReconcileResult {
		var event events.Event
		Eventually(typed, "5s").Should(Receive(&event))
		Expect(event.Name).To(Equal("reconcile_result"))
		var result handler.ReconcileResult
		Expect(json.Unmarshal(event.Data, &result)).To(Succeed())
		return result
	}

	It("answers 202 while the wrapper still works, then publishes its answer", func() {
		recorder := post("T", `{"request_id":"r1"}`)
		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(recorder.Body.String()).To(MatchJSON(`{"status":"accepted","request_id":"r1"}`))
		Eventually(client.started, "5s").Should(Receive(Equal("T")))
		Consistently(typed, "100ms").ShouldNot(Receive())

		close(client.release)
		result := receive()
		Expect(result.RequestID).To(Equal("r1"))
		Expect(result.Error).To(BeEmpty())
		Expect(result.Response).NotTo(BeNil())
		Expect(result.Response.Name).To(Equal("T"))
		Expect(result.Response.Result).To(Equal("opened"))
	})

	It("publishes why there is no answer", func() {
		client.err = &reconcile.UnavailableError{Reason: "claude-wrapper unreachable"}
		close(client.release)
		Expect(post("T", `{"request_id":"r1"}`).Code).To(Equal(http.StatusAccepted))
		result := receive()
		Expect(result.RequestID).To(Equal("r1"))
		Expect(result.Error).To(Equal("claude-wrapper unreachable"))
		Expect(result.Response).To(BeNil())
	})

	It("starts at most five at once, and never makes a force stop wait", func() {
		for i := range 7 {
			name := fmt.Sprintf("T%d", i)
			Expect(post(name, `{"request_id":"`+name+`"}`).Code).To(Equal(http.StatusAccepted))
		}
		Eventually(client.started, "5s").Should(HaveLen(5))
		Consistently(client.started, "100ms").Should(HaveLen(5))

		Expect(post("Stop", `{"request_id":"stop","now":true}`).Code).To(Equal(http.StatusAccepted))
		Eventually(client.started, "5s").Should(HaveLen(6))

		close(client.release)
		seen := map[string]bool{}
		for range 8 {
			seen[receive().RequestID] = true
		}
		Expect(seen).To(HaveLen(8))
	})

	It("rejects an oversized request_id and calls no wrapper", func() {
		recorder := post("T", `{"request_id":"`+strings.Repeat("x", 129)+`"}`)
		Expect(recorder.Code).To(Equal(http.StatusBadRequest))
		Consistently(client.started, "50ms").ShouldNot(Receive())
	})
})
