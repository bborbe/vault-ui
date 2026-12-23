// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi_test

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// The specs in this external test package register on the same Ginkgo global
// suite as the in-package specs, which TestVaultAPI runs. No second RunSpecs.

var _ = Describe("row_changed forwarding", func() {
	It("reaches the SSE handler with the same bytes", func() {
		hub := events.NewHub()
		server := httptest.NewServer(handler.NewEventsHandler(hub, time.Hour, nil))
		defer server.Close()

		resp, err := http.Get(server.URL)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = resp.Body.Close() }()

		lines := make(chan string, 64)
		go func() {
			reader := bufio.NewReader(resp.Body)
			for {
				line, readErr := reader.ReadString('\n')
				if readErr != nil {
					return
				}
				lines <- strings.TrimSuffix(line, "\n")
			}
		}()

		payload := []byte(`{"seq":1,"vault":"personal","kind":"task","id":"T1"}`)
		stopPublish := make(chan struct{})
		go func() {
			ticker := time.NewTicker(20 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopPublish:
					return
				case <-ticker.C:
					hub.Publish(events.Event{Name: vaultapi.RowChangedEvent, Data: payload})
				}
			}
		}()
		defer close(stopPublish)

		var gotEvent, gotData string
		Eventually(func() bool {
			select {
			case line := <-lines:
				switch {
				case strings.HasPrefix(line, "event: "):
					gotEvent = strings.TrimPrefix(line, "event: ")
				case strings.HasPrefix(line, "data: "):
					gotData = strings.TrimPrefix(line, "data: ")
					return gotEvent == vaultapi.RowChangedEvent && gotData == string(payload)
				}
			case <-time.After(50 * time.Millisecond):
			}
			return false
		}, 3*time.Second).Should(BeTrue())
	})
})
