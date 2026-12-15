// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations_test

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/mutations"
	"github.com/bborbe/vault-ui/pkg/mutations/mocks"
	"github.com/bborbe/vault-ui/pkg/queue"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// newServiceWithQueue builds a mutation service whose queue is a fake, so a
// spec can capture the queue.Write a route enqueued. readiness is nil to leave
// the write hold unwired.
func newServiceWithQueue(
	h *harness, writeQueue mutations.WriteQueue, readiness vaultapi.ReadinessClient,
) mutations.Service {
	return mutations.New(mutations.Deps{
		Config:    configProvider{cfg: h.cfgPtr},
		Ops:       opsFactory(h.config.Vaults[0], h.writer),
		Launch:    h.launch,
		Locks:     sessionlock.NewRegistry(),
		Publisher: h.publisher,
		Queue:     writeQueue,
		Clock:     libtime.NewCurrentDateTime(),
		Readiness: readiness,
	})
}

var _ = Describe("queued write readiness", func() {
	var (
		h   *harness
		ctx context.Context
	)

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	It("captures a Ready hook that reads booting as not-yet-ready", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"starting"}`))
		}))
		defer server.Close()

		readiness := vaultapi.New(vaultapi.Config{BaseURL: server.URL}).(vaultapi.ReadinessClient)
		writeQueue := &mocks.WriteQueue{}
		service := newServiceWithQueue(h, writeQueue, readiness)

		_, err := service.UpdateTaskStatus(
			ctx, "personal", taskOneID, api.UpdateStatusRequest{Status: "next"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(writeQueue.EnqueueCallCount()).To(Equal(1))

		_, write := writeQueue.EnqueueArgsForCall(0)
		Expect(write.Ready).NotTo(BeNil())
		ready, readyErr := write.Ready(ctx)
		Expect(readyErr).NotTo(HaveOccurred())
		Expect(ready).To(BeFalse())
	})

	It("leaves Ready nil when no readiness client is wired", func() {
		writeQueue := &mocks.WriteQueue{}
		service := newServiceWithQueue(h, writeQueue, nil)

		_, err := service.UpdateTaskStatus(
			ctx, "personal", taskOneID, api.UpdateStatusRequest{Status: "next"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(writeQueue.EnqueueCallCount()).To(Equal(1))

		_, write := writeQueue.EnqueueArgsForCall(0)
		Expect(write.Ready).To(BeNil())
	})

	It("preserves the boot-gate cause through a converted write closure", func() {
		cause := errors.Wrap(
			ctx, vaultapi.StatusError{Code: 503, Starting: true}, "find task",
		)
		h.writer.FailWith(cause)
		writeQueue := &mocks.WriteQueue{}
		service := newServiceWithQueue(h, writeQueue, nil)

		_, err := service.UpdateTaskStatus(
			ctx, "personal", taskOneID, api.UpdateStatusRequest{Status: "next"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(writeQueue.EnqueueCallCount()).To(Equal(1))

		_, write := writeQueue.EnqueueArgsForCall(0)
		applyErr := write.Apply(ctx)
		Expect(applyErr).To(HaveOccurred())
		Expect(queue.IsTransient(applyErr)).To(BeTrue())

		var httpErr *mutations.HTTPError
		Expect(stderrors.As(applyErr, &httpErr)).To(BeTrue())
		Expect(httpErr.Status).To(Equal(500))
		Expect(httpErr.Detail).To(ContainSubstring(cause.Error()))
	})
})
