// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"net/http"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/events"
	queuemocks "github.com/bborbe/vault-ui/pkg/queue/mocks"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/websocket"
)

var _ = Describe("CreateAPIHandler write-queue readiness wiring", func() {
	It("wires a Ready hook on a queued frontmatter write", func() {
		loader, configPath, _ := apiFixture()
		writeQueue := &queuemocks.Queue{}
		handler := newTestAPIHandlerWithQueue(
			loader, configPath,
			websocket.NewConnectionManager(websocket.NewMetrics()),
			events.NewHub(),
			vaultapi.NewSourceFromData(nil, nil, nil, nil),
			writeQueue,
		)

		req := httptest.NewRequest(
			http.MethodPatch,
			"/api/tasks/Task%20A/status?vault=personal",
			strings.NewReader(`{"status":"next"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)

		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(writeQueue.EnqueueCallCount()).To(Equal(1))
		_, write := writeQueue.EnqueueArgsForCall(0)
		// Only the presence is asserted here: CreateMutationService builds the
		// closure from defaultWriter(), a process-wide sync.OnceValue bound to
		// VAULT_API_URL at first use, so a factory spec cannot point it at an
		// httptest server without consuming the Once first.
		Expect(write.Ready).NotTo(BeNil())
	})
})
