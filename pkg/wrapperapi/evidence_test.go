// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package wrapperapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

var _ = Describe("ActivityEvidence", func() {
	It("posts include_resume_evidence and decodes the typed evidence per session", func() {
		var (
			include   bool
			gotIDs    []string
			decodeErr error
		)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Sessions              []string `json:"sessions"`
				IncludeResumeEvidence bool     `json:"include_resume_evidence"`
			}
			decodeErr = json.NewDecoder(r.Body).Decode(&body)
			include = body.IncludeResumeEvidence
			gotIDs = body.Sessions
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"activities":[` +
				`{"session_id":"s1","last_activity":null,"resume":{"transcript":{"status":"found","mtime":"2026-12-10T12:00:00Z"},"local_process":"absent","origin":"local"}},` +
				`{"session_id":"s2","last_activity":null,"resume":{"transcript":{"status":"missing"},"local_process":"absent","origin":"local"}},` +
				`{"session_id":"s3","last_activity":null}` +
				`]}`))
		}))
		defer srv.Close()

		values, err := wrapperapi.NewClient(srv.URL, nil).ActivityEvidence(
			context.Background(), []string{"s1", "s2", "s3"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(decodeErr).NotTo(HaveOccurred())
		Expect(include).To(BeTrue())
		Expect(gotIDs).To(Equal([]string{"s1", "s2", "s3"}))
		Expect(values).To(HaveLen(2))
		Expect(values["s1"].Transcript.Status).To(Equal("found"))
		Expect(values["s1"].Transcript.Mtime).NotTo(BeNil())
		Expect(*values["s1"].Transcript.Mtime).To(Equal("2026-12-10T12:00:00Z"))
		Expect(values["s1"].LocalProcess).To(Equal("absent"))
		Expect(values["s1"].Origin).To(Equal("local"))
		Expect(values["s2"].Transcript.Status).To(Equal("missing"))
		Expect(values["s2"].Transcript.Mtime).To(BeNil())
		Expect(values).NotTo(HaveKey("s3"))
	})

	It("makes no request for an empty id list", func() {
		values, err := wrapperapi.NewClient("http://127.0.0.1:1", nil).ActivityEvidence(
			context.Background(), nil,
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(values).To(BeEmpty())
	})
})
