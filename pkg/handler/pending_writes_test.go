// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/handler"
)

type pendingWritesBody struct {
	PendingWrites []api.PendingWriteResponse `json:"pending_writes"`
}

func readPendingWrites(b *fakeBoard) (pendingWritesBody, string) {
	resp := httptest.NewRecorder()
	handler.NewPendingWritesHandler(b).ServeHTTP(
		resp,
		httptest.NewRequest(http.MethodGet, "/api/pending-writes", nil),
	)
	ExpectWithOffset(1, resp.Code).To(Equal(http.StatusOK))
	var body pendingWritesBody
	ExpectWithOffset(1, json.Unmarshal(resp.Body.Bytes(), &body)).To(Succeed())
	return body, resp.Body.String()
}

var _ = Describe("Pending writes", func() {
	It("names each unconfirmed write the way a write_failed frame does", func() {
		body, _ := readPendingWrites(&fakeBoard{
			pendingWrites: []api.PendingWriteResponse{{
				Vault: "private-personal", ItemKind: "task", TaskID: "Migrate",
			}},
		})
		Expect(body.PendingWrites).To(Equal([]api.PendingWriteResponse{{
			Vault: "private-personal", ItemKind: "task", TaskID: "Migrate",
		}}))
	})

	It("answers an error instead of an empty list when the board cannot tell", func() {
		resp := httptest.NewRecorder()
		handler.NewPendingWritesHandler(&fakeBoard{err: errors.New("no vaults")}).ServeHTTP(
			resp,
			httptest.NewRequest(http.MethodGet, "/api/pending-writes", nil),
		)
		Expect(resp.Code).To(BeNumerically(">=", http.StatusInternalServerError))
	})

	It("reports an empty array, never null", func() {
		_, raw := readPendingWrites(&fakeBoard{})
		Expect(raw).To(ContainSubstring(`"pending_writes":[]`))
	})
})
