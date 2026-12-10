// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"net/url"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// startingClient answers every task fetch the way a booting vault-api does.
type startingClient struct {
	fakeClient
}

func (c *startingClient) ListTaskEnvelope(_ context.Context, _ url.Values) (taskList, error) {
	return taskList{}, StatusError{Code: http.StatusServiceUnavailable, Starting: true}
}

var _ = Describe("vault-api starting", func() {
	DescribeTable("the client classifies a non-200 answer",
		func(status int, body string, starting bool) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()
			client := New(Config{BaseURL: server.URL})
			_, err := client.ListTaskEnvelope(context.Background(), url.Values{})
			Expect(err).To(HaveOccurred())
			Expect(IsStarting(err)).To(Equal(starting))
		},
		Entry("503 starting is booting", http.StatusServiceUnavailable, `{"status":"starting"}`, true),
		Entry("503 with another body is an outage", http.StatusServiceUnavailable, `{"ready":false}`, false),
		Entry("401 is not booting", http.StatusUnauthorized, `{"status":"starting"}`, false),
	)

	It("reports Starting while vault-api boots and clears it on the next good poll", func() {
		source := NewSourceFromData([]Task{{Title: "Kept", Vault: "personal"}}, nil, nil, nil)
		source.client = &startingClient{}
		Expect(source.Refresh(context.Background())).To(HaveOccurred())
		Expect(source.Unavailable()).To(BeTrue())
		Expect(source.Starting()).To(BeTrue())
		Expect(source.Tasks("personal")).To(HaveLen(1))

		source.client = &fakeClient{}
		Expect(source.Refresh(context.Background())).To(Succeed())
		Expect(source.Starting()).To(BeFalse())
	})

	It("does not report Starting for an outage", func() {
		source := NewSourceFromData(nil, nil, nil, nil)
		source.client = &completedFailingClient{}
		Expect(source.Refresh(context.Background())).To(HaveOccurred())
		Expect(source.Unavailable()).To(BeTrue())
		Expect(source.Starting()).To(BeFalse())
	})

	It("IsStarting sees through a wrapped error", func() {
		wrapped := stderrors.Join(stderrors.New("poll tasks"), StatusError{Code: 503, Starting: true})
		Expect(IsStarting(wrapped)).To(BeTrue())
	})
})
