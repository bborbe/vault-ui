// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// mutableReadinessClient is a Client that also answers /readiness — the shape
// production's client has. The embedded nil Client satisfies the list methods;
// the readiness specs never call them.
type mutableReadinessClient struct {
	Client
	readiness Readiness
	err       error
}

func (c *mutableReadinessClient) Readiness(_ context.Context) (Readiness, error) {
	return c.readiness, c.err
}

var _ = Describe("vault-api readiness", func() {
	Describe("the client", func() {
		It("decodes unavailable_vaults from /readiness", func() {
			var gotPath string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(
					`{"ready":true,"vault":"private-personal","index_age_seconds":0,` +
						`"unavailable_vaults":["seibert-personal"],` +
						`"indexing_vaults":["private-agent"]}`,
				))
			}))
			defer server.Close()

			readiness, err := New(Config{BaseURL: server.URL}).(ReadinessClient).
				Readiness(context.Background())
			Expect(err).NotTo(HaveOccurred())
			Expect(gotPath).To(Equal("/readiness"))
			Expect(readiness.Ready).To(BeTrue())
			Expect(readiness.UnavailableVaults).To(Equal([]string{"seibert-personal"}))
			Expect(readiness.IndexingVaults).To(Equal([]string{"private-agent"}))
		})

		It("reports no unavailable vaults when the field is absent", func() {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"ready":true,"vault":"private-personal"}`))
			}))
			defer server.Close()

			readiness, err := New(Config{BaseURL: server.URL}).(ReadinessClient).
				Readiness(context.Background())
			Expect(err).NotTo(HaveOccurred())
			Expect(readiness.UnavailableVaults).To(BeEmpty())
		})

		It("returns an error rather than an empty set when vault-api is not ready", func() {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"ready":false,"unavailable_vaults":["seibert-personal"]}`))
			}))
			defer server.Close()

			_, err := New(Config{BaseURL: server.URL}).(ReadinessClient).
				Readiness(context.Background())
			Expect(err).To(HaveOccurred())
			var statusErr StatusError
			Expect(stderrors.As(err, &statusErr)).To(BeTrue())
		})
	})

	Describe("the source", func() {
		It("wires a client that also implements ReadinessClient", func() {
			source := NewSource(&mutableReadinessClient{}, testClock())
			Expect(source.readiness).NotTo(BeNil())
		})

		It("leaves readiness unwired for a list-only client", func() {
			source := NewSource(&fakeClient{}, testClock())
			Expect(source.readiness).To(BeNil())
			changed, err := source.RefreshReadiness(context.Background())
			Expect(err).NotTo(HaveOccurred())
			Expect(changed).To(BeFalse())
			Expect(source.UnavailableVaults()).To(BeEmpty())
		})

		It("stores a listed vault, then clears it once it drops out", func() {
			client := &mutableReadinessClient{readiness: Readiness{
				Ready:             true,
				UnavailableVaults: []string{"seibert-personal"},
			}}
			source := NewSource(client, testClock())

			changed, err := source.RefreshReadiness(context.Background())
			Expect(err).NotTo(HaveOccurred())
			Expect(changed).To(BeTrue())
			Expect(source.UnavailableVaults()).To(Equal([]string{"seibert-personal"}))

			// An unchanged read is not a change: no reason to wake the board.
			changed, err = source.RefreshReadiness(context.Background())
			Expect(err).NotTo(HaveOccurred())
			Expect(changed).To(BeFalse())

			client.readiness = Readiness{Ready: true}
			changed, err = source.RefreshReadiness(context.Background())
			Expect(err).NotTo(HaveOccurred())
			Expect(changed).To(BeTrue())
			Expect(source.UnavailableVaults()).To(BeEmpty())
		})

		It("reports a vault moving from indexing to served, or to failed, as a change", func() {
			client := &mutableReadinessClient{readiness: Readiness{
				Ready:          true,
				IndexingVaults: []string{"private-agent"},
			}}
			source := NewSource(client, testClock())
			changed, err := source.RefreshReadiness(context.Background())
			Expect(err).NotTo(HaveOccurred())
			Expect(changed).To(BeTrue())
			Expect(source.IndexingVaults()).To(Equal([]string{"private-agent"}))
			Expect(source.UnavailableVaults()).To(BeEmpty())

			client.readiness = Readiness{
				Ready:             true,
				UnavailableVaults: []string{"private-agent"},
			}
			changed, err = source.RefreshReadiness(context.Background())
			Expect(err).NotTo(HaveOccurred())
			Expect(changed).To(BeTrue())
			Expect(source.IndexingVaults()).To(BeEmpty())
			Expect(source.UnavailableVaults()).To(Equal([]string{"private-agent"}))

			client.readiness = Readiness{Ready: true, IndexingVaults: []string{"private-agent"}}
			_, err = source.RefreshReadiness(context.Background())
			Expect(err).NotTo(HaveOccurred())
			client.readiness = Readiness{Ready: true}
			changed, err = source.RefreshReadiness(context.Background())
			Expect(err).NotTo(HaveOccurred())
			Expect(changed).To(BeTrue())
			Expect(source.IndexingVaults()).To(BeEmpty())
			Expect(source.UnavailableVaults()).To(BeEmpty())
		})

		It("keeps the previous set when the readiness read fails", func() {
			client := &mutableReadinessClient{readiness: Readiness{
				Ready:             true,
				UnavailableVaults: []string{"seibert-personal"},
			}}
			source := NewSource(client, testClock())
			_, err := source.RefreshReadiness(context.Background())
			Expect(err).NotTo(HaveOccurred())

			client.err = stderrors.New("vault-api unreachable")
			changed, err := source.RefreshReadiness(context.Background())
			Expect(err).To(HaveOccurred())
			Expect(changed).To(BeFalse())
			Expect(source.UnavailableVaults()).To(Equal([]string{"seibert-personal"}))
		})

		It("returns a copy of the set", func() {
			source := NewSource(&mutableReadinessClient{readiness: Readiness{
				Ready:             true,
				UnavailableVaults: []string{"seibert-personal"},
			}}, testClock())
			_, err := source.RefreshReadiness(context.Background())
			Expect(err).NotTo(HaveOccurred())

			got := source.UnavailableVaults()
			got[0] = "mutated"
			Expect(source.UnavailableVaults()).To(Equal([]string{"seibert-personal"}))
		})
	})
})
