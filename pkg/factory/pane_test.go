// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing/fstest"

	"github.com/bborbe/vault-cli/mocks"
	"github.com/bborbe/vault-cli/pkg/config"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/factory"
	"github.com/bborbe/vault-ui/pkg/heartbeat"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/websocket"
)

// liveSessionID is the session id the pane specs resolve.
const liveSessionID = "11111111-1111-1111-1111-111111111111"

// recordingPaneResolver records single-session Resolve calls and batch
// ResolveAll calls separately, so a spec can tell a list read's one batch from
// a jump's one single-session resolve.
type recordingPaneResolver struct {
	panes        map[string]string
	resolveCalls []string
	allCalls     [][]string
}

func (r *recordingPaneResolver) Resolve(_ context.Context, sessionID string) (string, bool) {
	r.resolveCalls = append(r.resolveCalls, sessionID)
	pane, ok := r.panes[sessionID]
	return pane, ok
}

func (r *recordingPaneResolver) ResolveAll(
	_ context.Context,
	sessionIDs []string,
) map[string]string {
	r.allCalls = append(r.allCalls, append([]string(nil), sessionIDs...))
	resolved := map[string]string{}
	for _, sessionID := range sessionIDs {
		if pane, ok := r.panes[sessionID]; ok {
			resolved[sessionID] = pane
		}
	}
	return resolved
}

// paneFixture builds a vault holding one live task, so the board classifies it
// "live" once the attention store's live set is seeded into the session state.
func paneFixture() (config.Loader, string, string, string) {
	vaultDir := tempDir()
	Expect(os.MkdirAll(filepath.Join(vaultDir, "24 Tasks"), 0750)).To(Succeed())
	Expect(os.MkdirAll(filepath.Join(vaultDir, "23 Goals"), 0750)).To(Succeed())
	writeFile(
		vaultDir, "24 Tasks/LiveTask.md",
		"---\nstatus: in_progress\nclaude_session_id: "+liveSessionID+"\n---\n# LiveTask\n",
	)
	writeFile(vaultDir, "23 Goals/Goal A.md", "---\nstatus: in_progress\n---\n# Goal A\n")

	configPath := filepath.Join(tempDir(), "config.yaml")
	Expect(os.WriteFile(configPath, []byte("host: 127.0.0.1\n"), 0600)).To(Succeed())

	homeDir := tempDir()

	loader := &mocks.Loader{}
	loader.GetAllVaultsReturns([]*config.Vault{{
		Name:     "personal",
		Path:     vaultDir,
		TasksDir: "24 Tasks",
		GoalsDir: "23 Goals",
	}}, nil)
	loader.GetCurrentUserReturns("tester", nil)
	return loader, configPath, homeDir, vaultDir
}

// paneHandler wires CreateAPIHandler exactly as production does over a warmed
// page index, with the given pane resolver in the fourth position.
func paneHandler(
	loader config.Loader,
	configPath string,
	homeDir string,
	paneResolver *recordingPaneResolver,
	source *vaultapi.Source,
) http.Handler {
	readiness := vaultui.NewReadiness()
	readiness.SetReady()

	// The board reads the live set from the session state, which production
	// keeps current from the attention store with the session-state watcher.
	// Seed it directly so the fixture's session id stays load-bearing.
	sessionState := factory.CreateSessionState()
	sessionState.Replace(heartbeat.Listing{
		Live:    []heartbeat.Session{{ID: liveSessionID}},
		SeenIDs: []string{liveSessionID},
	})
	sessionSnapshot := factory.CreateSessionSnapshot(sessionState, stubWrapperClient{})
	Expect(sessionSnapshot.RefreshOnce(context.Background())).To(Succeed())

	return factory.CreateAPIHandler(
		loader, configPath, stubWrapperClient{}, paneResolver,
		launchregistry.NewRegistry(), sessionlock.NewRegistry(), readiness,
		websocket.NewConnectionManager(websocket.NewMetrics()),
		events.NewHub(),
		sessionSnapshot, startWriteQueue(), source, nil, nil,
		fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html></html>")}},
	)
}

// listKeys returns the key set of every element in a JSON array body.
func listKeys(body string) []string {
	var elements []map[string]any
	Expect(json.Unmarshal([]byte(body), &elements)).To(Succeed())
	Expect(elements).NotTo(BeEmpty())
	keys := make([]string, 0)
	for _, element := range elements {
		for key := range element {
			keys = append(keys, key)
		}
	}
	return keys
}

// listElements decodes a JSON array body into its element maps.
func listElements(body string) []map[string]any {
	var elements []map[string]any
	Expect(json.Unmarshal([]byte(body), &elements)).To(Succeed())
	return elements
}

var _ = Describe("Lazy pane resolution", func() {
	It("resolves panes in one batch on a list read and none on a jump", func() {
		loader, configPath, homeDir, vaultDir := paneFixture()
		recorder := &recordingPaneResolver{
			panes: map[string]string{liveSessionID: "7"},
		}
		source := sourceFromVault(vaultDir, "personal", "24 Tasks", "23 Goals", "23 Topics")
		handler := paneHandler(loader, configPath, homeDir, recorder, source)

		listRecorder := httptest.NewRecorder()
		handler.ServeHTTP(
			listRecorder,
			httptest.NewRequest(http.MethodGet, "/api/tasks?vault=personal", nil),
		)
		Expect(listRecorder.Code).To(Equal(http.StatusOK))
		// Fixture guard: the task must classify live, otherwise the board would
		// never resolve a pane at all.
		Expect(listRecorder.Body.String()).To(ContainSubstring(`"session_state":"live"`))
		// The list read makes at most one batch call and never a single-session
		// resolve: one shell-out per build, not one per session.
		Expect(recorder.allCalls).To(HaveLen(1))
		Expect(recorder.allCalls[0]).To(Equal([]string{liveSessionID}))
		Expect(recorder.resolveCalls).To(BeEmpty())

		// A jump is addressed by session id and goes through the wrapper jumper,
		// not the board's pane resolver. The stub wrapper answers activated:false,
		// so the jumper reports a failure and the handler maps it to 502 — the
		// old pane-id path would have answered 409 "no pane resolves". Asserting
		// the 502 is what proves the wrapper jumper is the code that ran.
		jumpRecorder := httptest.NewRecorder()
		handler.ServeHTTP(
			jumpRecorder,
			httptest.NewRequest(
				http.MethodPost, "/api/tasks/LiveTask/jump?vault=personal", nil,
			),
		)
		Expect(jumpRecorder.Code).To(Equal(http.StatusBadGateway))
		Expect(recorder.resolveCalls).To(BeEmpty())
	})

	It("carries jump_pane on a live task only when a pane resolves", func() {
		loader, configPath, homeDir, vaultDir := paneFixture()
		source := sourceFromVault(vaultDir, "personal", "24 Tasks", "23 Goals", "23 Topics")

		withPane := &recordingPaneResolver{
			panes: map[string]string{liveSessionID: "7"},
		}
		handler := paneHandler(loader, configPath, homeDir, withPane, source)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(
			recorder,
			httptest.NewRequest(http.MethodGet, "/api/tasks?vault=personal", nil),
		)
		Expect(recorder.Code).To(Equal(http.StatusOK))
		elements := listElements(recorder.Body.String())
		Expect(elements).To(HaveLen(1))
		Expect(elements[0]).To(HaveKeyWithValue("jump_pane", "7"))
		// The wrapper runs no session here, so the live one is in a terminal.
		Expect(elements[0]).To(HaveKeyWithValue("session_type", "interactive"))

		withoutPane := &recordingPaneResolver{panes: map[string]string{}}
		handler = paneHandler(loader, configPath, homeDir, withoutPane, source)
		recorder = httptest.NewRecorder()
		handler.ServeHTTP(
			recorder,
			httptest.NewRequest(http.MethodGet, "/api/tasks?vault=personal", nil),
		)
		Expect(recorder.Code).To(Equal(http.StatusOK))
		elements = listElements(recorder.Body.String())
		Expect(elements).To(HaveLen(1))
		// The key is always emitted; a live card with no pane carries null.
		Expect(elements[0]).To(HaveKey("jump_pane"))
		Expect(elements[0]["jump_pane"]).To(BeNil())
	})

	It("emits jump_pane null in a goal list response without a pane resolver", func() {
		loader, configPath, vaultDir := apiFixture()
		handler := newTestAPIHandler(
			loader, configPath,
			sourceFromVault(vaultDir, "personal", "24 Tasks", "23 Goals", "23 Topics"),
		)

		target := "/api/goals?vault=personal"
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		Expect(recorder.Code).To(Equal(http.StatusOK), "%s", target)

		elements := listElements(recorder.Body.String())
		Expect(elements).NotTo(BeEmpty(), "%s", target)
		// The key is always emitted on a goal, on the same terms as a task: with
		// no pane resolver wired it is null, which is the feature-inert config.
		for _, element := range elements {
			Expect(element).To(HaveKey("jump_pane"), "%s", target)
			Expect(element["jump_pane"]).To(BeNil(), "%s", target)
		}
	})
})
