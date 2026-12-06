// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package flaggedstate_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/flaggedstate"
)

const (
	vaultA = "private-personal"
	vaultB = "seibert-brogrammers"
)

// payload renders a flagged-states envelope from pre-rendered family blocks.
func payload(families ...string) string {
	return `{"families":[` + strings.Join(families, ",") + `]}`
}

// family renders one family block. Counts carries the underscore token set the
// store must never read; it is here so a test payload mirrors the wire shape.
func family(name string, ticked bool, rows ...string) string {
	return `{"family":"` + name + `","ticked":` + strconv.FormatBool(ticked) +
		`,"ticked_at":"2026-12-06T10:00:00Z","counts":{"waiting_on_operator":3},"total":` +
		strconv.Itoa(len(rows)) + `,"rows":[` + strings.Join(rows, ",") + `]}`
}

// row renders one flagged row. Reason is parsed but never forwarded.
func row(key, state string) string {
	return `{"key":"` + key + `","state":"` + state + `","reason":"ignored"}`
}

// serve returns a server that always answers payload with status.
func serve(payload string, status int) *httptest.Server {
	server, _ := serveMutable(payload, status)
	return server
}

// serveMutable returns a server whose status can be changed after start.
func serveMutable(payload string, status int) (*httptest.Server, *int32) {
	current := int32(status)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Expect(r.URL.Path).To(Equal("/api/1.0/flagged-states"))
		w.WriteHeader(int(atomic.LoadInt32(&current)))
		_, _ = w.Write([]byte(payload))
	}))
	return server, &current
}

var _ = Describe("Client", func() {
	It("parses a valid payload", func() {
		server := serve(payload(
			family(vaultA, true, row(flaggedstate.Key(vaultA, "task", "Card"), flaggedstate.StateRunning)),
		), http.StatusOK)
		defer server.Close()

		families, err := flaggedstate.NewClient(server.URL, nil).Families(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(families).To(HaveLen(1))
		Expect(families[0].Family).To(Equal(vaultA))
		Expect(families[0].Ticked).To(BeTrue())
		Expect(families[0].Rows).To(HaveLen(1))
		Expect(families[0].Rows[0].State).To(Equal(flaggedstate.StateRunning))
	})

	It("errors on a non-200", func() {
		server := serve(`oops`, http.StatusInternalServerError)
		defer server.Close()

		_, err := flaggedstate.NewClient(server.URL, nil).Families(context.Background())
		Expect(err).To(HaveOccurred())
	})

	It("errors on an unreachable server", func() {
		_, err := flaggedstate.NewClient("http://127.0.0.1:1", nil).Families(context.Background())
		Expect(err).To(HaveOccurred())
	})

	It("errors on a malformed body", func() {
		server := serve(`{not json`, http.StatusOK)
		defer server.Close()

		_, err := flaggedstate.NewClient(server.URL, nil).Families(context.Background())
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("States", func() {
	It("503 no-tick-yet yields known=false", func() {
		server, status := serveMutable(payload(
			family(vaultA, true, row(flaggedstate.Key(vaultA, "task", "Card"), flaggedstate.StateRunning)),
		), http.StatusOK)
		defer server.Close()

		states := flaggedstate.NewStates(flaggedstate.StatesParams{
			Client: flaggedstate.NewClient(server.URL, nil),
		})
		Expect(states.Refresh(context.Background())).To(BeTrue())
		got := states.State("", vaultA, "task", "Card")
		Expect(got.Known).To(BeTrue())
		Expect(got.State).To(Equal(flaggedstate.StateRunning))

		atomic.StoreInt32(status, http.StatusServiceUnavailable)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		Expect(states.State("", vaultA, "task", "Card").Known).To(BeFalse())
	})

	It("an unknown key yields known=false", func() {
		server := serve(payload(
			family(vaultA, true, row(flaggedstate.Key(vaultA, "task", "Card"), flaggedstate.StateRunning)),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		Expect(states.State("", vaultA, "task", "Other").Known).To(BeFalse())
	})

	It("an excluded row yields known=false", func() {
		server := serve(payload(
			family(vaultA, true, row(flaggedstate.Key(vaultA, "task", "Excluded"), flaggedstate.StateExcluded)),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		got := states.State("", vaultA, "task", "Excluded")
		Expect(got.Known).To(BeFalse())
		Expect(got.State).To(Equal(flaggedstate.StateExcluded))
	})

	It("a family with ticked: false yields known=false for every card in that family", func() {
		server := serve(payload(
			family(vaultA, false,
				row(flaggedstate.Key(vaultA, "task", "One"), flaggedstate.StateRunning),
				row(flaggedstate.Key(vaultA, "goal", "Two"), flaggedstate.StateBroken),
			),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		Expect(states.State("", vaultA, "task", "One").Known).To(BeFalse())
		Expect(states.State("", vaultA, "goal", "Two").Known).To(BeFalse())
	})

	It("a session-id key resolves to its row", func() {
		server := serve(payload(
			family(vaultA, true, row("sess-1", flaggedstate.StateRunning)),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		got := states.State("sess-1", vaultA, "task", "Whatever")
		Expect(got.Known).To(BeTrue())
		Expect(got.State).To(Equal(flaggedstate.StateRunning))
	})

	It("a <vault>/<kind>/<name> key resolves to its row", func() {
		server := serve(payload(
			family(vaultA, true,
				row(flaggedstate.Key(vaultA, "task", "Named"), flaggedstate.StateWaiting),
			),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		got := states.State("", vaultA, "task", "Named")
		Expect(got.Known).To(BeTrue())
		Expect(got.State).To(Equal(flaggedstate.StateWaiting))
	})

	It("two families' identical row names do not collide", func() {
		server := serve(payload(
			family(vaultA, true, row(flaggedstate.Key(vaultA, "task", "Same"), flaggedstate.StateRunning)),
			family(vaultB, true, row(flaggedstate.Key(vaultB, "task", "Same"), flaggedstate.StateBroken)),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		Expect(states.State("", vaultA, "task", "Same").State).To(Equal(flaggedstate.StateRunning))
		Expect(states.State("", vaultB, "task", "Same").State).To(Equal(flaggedstate.StateBroken))
	})

	It("advances the generation only when the verdict set changes and calls Changed once", func() {
		server := serve(payload(
			family(vaultA, true, row(flaggedstate.Key(vaultA, "task", "Card"), flaggedstate.StateRunning)),
		), http.StatusOK)
		defer server.Close()

		var changed int32
		states := flaggedstate.NewStates(flaggedstate.StatesParams{
			Client:  flaggedstate.NewClient(server.URL, nil),
			Changed: func() { atomic.AddInt32(&changed, 1) },
		})

		Expect(states.Refresh(context.Background())).To(BeTrue())
		generation := states.Generation()
		Expect(generation).To(Equal(uint64(1)))
		Expect(states.Refresh(context.Background())).To(BeFalse())
		Expect(states.Generation()).To(Equal(generation))
		Expect(atomic.LoadInt32(&changed)).To(Equal(int32(1)))
	})

	It("fails open: an unreachable wrapper empties the verdict set without error", func() {
		server := serve(payload(
			family(vaultA, true, row(flaggedstate.Key(vaultA, "task", "Card"), flaggedstate.StateRunning)),
		), http.StatusOK)
		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		Expect(states.State("", vaultA, "task", "Card").Known).To(BeTrue())

		server.Close()

		Expect(states.Refresh(context.Background())).To(BeTrue())
		Expect(states.State("", vaultA, "task", "Card").Known).To(BeFalse())
	})

	It("fails open: a malformed body yields an empty store", func() {
		server := serve(`{not json`, http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeFalse())
		Expect(states.Generation()).To(Equal(uint64(0)))
		Expect(states.State("", vaultA, "task", "Card").Known).To(BeFalse())
	})

	It("Run returns nil when the context is cancelled", func() {
		ctx, cancel := context.WithCancel(context.Background())
		states := flaggedstate.NewStates(flaggedstate.StatesParams{
			Client:   flaggedstate.NewClient("http://127.0.0.1:1", nil),
			Interval: time.Millisecond,
		})
		done := make(chan error, 1)
		go func() { done <- states.Run(ctx) }()
		time.Sleep(10 * time.Millisecond)
		cancel()
		Eventually(done).Should(Receive(BeNil()))
	})
})

func newStates(server *httptest.Server) flaggedstate.States {
	return flaggedstate.NewStates(flaggedstate.StatesParams{
		Client: flaggedstate.NewClient(server.URL, nil),
	})
}
