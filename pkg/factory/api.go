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
	"time"

	"github.com/bborbe/errors"
	libhttp "github.com/bborbe/http"
	"github.com/bborbe/run"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/bborbe/vault-cli/pkg/storage"
	"github.com/golang/glog"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/flaggedstate"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/heartbeat"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/mutations"
	"github.com/bborbe/vault-ui/pkg/openable"
	"github.com/bborbe/vault-ui/pkg/pageview"
	"github.com/bborbe/vault-ui/pkg/pane"
	"github.com/bborbe/vault-ui/pkg/queue"
	"github.com/bborbe/vault-ui/pkg/session"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/sessionsnapshot"
	"github.com/bborbe/vault-ui/pkg/sessionstate"
	"github.com/bborbe/vault-ui/pkg/standdown"
	"github.com/bborbe/vault-ui/pkg/stop"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
	"github.com/bborbe/vault-ui/pkg/websocket"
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
			Name:              vault.Name,
			VaultName:         vault.VaultName,
			Path:              vault.Path,
			TasksFolder:       vault.TasksFolder,
			GoalsFolder:       vault.GoalsFolder,
			TopicsFolder:      vault.TopicsFolder,
			ClaudeScript:      vault.ClaudeScript,
			SessionProjectDir: vault.SessionProjectDir,
		})
	}
	return vaults, nil
}

// opsProvider builds the vault-cli read operations for a vault. List reads are
// served from the local vault-api — the single page parser; TopicShow stays on
// disk until the topic detail path moves to vault-api too.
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

func (opsProvider) TopicShow(vault board.Vault) ops.EntityShowOperation {
	return ops.NewTopicShowOperation(storage.NewTopicStorage(vault.StorageConfig()))
}

// CreatePaneResolver returns the Go pane resolver: the session registry under
// homeDir matched against the WezTerm pane titles.
//
// The registry is read here for the session NAME — the bridge from a session id
// to the WezTerm pane title it runs under — never to decide liveness. That
// decision is the board's, and it reads the attention store (CreateHeartbeatStore).
// The store carries no session name, so this site keeps the registry directory.
func CreatePaneResolver(homeDir string) pane.Resolver {
	return pane.NewResolver(pane.ResolverParams{
		HomeDir:     homeDir,
		BundleDir:   pane.DefaultWeztermBundleDir,
		RegistryDir: filepath.Join(homeDir, ".claude", "sessions"),
		Timeout:     pane.DefaultResolveTimeout,
	})
}

// CreateHeartbeatStore returns the attention-controller session-heartbeat store
// the board's liveness reads come from. The base URL comes from
// ATTENTION_STORE_URL, defaulting to heartbeat.DefaultBaseURL.
func CreateHeartbeatStore() heartbeat.Store {
	return heartbeat.NewStore(os.Getenv("ATTENTION_STORE_URL"), nil)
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
// here so the cleanup sweep's re-bind write joins the API's own critical
// section. holds supplies each flagged card's hold reason and flaggedStates its
// wrapper verdict; both are nil-safe (a nil lookup leaves the field null).
func CreateAPIHandler(
	loader config.Loader,
	configPath string,
	paneResolver pane.Resolver,
	launches launchregistry.Registry,
	locks sessionlock.Registry,
	homeDir string,
	readiness vaultui.Readiness,
	manager websocket.ConnectionManager,
	hub *events.Hub,
	sessionSnapshot sessionsnapshot.Snapshot,
	writeQueue queue.Queue,
	vaultSource *vaultapi.Source,
	holds openable.Lookup,
	flaggedStates flaggedstate.Lookup,
	dist fs.FS,
) http.Handler {
	// The startup serving proof: the board reads from this origin. Required by
	// DoD2, so it is logged at Info (visible in the launchd StandardErrorPath),
	// not V(2).
	glog.Infof("board reads tasks from vault-api at %s", vaultSource.BaseURL())
	vaults := &vaultProvider{loader: loader, configPath: configPath}
	service := board.New(board.Deps{
		Vaults:   vaults,
		Ops:      opsProvider{source: vaultSource},
		Launch:   launches,
		Clock:    libtime.NewCurrentDateTime(),
		Signals:  sessionSnapshot,
		Sessions: sessionSnapshot,
		Index:    vaultSource,
		// The pane resolver is wired here, not just into the mutation service: the
		// board uses it to stamp each live card's jump_pane. Left nil, the field is
		// always null, the frontend renders no jump control on any card, and every
		// test still passes — so this line is what makes the feature real.
		Panes:  paneResolver,
		Source: vaultSource,
		// Left nil, every card reads not stopped and every test still passes —
		// this line is what makes a stopped-but-live card show after a reload.
		StandDown:     standdown.NewOrder(),
		HomeDir:       homeDir,
		Holds:         holds,
		FlaggedStates: flaggedStates,
		// A warm read no longer blocks on its rebuild, so a background rebuild
		// that publishes new rows must wake the open board itself. It goes
		// through the same broadcast as the vault-api source-change callback, so
		// the publish reaches the SSE stream as a `board` event and the client
		// re-reads the rows the rebuild just published.
		OnPublish: CreateSourceChangeBroadcaster(manager),
	})
	mutationsService := CreateMutationService(
		loader, configPath, launches, locks, homeDir,
		paneResolver, CreateMutationPublisher(manager, hub), writeQueue,
		vaultSource, vaultSource,
	)
	pages := pageview.NewServiceWithHolds(vaults, vaultSource.Client(), holds)
	return handler.CreateHTTPRouter(
		service, mutationsService, CreateStaticFS(dist), hub, pages,
		stop.NewClient(os.Getenv("CLAUDE_WRAPPER_URL"), nil),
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

// CreateSessionState returns the process-wide live-session state the board reads.
func CreateSessionState() sessionstate.State {
	return sessionstate.NewState()
}

// CreateSessionSnapshot returns the process-wide session snapshot the board
// reads session-derived fields from. Its Run must run in main's run group.
func CreateSessionSnapshot(state sessionstate.State) sessionsnapshot.Snapshot {
	return sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
		Registry: func(ctx context.Context) (heartbeat.Listing, bool) {
			return heartbeat.Listing{
				Live:    state.Sessions(ctx),
				SeenIDs: state.SeenIDs(ctx),
			}, state.LiveIDsKnown()
		},
		Scanner: session.NewPSScanner("-axww", "-o", "args="),
		// Probe is deliberately left nil. A nil probe selects the snapshot's own
		// per-epoch listing of the projects root, which is the whole point: the
		// board's per-session resolution used to run a filepath.Glob that
		// re-read that root, and every directory under it, once per session —
		// measured at 81 % of the process's CPU. Injecting
		// activity.TranscriptMtime here silently restores exactly that cost,
		// because a non-nil probe takes precedence over the index.
		Clock:  libtime.NewCurrentDateTime(),
		Waiter: libtime.NewWaiterDuration(),
	})
}

// CreateSessionStateWatcher returns a run.Func that keeps state current from the
// attention store and pushes a board refresh whenever the live set — or its
// authoritative flag — changes. The initial read pushes nothing: only a later
// change is worth a frame.
//
// interval is the poll period between two reads; a non-positive value falls back
// to sessionstate.DefaultRescanInterval. It is a parameter so a test can drive
// the poll without waiting a minute.
//
// snapshot is the session snapshot the board classifies from. A change syncs
// the store listing into it before the frame is pushed: the frame makes the
// browser re-read, and a read served from a snapshot that still predates the
// change renders a just-resumed session as quiet (`▶ Resume`) — with no later
// frame to correct it once the snapshot's own timer catches up.
func CreateSessionStateWatcher(
	loader config.Loader,
	manager websocket.ConnectionManager,
	state sessionstate.State,
	snapshot sessionsnapshot.Snapshot,
	store heartbeat.Store,
	interval time.Duration,
) run.Func {
	return func(ctx context.Context) error {
		vaults, err := loader.GetAllVaults(ctx)
		if err != nil {
			return errors.Wrap(ctx, err, "load vaults for session state watcher")
		}
		names := sessionStateVaultNames(vaults)
		glog.V(2).Infof("starting session state watcher for %d vaults", len(names))
		broadcast := sessionRefreshBroadcaster(manager, names)
		return sessionstate.NewWatcher(sessionstate.WatchParams{
			State: state,
			Read:  store.LiveSessions,
			Changed: func() {
				snapshot.SyncRegistry(ctx)
				broadcast()
			},
			Interval: interval,
		}).Run(ctx)
	}
}

// sessionStateVaultNames collects the names of the vaults a refresh frame is
// addressed to.
func sessionStateVaultNames(vaults []*config.Vault) []string {
	names := make([]string, 0, len(vaults))
	for _, vault := range vaults {
		names = append(names, vault.Name)
	}
	return names
}

// sessionRefreshBroadcaster returns the callback the session-state watcher runs
// when the live set changes. It pushes one frame per configured vault per
// entity kind: the frontend dispatches a frame by item_kind and ignores the
// other kind, so a task-only frame would never refresh a browser sitting on the
// goals view.
func sessionRefreshBroadcaster(
	manager websocket.ConnectionManager,
	names []string,
) func() {
	return func() {
		for _, name := range names {
			manager.Broadcast(websocket.WatcherFrame(ops.WatchEvent{
				Event: "modified", Vault: name, Type: "task",
			}))
			manager.Broadcast(websocket.WatcherFrame(ops.WatchEvent{
				Event: "modified", Vault: name, Type: "goal",
			}))
		}
	}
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
