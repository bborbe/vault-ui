// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"net/http"
	"net/http/pprof"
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
	managerResolver ops.ManagerResolver,
) vaultui.OpSet {
	storageConfig := storage.NewConfigFromVault(vault)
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
		Approve:          ops.NewTaskApproveOperation(taskStore, currentDateTime, managerResolver),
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

// registerPprof mounts the Go profiling endpoints on the admin router only.
func registerPprof(router *mux.Router) {
	router.Path("/debug/pprof/").HandlerFunc(pprof.Index)
	router.Path("/debug/pprof/cmdline").HandlerFunc(pprof.Cmdline)
	router.Path("/debug/pprof/profile").HandlerFunc(pprof.Profile)
	router.Path("/debug/pprof/symbol").HandlerFunc(pprof.Symbol)
	router.Path("/debug/pprof/trace").HandlerFunc(pprof.Trace)
	for _, name := range []string{"heap", "goroutine", "allocs", "block", "mutex", "threadcreate"} {
		router.Path("/debug/pprof/" + name).Handler(pprof.Handler(name))
	}
}

// CreateHTTPServer returns a run.Func serving the canonical bborbe admin block.
func CreateHTTPServer(listen string, readiness vaultui.Readiness) run.Func {
	return func(ctx context.Context) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()

		router := mux.NewRouter()
		router.Path("/healthz").Handler(CreateHealthzHandler())
		router.Path("/readiness").Handler(CreateReadinessHandler(readiness))
		router.Path("/metrics").Handler(promhttp.Handler())
		router.Path("/setloglevel/{level}").
			Handler(log.NewSetLoglevelHandler(ctx, log.NewLogLevelSetter(2, 5*time.Minute)))
		router.Path("/gc").Handler(libhttp.NewGarbageCollectorHandler())
		registerPprof(router)

		glog.V(2).Infof("starting http server listen on %s", listen)
		// pprof profile and trace run for seconds=30 by default and must finish
		// within the server write timeout.
		return libhttp.NewServer(listen, router, func(serverOptions *libhttp.ServerOptions) {
			serverOptions.WriteTimeout = 2 * time.Minute
		}).Run(ctx)
	}
}
