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
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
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
//
// listStore backs the list operation. The mutation path passes a fresh
// disk-backed page storage; the cleanup path passes the process-wide page index
// so its list reads are served from memory. Every other operation keeps its own
// storage.
func CreateOpSet(
	vault *config.Vault,
	listStore storage.PageStorage,
	currentDateTime libtime.CurrentDateTime,
	publisher ops.EscalationPublisher,
	starter ops.ClaudeSessionStarter,
	resumer ops.ClaudeResumer,
	interactionCounter ops.InteractionCounter,
	uuidGenerator func() string,
	launcherFactory ops.LauncherFactory,
	writer vaultapi.Writer,
) vaultui.OpSet {
	storageConfig := storage.NewConfigFromVault(vault)
	// The vault-api storage wrappers are deliberately NOT wired here yet. A write
	// through vault-api cannot faithfully complete or abort a running row: the
	// board's completion clears `running` (and, on a recurring row, `phase`,
	// `planned_date` and `metrics_*`), and vault-api's DELETE …/fields/{key}
	// accepts only `claude_session_id` and `claude_session_started`
	// (`pkg/handler/delete_field.go` clearableField), so those keys would be
	// refused with `400 field_not_clearable` after an earlier delete had already
	// landed. The board therefore keeps writing to disk until vault-api accepts
	// the clear; the wrappers, the writer and their tests ship unused.
	_ = writer
	taskStore := storage.NewTaskStorage(storageConfig)
	goalStore := storage.NewGoalStorage(storageConfig)
	topicStore := storage.NewTopicStorage(storageConfig)
	dailyStore := storage.NewDailyNoteStorage(storageConfig)
	topicComplete := ops.NewTopicCompleteOperation(topicStore, goalStore)
	goalComplete := ops.NewGoalCompleteOperation(goalStore, taskStore, currentDateTime, topicComplete, topicStore)
	return vaultui.OpSet{
		TaskStorage:      taskStore,
		GoalStorage:      goalStore,
		List:             ops.NewListOperation(listStore),
		Show:             ops.NewShowOperation(taskStore),
		FrontmatterSet:   ops.NewFrontmatterSetOperation(taskStore, currentDateTime, publisher, vault.Name, vault.GetTasksDir()),
		FrontmatterClear: ops.NewFrontmatterClearOperation(taskStore, publisher, vault.Name, vault.GetTasksDir()),
		WorkOn:           ops.NewWorkOnOperation(taskStore, dailyStore, goalStore, currentDateTime, uuidGenerator, starter, resumer, launcherFactory, nil),
		Approve:          ops.NewTaskApproveOperation(taskStore, currentDateTime),
		GoalApprove:      ops.NewGoalApproveOperation(goalStore, currentDateTime),
		TopicApprove:     ops.NewTopicApproveOperation(topicStore, currentDateTime),
		Answer:           ops.NewTaskAnswerOperation(taskStore),
		Defer:            ops.NewDeferOperation(taskStore, dailyStore, currentDateTime),
		Complete:         ops.NewCompleteOperation(taskStore, dailyStore, currentDateTime, interactionCounter, goalComplete),
		GoalSet:          ops.NewGoalSetOperation(goalStore, currentDateTime),
		GoalShow:         ops.NewGoalShowOperation(goalStore),
		GoalClear:        ops.NewGoalClearOperation(goalStore),
		GoalWorkOn:       ops.NewGoalWorkOnOperation(goalStore, currentDateTime, uuidGenerator, starter, resumer),
		GoalDefer:        ops.NewGoalDeferOperation(goalStore, currentDateTime),
		GoalComplete:     goalComplete,
		TopicShow:        ops.NewTopicShowOperation(topicStore),
		TopicSet:         ops.NewTopicSetOperation(topicStore, currentDateTime),
		TopicClear:       ops.NewTopicClearOperation(topicStore),
		TopicWorkOn:      ops.NewTopicWorkOnOperation(topicStore, currentDateTime, uuidGenerator, starter, resumer),
		TopicDefer:       ops.NewTopicDeferOperation(topicStore, currentDateTime),
		TopicComplete:    topicComplete,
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
