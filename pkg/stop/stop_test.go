// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package stop_test

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/stop"
)

var _ = Describe("Client", func() {
	It("posts the row to the stop endpoint and parses a closed answer", func() {
		var got map[string]string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			Expect(r.Method).To(Equal(http.MethodPost))
			Expect(r.URL.Path).To(Equal("/api/1.0/stop"))
			body, _ := io.ReadAll(r.Body)
			Expect(json.Unmarshal(body, &got)).To(Succeed())
			_, _ = w.Write([]byte(`{"vault":"v","kind":"task","name":"T","session_id":"s1","result":"closed","detail":"ok","steps":[{"step":"close","ok":true,"output":"done"}]}`))
		}))
		defer server.Close()

		result, err := stop.NewClient(server.URL, nil).Stop(context.Background(), "v", "task", "T")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(map[string]string{"vault": "v", "kind": "task", "name": "T"}))
		Expect(result.Result).To(Equal(stop.ResultClosed))
		Expect(result.SessionID).To(Equal("s1"))
		Expect(result.Steps).To(HaveLen(1))
		Expect(result.Steps[0].OK).To(BeTrue())
	})

	It("sets force on the body for a force stop", func() {
		var got map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			Expect(r.URL.Path).To(Equal("/api/1.0/stop"))
			body, _ := io.ReadAll(r.Body)
			Expect(json.Unmarshal(body, &got)).To(Succeed())
			_, _ = w.Write([]byte(`{"result":"closed","detail":"killed"}`))
		}))
		defer server.Close()

		result, err := stop.NewClient(server.URL, nil).StopForce(context.Background(), "v", "task", "T")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(map[string]any{
			"vault": "v", "kind": "task", "name": "T", "force": true,
		}))
		Expect(result.Result).To(Equal(stop.ResultClosed))
	})

	It("passes a refusal through as a normal answer", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"result":"refused:dirty-worktree","detail":"worktree dirty"}`))
		}))
		defer server.Close()

		result, err := stop.NewClient(server.URL, nil).Stop(context.Background(), "v", "goal", "G")
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Result).To(Equal("refused:dirty-worktree"))
	})

	It("reports an unreachable wrapper as UnavailableError", func() {
		server := httptest.NewServer(http.NotFoundHandler())
		url := server.URL
		server.Close()

		_, err := stop.NewClient(url, nil).Stop(context.Background(), "v", "task", "T")
		var unavailable *stop.UnavailableError
		Expect(stderrors.As(err, &unavailable)).To(BeTrue())
	})

	It("reports a non-200 answer as UnavailableError", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer server.Close()

		_, err := stop.NewClient(server.URL, nil).Stop(context.Background(), "v", "task", "T")
		var unavailable *stop.UnavailableError
		Expect(stderrors.As(err, &unavailable)).To(BeTrue())
	})

	It("reports an unparseable body as UnavailableError", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("not json"))
		}))
		defer server.Close()

		_, err := stop.NewClient(server.URL, nil).Stop(context.Background(), "v", "task", "T")
		var unavailable *stop.UnavailableError
		Expect(stderrors.As(err, &unavailable)).To(BeTrue())
	})

	It("reports a timeout as a timed out UnavailableError", func() {
		server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer server.Close()

		client := stop.NewClient(server.URL, &http.Client{Timeout: 50 * time.Millisecond})
		_, err := client.Stop(context.Background(), "v", "task", "T")
		var unavailable *stop.UnavailableError
		Expect(stderrors.As(err, &unavailable)).To(BeTrue())
		Expect(unavailable.Error()).To(ContainSubstring("timed out"))
		Expect(unavailable.Error()).NotTo(ContainSubstring("unreachable"))
		Expect(unavailable.Unwrap()).NotTo(BeNil())
	})

	It("includes a truncated body in a non-200 reason", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom-" + strings.Repeat("x", 1000)))
		}))
		defer server.Close()

		_, err := stop.NewClient(server.URL, nil).Stop(context.Background(), "v", "task", "T")
		var unavailable *stop.UnavailableError
		Expect(stderrors.As(err, &unavailable)).To(BeTrue())
		Expect(unavailable.Error()).To(ContainSubstring("boom-"))
		Expect(len([]rune(unavailable.Error()))).To(BeNumerically("<", 400))
	})

	It("reports a 200 with an empty result as UnavailableError", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"vault":"v","result":""}`))
		}))
		defer server.Close()

		_, err := stop.NewClient(server.URL, nil).Stop(context.Background(), "v", "task", "T")
		var unavailable *stop.UnavailableError
		Expect(stderrors.As(err, &unavailable)).To(BeTrue())
	})

	It("unwraps the cause of an unreachable wrapper", func() {
		server := httptest.NewServer(http.NotFoundHandler())
		url := server.URL
		server.Close()

		_, err := stop.NewClient(url, nil).Stop(context.Background(), "v", "task", "T")
		Expect(stderrors.Unwrap(err)).NotTo(BeNil())
	})
})
