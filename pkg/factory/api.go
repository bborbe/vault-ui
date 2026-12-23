// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/bborbe/errors"
	libhttp "github.com/bborbe/http"
	"github.com/bborbe/run"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/golang/glog"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/activity"
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/flaggedstate"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/mutations"
	"github.com/bborbe/vault-ui/pkg/openable"
	"github.com/bborbe/vault-ui/pkg/pageview"
	"github.com/bborbe/vault-ui/pkg/queue"
	"github.com/bborbe/vault-ui/pkg/reconcile"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/standdown"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
	"github.com/bborbe/vault-ui/pkg/websocket"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// defaultAPIListen is the production API listen address.
const defaultAPIListen = ":8000"

// vaultProvider resolves the board's vaults from vault-cli's config, merged
// with vault-ui's own config.yaml. It never caches: a vault added to vault-cli
// is visible on the next request.
type vaultProvider struct {
	loader     config.Loader
	configPath string
}

func (p *vaultProvider) Vaults(ctx context.Context) ([]board.Vault, error) {
	cfg, err := vaultconfig.Load(ctx, p.loader, p.configPath)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "load vault config")
	}
	vaults := make([]board.Vault, 0, len(cfg.Vaults))
	for _, vault := range cfg.Vaults {
		vaults = append(vaults, board.Vault{
			Name:         vault.Name,
			VaultName:    vault.VaultName,
			Path:         vault.Path,
			TasksFolder:  vault.TasksFolder,
			GoalsFolder:  vault.GoalsFolder,
			TopicsFolder: vault.TopicsFolder,
			ClaudeScript: vault.ClaudeScript,
		})
	}
	return vaults, nil
}

// opsProvider builds the vault-cli read operations for a vault. List reads are
// served from the local vault-api — the single page parser.
type opsProvider struct {
	source *vaultapi.Source
}

func (p opsProvider) List(vault board.Vault) ops.ListOperation {
	return vaultapi.NewListOperation(
		p.source,
		vault.VaultName,
		vault.TasksFolder,
		vault.GoalsFolder,
		vault.TopicsFolder,
	)
}

// CreateWrapperClient returns the claude-wrapper client every session-state
// reader shares. The base URL comes from CLAUDE_WRAPPER_URL, defaulting to
// wrapperapi.DefaultBaseURL.
func CreateWrapperClient() wrapperapi.Client {
	return wrapperapi.NewClient(wrapperapi.ConfigFromEnv(), nil)
}

// CreateRowStateCache returns the board's row-state cache over the wrapper
// client. onPublish is called when a refresh changes the cached answer set; its
// Run must run in main's run group.
func CreateRowStateCache(client wrapperapi.Client, onPublish func()) *board.RowStateCache {
	return board.NewRowStateCache(client, onPublish)
}

// CreateHolds returns the claude-wrapper hold-reason store the board badges
// held flagged cards from. The base URL comes from CLAUDE_WRAPPER_URL,
// defaulting to openable.DefaultBaseURL (http://localhost:18090). A change in
// the held set pushes a source_changed frame so an open board re-reads. Its Run
// must run in main's run group; a wrapper that is down yields no holds, never
// an error.
func CreateHolds(manager websocket.ConnectionManager) openable.Holds {
	return openable.NewHolds(openable.HoldsParams{
		Client:  openable.NewClient(os.Getenv("CLAUDE_WRAPPER_URL"), nil),
		Clock:   libtime.NewCurrentDateTime(),
		Changed: func() { manager.Broadcast(websocket.SourceChangedFrame()) },
	})
}

// CreateFlaggedStates returns the claude-wrapper flagged-state store the board
// reads each flagged card's verdict from. The base URL comes from
// CLAUDE_WRAPPER_URL, defaulting to flaggedstate.DefaultBaseURL
// (http://localhost:18090). Interval stays zero so the store uses
// flaggedstate.DefaultInterval, the same period as openable's read. A change in
// the state set pushes a source_changed frame so an open board re-reads. Its Run
// must run in main's run group; a wrapper that is down yields no states, never
// an error.
func CreateFlaggedStates(manager websocket.ConnectionManager) flaggedstate.States {
	return flaggedstate.NewStates(flaggedstate.StatesParams{
		Client:  flaggedstate.NewClient(os.Getenv("CLAUDE_WRAPPER_URL"), nil),
		Changed: func() { manager.Broadcast(websocket.SourceChangedFrame()) },
	})
}

// CreateVaultUIConfigPath resolves vault-ui's config.yaml path, XDG-first.
func CreateVaultUIConfigPath(homeDir string) string {
	xdg := filepath.Join(homeDir, ".config", "vault-ui", "config.yaml")
	legacy := filepath.Join(homeDir, "config.yaml")
	return vaultconfig.ResolveDefaultConfigPath(xdg, legacy)
}

// CreateAPIListen returns the API listen address from VAULT_UI_LISTEN,
// defaulting to :8000.
func CreateAPIListen() string {
	if listen := os.Getenv("VAULT_UI_LISTEN"); listen != "" {
		return listen
	}
	return defaultAPIListen
}

// defaultAdminListen is the canonical bborbe admin port. It stays the default
// the production service uses; VAULT_UI_ADMIN_LISTEN overrides it so the e2e
// suite can bind its own port and never disturb the live board.
const defaultAdminListen = ":9090"

// CreateAdminListen returns the admin listen address from
// VAULT_UI_ADMIN_LISTEN, defaulting to :9090.
func CreateAdminListen() string {
	if listen := os.Getenv("VAULT_UI_ADMIN_LISTEN"); listen != "" {
		return listen
	}
	return defaultAdminListen
}

// CreateStaticFS names the seam where the frontend tree enters the server. The
// caller passes the embedded build (rooted at the dist directory) so the
// served page and the shipped assets are always the same bytes.
func CreateStaticFS(dist fs.FS) fs.FS {
	return dist
}

// CreateAPIHandler builds the :8000 API router. locks is the process-wide
// per-(vault, item) session-lock registry; it is passed in rather than created
// here so every session-scoped write shares the same critical section. holds
// supplies each flagged card's hold reason and flaggedStates its wrapper
// verdict; both are nil-safe (a nil lookup leaves the field null).
func CreateAPIHandler(
	loader config.Loader,
	configPath string,
	client wrapperapi.Client,
	launches launchregistry.Registry,
	locks sessionlock.Registry,
	readiness vaultui.Readiness,
	manager websocket.ConnectionManager,
	hub *events.Hub,
	writeQueue queue.Queue,
	vaultSource *vaultapi.Source,
	holds openable.Lookup,
	flaggedStates flaggedstate.Lookup,
	rowStates *board.RowStateCache,
	dist fs.FS,
) http.Handler {
	// The startup serving proof: the board reads from this origin. Required by
	// DoD2, so it is logged at Info (visible in the launchd StandardErrorPath),
	// not V(2).
	glog.Infof("board reads tasks from vault-api at %s", vaultSource.BaseURL())
	vaults := &vaultProvider{loader: loader, configPath: configPath}
	service := board.New(board.Deps{
		Vaults: vaults,
		Ops:    opsProvider{source: vaultSource},
		Launch: launches,
		Clock:  libtime.NewCurrentDateTime(),
		Index:  vaultSource,
		// Transcript mtimes for the activity date come from claude-wrapper's
		// batched activity endpoint.
		TranscriptProbe: activity.LazyGetter(activity.NewWrapperBatchProbe(client)),
		// claude-wrapper is the single source of each card's session state,
		// session type and pane; the board reads the cache's last batch answer.
		RowStates: rowStates,
		Source:    vaultSource,
		// Left nil, every card reads not stopped and every test still passes —
		// this line is what makes a stopped-but-live card show after a reload.
		StandDown:     standdown.NewOrder(),
		Holds:         holds,
		FlaggedStates: flaggedStates,
		// A warm read no longer blocks on its rebuild, so a background rebuild
		// that publishes new rows must wake the open board itself. It goes
		// through the same broadcast as the vault-api source-change callback, so
		// the publish reaches the SSE stream as a `board` event and the client
		// re-reads the rows the rebuild just published.
		OnPublish: CreateSourceChangeBroadcaster(manager),
	})
	// rowStates is nil in tests; a typed nil in these interfaces would panic on
	// the first method call, so the poller and refresher stay nil interfaces.
	var rowStatePoller handler.RowStatePoller
	var rowStateRefresher mutations.RowStateRefresher
	if rowStates != nil {
		rowStatePoller = rowStates
		rowStateRefresher = rowStates
	}
	mutationsService := CreateMutationService(
		loader, configPath, launches, locks, client,
		CreateMutationPublisher(manager, hub), writeQueue,
		vaultSource, vaultSource,
		vaultSource,
		rowStateRefresher,
	)
	pages := pageview.NewServiceWithHolds(vaults, vaultSource.Client(), holds)
	return handler.CreateHTTPRouter(
		service, mutationsService, CreateStaticFS(dist), hub, pages,
		reconcile.NewClient(os.Getenv("CLAUDE_WRAPPER_URL"), nil),
		rowStatePoller,
	)
}

// CreateNotifyingManager wraps the websocket manager so every broadcast also
// wakes the SSE hub. Broadcast is the single choke point both change paths
// already go through — the vault-api source-change callback and the mutation
// publisher — so the stream fires on exactly the events the WebSocket does,
// without touching the manager interface or its generated mocks.
func CreateNotifyingManager(
	manager websocket.ConnectionManager,
	hub *events.Hub,
) websocket.ConnectionManager {
	return &notifyingManager{ConnectionManager: manager, hub: hub}
}

type notifyingManager struct {
	websocket.ConnectionManager
	hub *events.Hub
}

// Broadcast fans the frame out to the websocket clients and wakes the SSE
// subscribers.
func (n *notifyingManager) Broadcast(payload []byte) {
	n.ConnectionManager.Broadcast(payload)
	n.hub.Notify()
}

// CreateEventStream returns the vault-api row-stream consumer. It applies each
// pushed row to the source cache and forwards it to the SSE hub as a typed
// row_changed event. Its Run must run in main's run group.
func CreateEventStream(source *vaultapi.Source, hub *events.Hub) *vaultapi.EventStream {
	return vaultapi.NewEventStream(source, func(name string, data []byte) {
		hub.Publish(events.Event{Name: name, Data: data})
	}, vaultapi.ConfigFromEnv())
}

// CreateMutationPublisher returns the publisher the mutation service announces
// write outcomes through. Updates go through the websocket publisher, whose
// Broadcast wakes the SSE stream via the notifying manager. A refused write
// additionally goes out as a typed write_failed event on the SSE stream: it
// leaves the file unchanged, so a wake-up alone would never tell the board to
// drop the value it rendered from the 202.
func CreateMutationPublisher(
	manager websocket.ConnectionManager,
	hub *events.Hub,
) mutations.EventPublisher {
	return &streamingMutationPublisher{
		MutationPublisher: websocket.NewMutationPublisher(manager),
		hub:               hub,
	}
}

type streamingMutationPublisher struct {
	websocket.MutationPublisher
	hub *events.Hub
}

// PublishWriteFailed broadcasts the write_failed frame and sends the same
// payload to the SSE subscribers as a write_failed event.
func (p *streamingMutationPublisher) PublishWriteFailed(
	ctx context.Context, vault, itemKind, itemID, reason string,
) {
	p.MutationPublisher.PublishWriteFailed(ctx, vault, itemKind, itemID, reason)
	p.hub.Publish(events.Event{
		Name: events.WriteFailedEvent,
		Data: websocket.WriteFailedFrame(vault, itemKind, itemID, reason),
	})
}

// CreateWriteQueue returns the process-wide per-vault write queue. Its
// Consume must run in main's run group.
func CreateWriteQueue() queue.Queue {
	return queue.NewQueue()
}

// CreateConnectionManager returns the bounded, non-blocking WebSocket
// connection manager shared by the /ws handler, the watcher, and the mutation
// publisher.
func CreateConnectionManager() websocket.ConnectionManager {
	return websocket.NewConnectionManager(websocket.NewMetrics())
}

// CreateSourceChangeBroadcaster returns the callback the vault-api Source runs
// after a poll observes changed content. vault-api has no push signal, so this
// broadcast is what refreshes an open board — the job the deleted page-index
// watcher used to do.
func CreateSourceChangeBroadcaster(manager websocket.ConnectionManager) func() {
	return func() { manager.Broadcast(websocket.SourceChangedFrame()) }
}

// CreateAPIServer returns a run.Func serving the API router on listen.
func CreateAPIServer(listen string, apiHandler http.Handler) run.Func {
	return func(ctx context.Context) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()

		glog.V(2).Infof("starting api server listen on %s", listen)
		return libhttp.NewServer(listen, apiHandler).Run(ctx)
	}
}
