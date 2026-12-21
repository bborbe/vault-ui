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
	"github.com/bborbe/vault-ui/pkg/vaultuiops"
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

// OpSetReader is the vault-api read surface an op set needs: the page read the
// daily-note storage uses and the typed document reads the entity storages and
// single-row shows use. vaultapi.Client satisfies it.
//
//counterfeiter:generate -o ./mocks/opset_reader.go --fake-name OpSetReader . OpSetReader
type OpSetReader interface {
	vaultapiread.DocumentReader
	vaultapi.PageReader
}

// CreateOpSet builds the full vault-cli op set for a single vault. The
// injectable dependencies are parameters so callers and tests can substitute
// fakes for the session-spawning and publishing behaviour.
func CreateOpSet(
	vault *config.Vault,
	vaultAPIName string,
	currentDateTime libtime.CurrentDateTime,
	publisher ops.EscalationPublisher,
	sessionAdapter vaultuiops.SessionAdapter,
	interactionCounter ops.InteractionCounter,
	uuidGenerator func() string,
	writer vaultapi.Writer,
	reader OpSetReader,
	source *vaultapi.Source,
) vaultui.OpSet {
	// The three page storages are wrapped so a read and a write both go through
	// vault-api — the single reader and writer for a vault. Every operation below
	// is a vault-ui port of vault-cli's op: it computes the write, and the storage
	// wrapper is what reads the previous page and sends the change.
	//
	// vaultAPIName is the vault's identity at vault-api, which resolves a read and
	// a write inside that ONE vault. It is not vault.Name: that is the config key,
	// and the two differ whenever a vault is registered under another name.
	taskStore := vaultapi.NewTaskStorage(
		reader, source, writer, vault.Path, vault.GetTasksDir(), vaultAPIName,
	)
	goalStore := vaultapi.NewGoalStorage(
		reader, source, writer, vault.Path, vault.GetGoalsDir(), vaultAPIName,
	)
	topicStore := vaultapi.NewTopicStorage(
		reader, source, writer, vault.Path, vault.GetTopicsDir(), vaultAPIName,
	)
	topicComplete := vaultuiops.NewTopicComplete(topicStore, goalStore)
	goalComplete := vaultuiops.NewGoalComplete(goalStore, taskStore, currentDateTime, topicComplete, topicStore)
	// The three daily-note-writing ops are built with a storage whose write goes
	// through vault-api's daily-note route, so no board path rewrites the page.
	dailyOps := dailynote.NewOps(dailynote.Deps{
		TaskStorage:        taskStore,
		GoalStorage:        goalStore,
		Reader:             reader,
		DailyDir:           vault.GetDailyDir(),
		CurrentDateTime:    currentDateTime,
		UUIDGenerator:      uuidGenerator,
		SessionAdapter:     sessionAdapter,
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
		Answer:        vaultuiops.NewTaskAnswer(taskStore),
		Defer:         dailyOps.Defer,
		Complete:      dailyOps.Complete,
		GoalSet:       entitywrite.NewGoalSet(goalStore, currentDateTime),
		GoalShow:      vaultapiread.NewGoalShow(reader, source, vaultAPIName, vault.GetGoalsDir()),
		GoalClear:     entitywrite.NewGoalClear(goalStore),
		GoalWorkOn:    vaultuiops.NewGoalWorkOn(goalStore, currentDateTime, uuidGenerator, sessionAdapter),
		GoalDefer:     vaultuiops.NewGoalDefer(goalStore, currentDateTime),
		GoalComplete:  goalComplete,
		TopicShow:     vaultapiread.NewTopicShow(reader, source, vaultAPIName, vault.GetTopicsDir()),
		TopicSet:      entitywrite.NewTopicSet(topicStore, currentDateTime),
		TopicClear:    entitywrite.NewTopicClear(topicStore),
		TopicWorkOn:   vaultuiops.NewTopicWorkOn(topicStore, currentDateTime, uuidGenerator, sessionAdapter),
		TopicDefer:    vaultuiops.NewTopicDefer(topicStore, currentDateTime),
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
