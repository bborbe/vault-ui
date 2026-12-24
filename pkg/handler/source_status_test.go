// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/handler"
)

// sourceStatusBody is the GET /api/source-status response as the frontend reads it.
type sourceStatusBody struct {
	Unavailable       bool     `json:"unavailable"`
	Degraded          bool     `json:"degraded"`
	Starting          bool     `json:"starting"`
	UnavailableVaults []string `json:"unavailable_vaults"`
	IndexingVaults    []string `json:"indexing_vaults"`
}

func readSourceStatus(b *fakeBoard) sourceStatusBody {
	resp := httptest.NewRecorder()
	handler.NewSourceStatusHandler(b).ServeHTTP(
		resp,
		httptest.NewRequest(http.MethodGet, "/api/source-status", nil),
	)
	ExpectWithOffset(1, resp.Code).To(Equal(http.StatusOK))
	var body sourceStatusBody
	ExpectWithOffset(1, json.Unmarshal(resp.Body.Bytes(), &body)).To(Succeed())
	return body
}

var _ = Describe("Source status", func() {
	It("names the vaults vault-api cannot index", func() {
		body := readSourceStatus(&fakeBoard{unavailableVaults: []string{"seibert-personal"}})
		Expect(body.Unavailable).To(BeFalse())
		Expect(body.UnavailableVaults).To(Equal([]string{"seibert-personal"}))
	})

	It("names a vault that is still indexing apart from one that failed", func() {
		body := readSourceStatus(&fakeBoard{indexingVaults: []string{"private-agent"}})
		Expect(body.IndexingVaults).To(Equal([]string{"private-agent"}))
		Expect(body.UnavailableVaults).To(BeEmpty())
	})

	It("reports an empty array, never null, when every vault is readable", func() {
		body := readSourceStatus(&fakeBoard{})
		Expect(body.IndexingVaults).NotTo(BeNil())
		Expect(body.IndexingVaults).To(BeEmpty())
		Expect(body.UnavailableVaults).NotTo(BeNil())
		Expect(body.UnavailableVaults).To(BeEmpty())
	})

	It("reports the degraded banner level", func() {
		body := readSourceStatus(&fakeBoard{degraded: true})
		Expect(body.Degraded).To(BeTrue())
		Expect(body.Unavailable).To(BeFalse())
	})
})
