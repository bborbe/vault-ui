// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"time"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/mocks"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/factory"
	"github.com/bborbe/vault-ui/pkg/heartbeat"
	"github.com/bborbe/vault-ui/pkg/session"
	"github.com/bborbe/vault-ui/pkg/websocket"
	websocketmocks "github.com/bborbe/vault-ui/pkg/websocket/mocks"
)

// sessionRegistryFrame is the wire shape of a refresh frame.
type sessionRegistryFrame struct {
	Type     string `json:"type"`
	TaskID   string `json:"task_id"`
	Vault    string `json:"vault"`
	ItemKind string `json:"item_kind"`
}

// fakeStore is a hand-written heartbeat.Store double whose live set a spec moves
// between polls.
type fakeStore struct {
	mu    sync.Mutex
	ids   []string
	known bool
	// notLive are ids the store has seen but reports not live, as it does for a
	// session whose previous run ended.
	notLive []string
}

func newFakeStore(ids ...string) *fakeStore {
	return &fakeStore{ids: ids, known: true}
}

func (s *fakeStore) LiveSessions(_ context.Context) (heartbeat.Listing, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sessions := make([]heartbeat.Session, 0, len(s.ids))
	seen := make([]string, 0, len(s.ids))
	locations := make(map[string]string, len(s.ids)+len(s.notLive))
	for _, id := range s.ids {
		sessions = append(sessions, heartbeat.Session{ID: id})
		seen = append(seen, id)
		locations[id] = "local"
	}
	for _, id := range s.notLive {
		seen = append(seen, id)
		// A session whose previous run ended ran on this host, so the store's row
		// carries location `local` — the one location a local resume can reach.
		locations[id] = "local"
	}
	return heartbeat.Listing{Live: sessions, SeenIDs: seen, SeenLocations: locations}, s.known
}

func (s *fakeStore) IsLive(_ context.Context, sessionID string) (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.ids {
		if id == sessionID {
			return true, s.known
		}
	}
	return false, s.known
}

func (s *fakeStore) set(ids ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ids = ids
	s.known = true
}

func (s *fakeStore) setNotLive(ids ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notLive = ids
}

var _ = Describe("CreateSessionStateWatcher", func() {
	// The poll interval is short so the spec drives the watcher without waiting
	// the production minute.
	const pollInterval = 20 * time.Millisecond

	It("seeds the state on the initial read and pushes two frames per real change", func() {
		loader := &mocks.Loader{}
		loader.GetAllVaultsReturns([]*config.Vault{{
			Name: "personal", Path: tempDir(),
		}}, nil)

		manager := &websocketmocks.WebsocketConnectionManager{}
		state := factory.CreateSessionState()
		store := newFakeStore("seed")

		ctx, cancel := context.WithCancel(context.Background())
		DeferCleanup(cancel)
		go func() {
			defer GinkgoRecover()
			_ = factory.CreateSessionStateWatcher(
				loader, manager, state, factory.CreateSessionSnapshot(state, stubWrapperClient{}), store, pollInterval,
			)(ctx)
		}()

		// The initial read populates the state and pushes nothing. Waiting for
		// it here means the change below cannot be absorbed by it.
		Eventually(func() []heartbeat.Session { return state.Sessions(ctx) }).
			Should(ConsistOf(heartbeat.Session{ID: "seed"}))
		Expect(manager.BroadcastCallCount()).To(Equal(0))

		store.set("seed", "second")
		Eventually(manager.BroadcastCallCount, 5*time.Second, 20*time.Millisecond).Should(Equal(2))

		frames := [][]byte{
			manager.BroadcastArgsForCall(0),
			manager.BroadcastArgsForCall(1),
		}
		kinds := make([]string, 0, len(frames))
		for _, frame := range frames {
			var wire sessionRegistryFrame
			Expect(json.Unmarshal(frame, &wire)).To(Succeed())
			Expect(wire.Type).To(Equal("modified"))
			Expect(wire.TaskID).To(Equal(""))
			Expect(wire.Vault).To(Equal("personal"))
			kinds = append(kinds, wire.ItemKind)
		}
		Expect(kinds).To(ConsistOf("task", "goal"))

		// The frame shape is the existing watcher frame, key for key.
		Expect(frames[0]).To(Equal(websocket.WatcherFrame(ops.WatchEvent{
			Event: "modified", Vault: "personal", Type: "task",
		})))
		Expect(frames[1]).To(Equal(websocket.WatcherFrame(ops.WatchEvent{
			Event: "modified", Vault: "personal", Type: "goal",
		})))

		// A poll that reads the same set pushes no frame.
		Consistently(manager.BroadcastCallCount, 150*time.Millisecond).Should(Equal(2))

		// A third live session is two more frames.
		store.set("seed", "second", "third")
		Eventually(manager.BroadcastCallCount, 5*time.Second, 20*time.Millisecond).Should(Equal(4))
	})

	// A resumed headless worker: the store saw its previous run end, so the
	// snapshot holds the id as seen-but-not-live and transcript recency is
	// suppressed. When the store reports it live again, the frame the watcher
	// pushes makes the browser re-read — and that read must already classify the
	// session live, or the card shows Resume with no later frame to correct it.
	It("serves a just-resumed session as live to the read its frame triggers", func() {
		loader := &mocks.Loader{}
		loader.GetAllVaultsReturns([]*config.Vault{{
			Name: "personal", Path: tempDir(),
		}}, nil)

		state := factory.CreateSessionState()
		snapshot := factory.CreateSessionSnapshot(state, stubWrapperClient{})
		store := newFakeStore()
		store.setNotLive("resumed")

		ctx, cancel := context.WithCancel(context.Background())
		DeferCleanup(cancel)

		// The transcript is fresh: the resumed worker is writing it at "now".
		now := libtime.DateTime(time.Date(2026, 12, 7, 22, 48, 51, 0, time.UTC))
		fresh := func(context.Context, string) *libtime.DateTime {
			return now.Ptr()
		}
		classify := func() session.SessionState {
			return session.ClassifySessionState(ctx, session.ClassifyParams{
				SessionID:           "resumed",
				Now:                 now,
				LiveWindow:          session.DefaultLiveWindow,
				RegistrySessionIDs:  snapshot.RegistrySessionIDs(ctx),
				SeenSessionIDs:      snapshot.SeenSessionIDs(ctx),
				SeenLocalSessionIDs: snapshot.SeenLocalSessionIDs(ctx),
				ResumeSessionIDs:    snapshot.ResumeSessionIDs(ctx),
				LiveIDsUnknown:      !snapshot.LiveIDsKnown(),
				TranscriptMtime:     fresh,
			})
		}

		var mu sync.Mutex
		var atFrame []session.SessionState
		manager := &websocketmocks.WebsocketConnectionManager{}
		manager.BroadcastStub = func([]byte) {
			verdict := classify()
			mu.Lock()
			defer mu.Unlock()
			atFrame = append(atFrame, verdict)
		}

		go func() {
			defer GinkgoRecover()
			_ = factory.CreateSessionStateWatcher(
				loader, manager, state, snapshot, store, pollInterval,
			)(ctx)
		}()

		// The previous run ended: the store has seen the id and reports it not
		// live, and the snapshot's last refresh carried that verdict.
		Eventually(func() []string { return state.SeenIDs(ctx) }).Should(ContainElement("resumed"))
		snapshot.SyncRegistry(ctx)
		Expect(classify()).To(Equal(session.SessionStateQuiet))

		// The resume: the worker heartbeats and the store reports it live.
		store.set("resumed")
		Eventually(manager.BroadcastCallCount, 5*time.Second, 20*time.Millisecond).Should(Equal(2))

		mu.Lock()
		defer mu.Unlock()
		Expect(atFrame).To(HaveExactElements(session.SessionStateLive, session.SessionStateLive))
	})

	It("carries the store's seen locations into the snapshot the board classifies with", func() {
		// The production Registry provider is the only path the board uses, so it
		// must forward SeenLocations: without them SeenLocalSessionIDs is empty,
		// the classifier's quiet branch never fires, and the whole fix is a
		// production no-op while its unit tests still pass.
		state := factory.CreateSessionState()
		state.Replace(heartbeat.Listing{
			Live:          []heartbeat.Session{},
			SeenIDs:       []string{"dead-local", "dead-pod"},
			SeenLocations: map[string]string{"dead-local": "local", "dead-pod": "pod"},
		})
		snapshot := factory.CreateSessionSnapshot(state, stubWrapperClient{})

		Expect(snapshot.RefreshOnce(context.Background())).To(Succeed())

		Expect(snapshot.SeenLocalSessionIDs(context.Background())).To(HaveKey("dead-local"))
		Expect(snapshot.SeenLocalSessionIDs(context.Background())).To(HaveLen(1))
	})

	It("fails when the vault config cannot be loaded", func() {
		loader := &mocks.Loader{}
		loader.GetAllVaultsReturns(nil, os.ErrPermission)

		state := factory.CreateSessionState()
		err := factory.CreateSessionStateWatcher(
			loader, &websocketmocks.WebsocketConnectionManager{},
			state, factory.CreateSessionSnapshot(state, stubWrapperClient{}), newFakeStore("seed"), pollInterval,
		)(context.Background())
		Expect(err).To(HaveOccurred())
	})
})
