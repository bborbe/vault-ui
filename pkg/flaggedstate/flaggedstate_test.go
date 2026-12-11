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

// serve returns a server that always answers payload with status, mirroring
// openable_test.go's helper.
func serve(payload string, status int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Expect(r.URL.Path).To(Equal("/api/1.0/flagged-states"))
		w.WriteHeader(status)
		_, _ = w.Write([]byte(payload))
	}))
}

// serveMutable returns a server whose status can be changed after start, so the
// no-tick-yet spec can begin with a classified payload and then fail.
func serveMutable(payload string, status int) (*httptest.Server, *int32) {
	current := int32(status)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Expect(r.URL.Path).To(Equal("/api/1.0/flagged-states"))
		w.WriteHeader(int(atomic.LoadInt32(&current)))
		_, _ = w.Write([]byte(payload))
	}))
	return server, &current
}

func newStates(server *httptest.Server) flaggedstate.States {
	return flaggedstate.NewStates(flaggedstate.StatesParams{
		Client: flaggedstate.NewClient(server.URL, nil),
	})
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

	It("errors on a malformed body", func() {
		server := serve(`{not json`, http.StatusOK)
		defer server.Close()

		_, err := flaggedstate.NewClient(server.URL, nil).Families(context.Background())
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("States", func() {
	It("fails open on 503 no-tick-yet: known=false", func() {
		server, status := serveMutable(payload(
			family(vaultA, true, row(flaggedstate.Key(vaultA, "task", "Card"), flaggedstate.StateRunning)),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		state, known := states.State("", vaultA, "task", "Card")
		Expect(known).To(BeTrue())
		Expect(state).To(Equal(flaggedstate.StateRunning))

		atomic.StoreInt32(status, http.StatusServiceUnavailable)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		state, known = states.State("", vaultA, "task", "Card")
		Expect(known).To(BeFalse())
		Expect(state).To(Equal(""))
	})

	It("yields known=false for an unknown key", func() {
		server := serve(payload(
			family(vaultA, true, row(flaggedstate.Key(vaultA, "task", "Card"), flaggedstate.StateRunning)),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		state, known := states.State("", vaultA, "task", "Other")
		Expect(known).To(BeFalse())
		Expect(state).To(Equal(""))
	})

	It("yields known=false for an excluded row", func() {
		server := serve(payload(
			family(vaultA, true, row(flaggedstate.Key(vaultA, "task", "Excluded"), flaggedstate.StateExcluded)),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		state, known := states.State("", vaultA, "task", "Excluded")
		Expect(known).To(BeFalse())
		Expect(state).To(Equal(flaggedstate.StateExcluded))
	})

	It("yields known=false for every card in a family with ticked=false", func() {
		server := serve(payload(
			family(vaultA, false,
				row(flaggedstate.Key(vaultA, "task", "One"), flaggedstate.StateRunning),
				row(flaggedstate.Key(vaultA, "goal", "Two"), flaggedstate.StateBroken),
			),
			family(vaultB, true,
				row(flaggedstate.Key(vaultB, "task", "Sibling"), flaggedstate.StateWaiting),
			),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())

		state, known := states.State("", vaultA, "task", "One")
		Expect(known).To(BeFalse())
		Expect(state).To(Equal(""))
		state, known = states.State("", vaultA, "goal", "Two")
		Expect(known).To(BeFalse())
		Expect(state).To(Equal(""))

		// The ticked sibling proves the gate, not an empty payload.
		state, known = states.State("", vaultB, "task", "Sibling")
		Expect(known).To(BeTrue())
		Expect(state).To(Equal(flaggedstate.StateWaiting))
	})

	It("resolves a session-id key to its row", func() {
		server := serve(payload(
			family(vaultA, true, row("sess-1", flaggedstate.StateRunning)),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		state, known := states.State("sess-1", vaultA, "task", "Whatever")
		Expect(known).To(BeTrue())
		Expect(state).To(Equal(flaggedstate.StateRunning))
	})

	It("resolves a <vault>/<kind>/<name> key to its row", func() {
		server := serve(payload(
			family(vaultA, true,
				row(flaggedstate.Key(vaultA, "task", "Named"), flaggedstate.StateWaiting),
			),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		state, known := states.State("", vaultA, "task", "Named")
		Expect(known).To(BeTrue())
		Expect(state).To(Equal(flaggedstate.StateWaiting))
	})

	It("does not collide two families' identical row names", func() {
		server := serve(payload(
			family(vaultA, true,
				row(flaggedstate.Key(vaultA, "task", "Same Name"), flaggedstate.StateBroken),
			),
			family(vaultB, true,
				row(flaggedstate.Key(vaultB, "task", "Same Name"), flaggedstate.StateWaiting),
			),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())

		state, known := states.State("", vaultA, "task", "Same Name")
		Expect(known).To(BeTrue())
		Expect(state).To(Equal(flaggedstate.StateBroken))

		state, known = states.State("", vaultB, "task", "Same Name")
		Expect(known).To(BeTrue())
		Expect(state).To(Equal(flaggedstate.StateWaiting))
	})

	It("treats an unrecognised state as unknown", func() {
		server := serve(payload(
			family(vaultA, true,
				row(flaggedstate.Key(vaultA, "task", "Mystery"), "something-new"),
			),
		), http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeTrue())
		state, known := states.State("", vaultA, "task", "Mystery")
		Expect(known).To(BeFalse())
		Expect(state).To(Equal(""))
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
		_, known := states.State("", vaultA, "task", "Card")
		Expect(known).To(BeTrue())

		server.Close()

		Expect(states.Refresh(context.Background())).To(BeTrue())
		_, known = states.State("", vaultA, "task", "Card")
		Expect(known).To(BeFalse())
	})

	It("fails open: a malformed body yields an empty store", func() {
		server := serve(`{not json`, http.StatusOK)
		defer server.Close()

		states := newStates(server)
		Expect(states.Refresh(context.Background())).To(BeFalse())
		Expect(states.Generation()).To(Equal(uint64(0)))
		_, known := states.State("", vaultA, "task", "Card")
		Expect(known).To(BeFalse())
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
