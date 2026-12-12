// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"net/http"
	"time"

	libhttp "github.com/bborbe/http"
	"github.com/bborbe/log"
	"github.com/bborbe/run"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/bborbe/vault-cli/pkg/storage"
	"github.com/golang/glog"
	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/dailynote"
	"github.com/bborbe/vault-ui/pkg/entitywrite"
	"github.com/bborbe/vault-ui/pkg/fieldwrite"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultapiread"
)

// CreateReadiness returns the service readiness gate, which starts not-ready.
func CreateReadiness() vaultui.Readiness {
	return vaultui.NewReadiness()
}

// CreateHealthzHandler returns the canonical liveness handler.
func CreateHealthzHandler() http.Handler {
	return handler.NewHealthzHandler()
}

// CreateReadinessHandler returns the readiness handler backed by readiness.
func CreateReadinessHandler(readiness vaultui.Readiness) http.Handler {
	return handler.NewReadinessHandler(readiness)
}

// CreateConfigLoader returns a vault-cli config loader. An empty configPath
// makes the loader use vault-cli's default config location.
func CreateConfigLoader(configPath string) config.Loader {
	return config.NewLoader(configPath)
}

// CreateOpSet builds the full vault-cli op set for a single vault. The
// injectable dependencies are parameters so callers and tests can substitute
// fakes for the session-spawning and publishing behaviour.
func CreateOpSet(
	vault *config.Vault,
	vaultAPIName string,
	currentDateTime libtime.CurrentDateTime,
	publisher ops.EscalationPublisher,
	starter ops.ClaudeSessionStarter,
	resumer ops.ClaudeResumer,
	interactionCounter ops.InteractionCounter,
	uuidGenerator func() string,
	launcherFactory ops.LauncherFactory,
	writer vaultapi.Writer,
	reader vaultapiread.PageReader,
	source *vaultapi.Source,
) vaultui.OpSet {
	storageConfig := storage.NewConfigFromVault(vault)
	// The three page storages are wrapped so a write persists through vault-api —
	// the single writer for a vault — while their reads keep delegating to disk.
	// Every vault-cli operation below is unchanged: it computes the write, and the
	// storage wrapper is what sends it.
	//
	// vaultAPIName is the vault's identity at vault-api, which resolves a write
	// inside that ONE vault. It is not vault.Name: that is the config key, and the
	// two differ whenever a vault is registered under another name.
	taskStore := vaultapi.NewTaskStorage(
		storage.NewTaskStorage(storageConfig), writer, vault.Path, vaultAPIName,
	)
	goalStore := vaultapi.NewGoalStorage(
		storage.NewGoalStorage(storageConfig), writer, vault.Path, vault.GetGoalsDir(),
		vaultAPIName,
	)
	topicStore := vaultapi.NewTopicStorage(
		storage.NewTopicStorage(storageConfig), writer, vault.Path, vault.GetTopicsDir(),
		vaultAPIName,
	)
	topicComplete := ops.NewTopicCompleteOperation(topicStore, goalStore)
	goalComplete := ops.NewGoalCompleteOperation(goalStore, taskStore, currentDateTime, topicComplete, topicStore)
	// The three daily-note-writing ops are built with a storage whose write goes
	// through vault-api's daily-note route, so no board path rewrites the page.
	dailyOps := dailynote.NewOps(dailynote.Deps{
		TaskStorage:        taskStore,
		GoalStorage:        goalStore,
		StorageConfig:      storageConfig,
		CurrentDateTime:    currentDateTime,
		UUIDGenerator:      uuidGenerator,
		Starter:            starter,
		Resumer:            resumer,
		LauncherFactory:    launcherFactory,
		InteractionCounter: interactionCounter,
		GoalComplete:       goalComplete,
		Writer:             writer,
		VaultPath:          vault.Path,
		VaultName:          vaultAPIName,
	})
	return vaultui.OpSet{
		TaskStorage: taskStore,
		GoalStorage: goalStore,
		Show:        vaultapiread.NewTaskShow(reader, source, vaultAPIName, vault.GetTasksDir()),
		SetField:    fieldwrite.NewSet(taskStore, currentDateTime),
		ClearField:  fieldwrite.NewClear(taskStore),
		WorkOn:      dailyOps.WorkOn,
		Approve: &taskApproveAdapter{
			store: taskStore, writer: writer, vault: vaultAPIName,
		},
		GoalApprove: &goalApproveAdapter{
			store: goalStore, writer: writer, vault: vaultAPIName,
		},
		TopicApprove: &topicApproveAdapter{
			store: topicStore, writer: writer, vault: vaultAPIName,
		},
		Answer:        ops.NewTaskAnswerOperation(taskStore),
		Defer:         dailyOps.Defer,
		Complete:      dailyOps.Complete,
		GoalSet:       entitywrite.NewGoalSet(goalStore, currentDateTime),
		GoalShow:      vaultapiread.NewGoalShow(reader, source, vaultAPIName, vault.GetGoalsDir()),
		GoalClear:     entitywrite.NewGoalClear(goalStore),
		GoalWorkOn:    ops.NewGoalWorkOnOperation(goalStore, currentDateTime, uuidGenerator, starter, resumer),
		GoalDefer:     ops.NewGoalDeferOperation(goalStore, currentDateTime),
		GoalComplete:  goalComplete,
		TopicShow:     vaultapiread.NewTopicShow(reader, source, vaultAPIName, vault.GetTopicsDir()),
		TopicSet:      entitywrite.NewTopicSet(topicStore, currentDateTime),
		TopicClear:    entitywrite.NewTopicClear(topicStore),
		TopicWorkOn:   ops.NewTopicWorkOnOperation(topicStore, currentDateTime, uuidGenerator, starter, resumer),
		TopicDefer:    ops.NewTopicDeferOperation(topicStore, currentDateTime),
		TopicComplete: topicComplete,
	}
}

// CreateVaultDiscovery returns a run.Func that discovers the configured vaults
// once and marks readiness ready.
func CreateVaultDiscovery(loader config.Loader, readiness vaultui.Readiness) run.Func {
	return func(ctx context.Context) error {
		return vaultui.DiscoverVaults(ctx, loader, readiness)
	}
}

// CreateAdminRouter returns the admin router carrying the canonical bborbe
// block. The profiling endpoints are mounted with a per-request loopback gate,
// so they answer 404 to every caller that is not connected from loopback.
func CreateAdminRouter(ctx context.Context, readiness vaultui.Readiness) *mux.Router {
	router := mux.NewRouter()
	router.Path("/healthz").Handler(CreateHealthzHandler())
	router.Path("/readiness").Handler(CreateReadinessHandler(readiness))
	router.Path("/metrics").Handler(promhttp.Handler())
	router.Path("/setloglevel/{level}").
		Handler(log.NewSetLoglevelHandler(ctx, log.NewLogLevelSetter(2, 5*time.Minute)))
	router.Path("/gc").Handler(libhttp.NewGarbageCollectorHandler())
	libhttp.RegisterPprofIfLoopbackRequest(router)
	return router
}

// CreateHTTPServer returns a run.Func serving the canonical bborbe admin block.
func CreateHTTPServer(listen string, readiness vaultui.Readiness) run.Func {
	return func(ctx context.Context) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()

		router := CreateAdminRouter(ctx, readiness)

		glog.V(2).Infof("starting http server listen on %s", listen)
		// pprof profile and trace run for seconds=30 by default and must finish
		// within the server write timeout.
		return libhttp.NewServer(listen, router, func(serverOptions *libhttp.ServerOptions) {
			serverOptions.WriteTimeout = 2 * time.Minute
		}).Run(ctx)
	}
}
