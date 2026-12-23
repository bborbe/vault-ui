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
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/factory"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/websocket"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// liveSessionID is the session id the fixture task carries.
const liveSessionID = "11111111-1111-1111-1111-111111111111"

// rowStateWrapperClient is the stub wrapper client with a configurable per-row
// answer, keyed by kind+"/"+name.
type rowStateWrapperClient struct {
	stubWrapperClient
	states map[string]wrapperapi.RowState
}

func (c rowStateWrapperClient) RowState(
	_ context.Context, _, kind, name string,
) (wrapperapi.RowState, error) {
	if state, ok := c.states[kind+"/"+name]; ok {
		return state, nil
	}
	return wrapperapi.RowState{}, nil
}

func (c rowStateWrapperClient) RowStates(
	_ context.Context, rows []wrapperapi.RowStateQuery,
) ([]wrapperapi.RowState, error) {
	answers := make([]wrapperapi.RowState, len(rows))
	for i, row := range rows {
		if state, ok := c.states[row.Kind+"/"+row.Name]; ok {
			answers[i] = state
		} else {
			answers[i] = wrapperapi.RowState{
				Vault: row.Vault, Kind: row.Kind, Name: row.Name,
			}
		}
	}
	return answers, nil
}

// paneFixture builds a vault holding one task, so the board can render its
// wrapper-answered session state.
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
// session snapshot, with the given wrapper client answering row-state reads.
func paneHandler(
	loader config.Loader,
	configPath string,
	client wrapperapi.Client,
	source *vaultapi.Source,
) http.Handler {
	readiness := vaultui.NewReadiness()
	readiness.SetReady()

	cache := factory.CreateRowStateCache(client, nil)
	cache.Observe(context.Background(), "Personal", "task", []board.RowStateKey{{
		Vault: "Personal", Kind: "task", Name: "LiveTask",
	}})
	_ = cache.Update(context.Background())

	return factory.CreateAPIHandler(
		loader, configPath, client,
		launchregistry.NewRegistry(), sessionlock.NewRegistry(), readiness,
		websocket.NewConnectionManager(websocket.NewMetrics()),
		events.NewHub(),
		startWriteQueue(), source, nil, nil, cache,
		fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html></html>")}},
	)
}

// listElements decodes a JSON array body into its element maps.
func listElements(body string) []map[string]any {
	var elements []map[string]any
	Expect(json.Unmarshal([]byte(body), &elements)).To(Succeed())
	return elements
}

var _ = Describe("Row-state rendering", func() {
	It("renders the wrapper's state, session_type and pane verbatim", func() {
		loader, configPath, _, vaultDir := paneFixture()
		client := rowStateWrapperClient{states: map[string]wrapperapi.RowState{
			"task/LiveTask": {
				Vault:       "personal",
				Kind:        "task",
				Name:        "LiveTask",
				SessionID:   liveSessionID,
				State:       "live",
				SessionType: "interactive",
				Pane:        "7",
			},
		}}
		source := sourceFromVault(vaultDir, "personal", "24 Tasks", "23 Goals", "23 Topics")
		handler := paneHandler(loader, configPath, client, source)

		recorder := httptest.NewRecorder()
		handler.ServeHTTP(
			recorder,
			httptest.NewRequest(http.MethodGet, "/api/tasks?vault=personal", nil),
		)
		Expect(recorder.Code).To(Equal(http.StatusOK))
		elements := listElements(recorder.Body.String())
		Expect(elements).To(HaveLen(1))
		Expect(elements[0]).To(HaveKeyWithValue("session_state", "live"))
		Expect(elements[0]).To(HaveKeyWithValue("session_type", "interactive"))
		Expect(elements[0]).To(HaveKeyWithValue("jump_pane", "7"))

		// A jump is addressed by session id and goes through the wrapper jumper.
		// The stub answers activated:false, so the jumper reports a failure and
		// the handler maps it to 502.
		jumpRecorder := httptest.NewRecorder()
		handler.ServeHTTP(
			jumpRecorder,
			httptest.NewRequest(
				http.MethodPost, "/api/tasks/LiveTask/jump?vault=personal", nil,
			),
		)
		Expect(jumpRecorder.Code).To(Equal(http.StatusBadGateway))
	})

	It("leaves jump_pane null when the wrapper reports no pane", func() {
		loader, configPath, _, vaultDir := paneFixture()
		client := rowStateWrapperClient{states: map[string]wrapperapi.RowState{
			"task/LiveTask": {
				State:       "live",
				SessionType: "headless",
			},
		}}
		source := sourceFromVault(vaultDir, "personal", "24 Tasks", "23 Goals", "23 Topics")
		handler := paneHandler(loader, configPath, client, source)

		recorder := httptest.NewRecorder()
		handler.ServeHTTP(
			recorder,
			httptest.NewRequest(http.MethodGet, "/api/tasks?vault=personal", nil),
		)
		Expect(recorder.Code).To(Equal(http.StatusOK))
		elements := listElements(recorder.Body.String())
		Expect(elements).To(HaveLen(1))
		Expect(elements[0]).To(HaveKeyWithValue("session_state", "live"))
		Expect(elements[0]).To(HaveKeyWithValue("session_type", "headless"))
		Expect(elements[0]).To(HaveKey("jump_pane"))
		Expect(elements[0]["jump_pane"]).To(BeNil())
	})

	It("emits jump_pane null in a goal list response for a row with no session", func() {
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
		for _, element := range elements {
			Expect(element).To(HaveKey("jump_pane"), "%s", target)
			Expect(element["jump_pane"]).To(BeNil(), "%s", target)
		}
	})
})
