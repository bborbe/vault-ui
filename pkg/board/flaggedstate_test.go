// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board_test

import (
	"context"
	"encoding/json"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-cli/pkg/ops"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/flaggedstate"
)

// fakeFlaggedStates is a flaggedstate.Lookup keyed by flaggedstate.Key and by
// session id, mirroring how the real store resolves a row.
type fakeFlaggedStates struct {
	mu         sync.Mutex
	states     map[string]api.FlaggedStateResponse
	generation uint64
}

func newFakeFlaggedStates() *fakeFlaggedStates {
	return &fakeFlaggedStates{states: map[string]api.FlaggedStateResponse{}}
}

func (f *fakeFlaggedStates) set(vaultName, kind, name, state string, known bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[flaggedstate.Key(vaultName, kind, name)] = api.FlaggedStateResponse{
		State: state,
		Known: known,
	}
	f.generation++
}

func (f *fakeFlaggedStates) setSession(sessionID, state string, known bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[sessionID] = api.FlaggedStateResponse{State: state, Known: known}
	f.generation++
}

func (f *fakeFlaggedStates) State(sessionID, vaultName, kind, name string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if row, ok := f.states[flaggedstate.Key(vaultName, kind, name)]; ok {
		return row.State, row.Known
	}
	if sessionID != "" {
		if row, ok := f.states[sessionID]; ok {
			return row.State, row.Known
		}
	}
	return "", false
}

func (f *fakeFlaggedStates) Generation() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.generation
}

// flagged builds a flagged task item with a session id, so a spec can exercise
// the session-keyed join as well as the composite-key join.
func flagged(name, sessionID string) ops.TaskListItem {
	return item(name, func(i *ops.TaskListItem) {
		i.Flag = true
		i.ClaudeSessionID = sessionID
	})
}

var _ = Describe("flagged_state join", func() {
	var (
		h      *harness
		states *fakeFlaggedStates
	)

	BeforeEach(func() {
		h = newHarness(flagged("Broken Task", "s-broken"), item("Free Task"))
		states = newFakeFlaggedStates()
		h.flaggedStates = states
		h.build()
	})

	tasksByID := func() map[string]api.TaskResponse {
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		byID := map[string]api.TaskResponse{}
		for _, response := range responses {
			byID[response.ID] = response
		}
		return byID
	}

	It("attaches a classified state to a flagged task", func() {
		states.set(vault.VaultName, "task", "Broken Task", "broken", true)

		byID := tasksByID()
		Expect(byID["Broken Task"].FlaggedState).NotTo(BeNil())
		Expect(*byID["Broken Task"].FlaggedState).To(Equal(
			api.FlaggedStateResponse{State: "broken", Known: true},
		))
	})

	It("resolves a flagged task by its session id", func() {
		states.setSession("s-broken", "waiting", true)

		byID := tasksByID()
		Expect(byID["Broken Task"].FlaggedState).NotTo(BeNil())
		Expect(*byID["Broken Task"].FlaggedState).To(Equal(
			api.FlaggedStateResponse{State: "waiting", Known: true},
		))
	})

	It("leaves an unflagged task null even when a state exists for its name", func() {
		states.set(vault.VaultName, "task", "Free Task", "broken", true)

		byID := tasksByID()
		Expect(byID["Free Task"].FlaggedState).To(BeNil())
	})

	It("returns an empty unknown state for a flagged task the lookup does not know", func() {
		byID := tasksByID()
		Expect(byID["Broken Task"].FlaggedState).NotTo(BeNil())
		Expect(*byID["Broken Task"].FlaggedState).To(Equal(
			api.FlaggedStateResponse{State: "", Known: false},
		))
	})

	It("returns excluded with known false", func() {
		states.set(vault.VaultName, "task", "Broken Task", "excluded", false)

		byID := tasksByID()
		Expect(byID["Broken Task"].FlaggedState).NotTo(BeNil())
		Expect(*byID["Broken Task"].FlaggedState).To(Equal(
			api.FlaggedStateResponse{State: "excluded", Known: false},
		))
	})

	It("joins goals and topics by their own kind and not to a task of the same name", func() {
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "Shared", Status: "in_progress", Flag: true},
		}
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Shared", Status: "in_progress", Flag: true},
		}
		states.set(vault.VaultName, "task", "Shared", "broken", true)
		states.set(vault.VaultName, "goal", "Shared", "waiting", true)
		states.set(vault.VaultName, "topic", "Shared", "waiting-on-operator", true)

		goals, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(goals).To(HaveLen(1))
		Expect(goals[0].FlaggedState).NotTo(BeNil())
		Expect(*goals[0].FlaggedState).To(Equal(
			api.FlaggedStateResponse{State: "waiting", Known: true},
		))

		topics, err := h.board.ListTopics(context.Background(), board.TopicQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(topics).To(HaveLen(1))
		Expect(topics[0].FlaggedState).NotTo(BeNil())
		Expect(*topics[0].FlaggedState).To(Equal(
			api.FlaggedStateResponse{State: "waiting-on-operator", Known: true},
		))
	})

	It("renders flagged_state into the JSON body", func() {
		states.set(vault.VaultName, "task", "Broken Task", "broken", true)

		body, err := h.board.ListTasksBody(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		var rows []map[string]json.RawMessage
		Expect(json.Unmarshal(body.Identity, &rows)).To(Succeed())
		Expect(string(rows[0]["flagged_state"])).To(Equal(`{"state":"broken","known":true}`))
	})

	It("serves flagged_state as null when no lookup is wired", func() {
		h.flaggedStates = nil
		h.build()

		body, err := h.board.ListTasksBody(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		var rows []map[string]json.RawMessage
		Expect(json.Unmarshal(body.Identity, &rows)).To(Succeed())
		Expect(string(rows[0]["flagged_state"])).To(Equal("null"))
	})

	It("rebuilds a task body when the flagged-state set changes", func() {
		query := board.TaskQuery{UpcomingHours: 8}
		first, err := h.board.ListTasksBody(context.Background(), query)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(first.Identity)).NotTo(ContainSubstring(`"state":"broken"`))

		states.set(vault.VaultName, "task", "Broken Task", "broken", true)

		second, err := h.board.ListTasksBody(context.Background(), query)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(second.Identity)).To(ContainSubstring(`"state":"broken"`))
	})
})
