// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"

	"github.com/bborbe/errors"
	"github.com/bborbe/run"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/storage"
	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/factory"
	"github.com/bborbe/vault-ui/pkg/fdlimit"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/managerresolver"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/sessionstate"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// The admin port defaults to :9090 and is overridable through
// VAULT_UI_ADMIN_LISTEN (see factory.CreateAdminListen), which is what lets
// `make e2e` bind its own port instead of stopping the live board.

// version is stamped at build time with
// -ldflags "-X main.version=$(VERSION)". It stays "devel" for an unstamped
// build, so a local build can never be mistaken for a released one.
var version = "devel"

func main() {
	if versionRequested(os.Args[1:]) {
		fmt.Println(version)
		return
	}
	defer glog.Flush()
	ctx := run.ContextWithSig(context.Background())
	if err := execute(ctx); err != nil {
		glog.Errorf("vault-ui failed: %v", err)
		glog.Flush()
		os.Exit(1)
	}
}

// versionRequested reports whether the invocation asks for the version. It is
// answered before execute() so the flag never creates a listener: the live
// board holds :9090, and a version probe must not fail on a bind.
func versionRequested(args []string) bool {
	for _, arg := range args {
		if arg == "--version" || arg == "-version" {
			return true
		}
	}
	return false
}

func execute(ctx context.Context) error {
	readiness := factory.CreateReadiness()
	loader := factory.CreateConfigLoader("")

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return errors.Wrap(ctx, err, "resolve home dir")
	}
	configPath := factory.CreateVaultUIConfigPath(homeDir)

	paneResolver := factory.CreatePaneResolver(homeDir)
	launches := launchregistry.NewRegistry()
	// One session-lock registry for the process: the API's set_task_session and
	// the cleanup sweep's re-bind write must share it to share the critical
	// section.
	locks := sessionlock.NewRegistry()
	hub := events.NewHub()
	// The SSE hub must see every broadcast, so the manager is wrapped before it
	// is handed to anything that publishes.
	manager := factory.CreateNotifyingManager(factory.CreateConnectionManager(), hub)
	sessionState := factory.CreateSessionState()
	sessionSnapshot := factory.CreateSessionSnapshot(sessionState)
	heartbeatStore := factory.CreateHeartbeatStore()
	writeQueue := factory.CreateWriteQueue()
	vaultSource := vaultapi.NewSource(
		vaultapi.New(vaultapi.ConfigFromEnv()), libtime.NewCurrentDateTime(),
	)
	// The EventStream performs the initial load and publishes the board wake-up
	// on resync, so the source has no onChange callback: wiring one here would
	// emit a second `board` per resync.
	eventStream := factory.CreateEventStream(vaultSource, hub)
	holds := factory.CreateHolds(manager)
	flaggedStates := factory.CreateFlaggedStates(manager)
	// The embedded React build is the served page; `make build` refreshes it
	// before the binary is linked, so the bytes are always the current build.
	dist, err := fs.Sub(frontendDist, "frontend/dist")
	if err != nil {
		return errors.Wrap(ctx, err, "root frontend dist")
	}
	// The manager gate is resolved once at startup, so a board approval obeys
	// the same require_manager_on_approve config the CLI does. A config change
	// takes effect on restart.
	managerResolver := managerresolver.New(loader).For(ctx)
	apiHandler := factory.CreateAPIHandler(
		loader, configPath, paneResolver, launches, locks, homeDir, readiness, manager,
		hub, sessionSnapshot, writeQueue, vaultSource, holds, flaggedStates, dist,
		managerResolver,
	)

	// One page index for the process: the cleanup sweep's task, goal and topic
	// lists are served from it, so a warm pass opens no vault file. It is built
	// here, not in CreateOpSet, which runs per vault per pass and per mutation.
	pageIndexMetrics := factory.NewPageIndexMetrics()
	pageIndex := factory.CreatePageIndex(
		storage.NewPageStorage(storage.DefaultConfig()),
		libtime.NewCurrentDateTime(),
		libtime.NewWaiterDuration(),
		pageIndexMetrics,
	)

	limit, err := fdlimit.Raise(ctx)
	switch {
	case err == nil:
		// V(2) matches the sibling startup announcements in CreateWatcher and
		// CreateAPIServer.
		glog.V(2).Infof("file descriptor limit raised to %d", limit)
	case limit == fdlimit.UnknownLimit:
		// Nothing was applied and the current limit could not be read, so
		// naming a limit here would be a guess.
		glog.Warningf(
			"raise file descriptor limit failed: %v; vault watching may be incomplete",
			err,
		)
	default:
		glog.Warningf(
			"raise file descriptor limit failed: %v; applied limit %d, vault watching may be incomplete",
			err, limit,
		)
	}

	if err := run.CancelOnFirstErrorWait(ctx,
		factory.CreateVaultDiscovery(loader, readiness),
		eventStream.Run,
		factory.CreateSessionStateWatcher(
			loader, manager, sessionState, heartbeatStore, sessionstate.DefaultRescanInterval,
		),
		sessionSnapshot.Run,
		holds.Run,
		flaggedStates.Run,
		pageIndex.Rescan,
		factory.CreateCleanupSweep(
			loader, configPath, launches, locks, homeDir,
			pageIndex, pageIndexMetrics.FileReads,
		),
		writeQueue.Consume,
		factory.CreateHTTPServer(factory.CreateAdminListen(), readiness),
		factory.CreateAPIServer(factory.CreateAPIListen(), apiHandler),
	); err != nil {
		return errors.Wrap(ctx, err, "run failed")
	}
	return nil
}
