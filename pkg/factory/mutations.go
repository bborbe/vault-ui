// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"sync"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/google/uuid"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/mutations"
	"github.com/bborbe/vault-ui/pkg/pane"
	"github.com/bborbe/vault-ui/pkg/session"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/terminate"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultapiread"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// mutationConfigProvider resolves the merged vault config for the mutation
// service. It never caches.
type mutationConfigProvider struct {
	loader     config.Loader
	configPath string
}

func (p *mutationConfigProvider) Load(ctx context.Context) (*vaultconfig.Config, error) {
	return vaultconfig.Load(ctx, p.loader, p.configPath)
}

// vaultCLIConfig maps a resolved vault to the vault-cli config.Vault the ops
// constructors take. DailyDir is set from the vault's resolved daily folder:
// vault-cli's storage config derives its daily-note read directory from
// GetDailyDir(), which defaults to "Daily Notes" when the field is unset, so
// omitting it made the read path disagree with vault-api's write path.
func vaultCLIConfig(vault vaultconfig.Vault) *config.Vault {
	return &config.Vault{
		Path:              vault.Path,
		Name:              vault.Name,
		TasksDir:          vault.TasksFolder,
		GoalsDir:          vault.GoalsFolder,
		DailyDir:          vault.DailyFolder,
		TopicsDir:         vault.TopicsFolder,
		ClaudeScript:      vault.ClaudeScript,
		SessionProjectDir: vault.SessionProjectDir,
	}
}

// mutationOpsFactory builds a vault-cli op set for one resolved vault, wiring
// the session starter and resumer from the vault's claude script. The three
// single-row reads go through the source's own vault-api client.
func mutationOpsFactory(vault vaultconfig.Vault, source *vaultapi.Source) vaultui.OpSet {
	return vaultOpsFactory(vault, source.Client(), source)
}

// apiVaultName is the vault's identity at vault-api, which a write names so the
// id resolves inside that one vault. It is the registered vault-cli name
// (VaultName) — the same value the cleanup sweep's list queries send — falling
// back to the config key only for a vault that declares none. The fallback is
// defensive: Load fills VaultName for every vault it resolves.
func apiVaultName(vault vaultconfig.Vault) string {
	if vault.VaultName != "" {
		return vault.VaultName
	}
	return vault.Name
}

// vaultOpsFactory builds the op set for one resolved vault.
func vaultOpsFactory(
	vault vaultconfig.Vault,
	reader vaultapiread.PageReader,
	source *vaultapi.Source,
) vaultui.OpSet {
	cliVault := vaultCLIConfig(vault)
	locker := ops.NewSessionLocker()
	starter := ops.NewClaudeSessionStarter(vault.ClaudeScript, locker)
	resumer := ops.NewClaudeResumer(vault.ClaudeScript, locker)
	// The launcher factory builds the starter/resumer pair for a task that
	// resolved to a different launcher than the vault's claude_script. It shares
	// the default pair's locker so both paths serialize on the same session
	// files.
	launcherFactory := func(script string) (ops.ClaudeSessionStarter, ops.ClaudeResumer) {
		return ops.NewClaudeSessionStarter(script, locker), ops.NewClaudeResumer(script, locker)
	}
	return CreateOpSet(
		cliVault,
		apiVaultName(vault),
		libtime.NewCurrentDateTime(),
		ops.NewEscalationPublisher("", "", nil),
		starter,
		resumer,
		ops.NewInteractionCounter("", ""),
		uuid.NewString,
		launcherFactory,
		defaultWriter(),
		reader,
		source,
	)
}

// defaultWriter is the vault-api write client every op set is built with. It is
// resolved once: the base URL comes from the environment and does not change
// while the service runs.
var defaultWriter = sync.OnceValue(func() vaultapi.Writer {
	return vaultapi.NewWriter(vaultapi.ConfigFromEnv())
})

// defaultReadiness exposes the same client as defaultWriter when it can also
// answer /readiness. The static type is vaultapi.Writer, so a checked assertion
// is required; a writer that does not implement ReadinessClient leaves the
// write hold unwired rather than failing.
func defaultReadiness() vaultapi.ReadinessClient {
	if readiness, ok := defaultWriter().(vaultapi.ReadinessClient); ok {
		return readiness
	}
	return nil
}

// CreateMutationService builds the mutating board service.
func CreateMutationService(
	loader config.Loader,
	configPath string,
	launches launchregistry.Registry,
	locks sessionlock.Registry,
	client wrapperapi.Client,
	publisher mutations.EventPublisher,
	writeQueue mutations.WriteQueue,
	refresher mutations.Refresher,
	pending mutations.PendingRecorder,
	source *vaultapi.Source,
) mutations.Service {
	return mutations.New(mutations.Deps{
		Config: &mutationConfigProvider{loader: loader, configPath: configPath},
		Ops: func(vault vaultconfig.Vault) vaultui.OpSet {
			return mutationOpsFactory(vault, source)
		},
		Launch:     launches,
		Locks:      locks,
		Publisher:  publisher,
		Refresher:  refresher,
		Pending:    pending,
		Queue:      writeQueue,
		Clock:      libtime.NewCurrentDateTime(),
		Terminator: terminate.NewWrapperTerminator(client),
		Jump:       pane.NewWrapperJumper(client),
		LiveNames:  session.NewWrapperLiveNames(client),
		Readiness:  defaultReadiness(),
		WatcherNames: func(ctx context.Context) []string {
			cfg, err := vaultconfig.Load(ctx, loader, configPath)
			if err != nil {
				return nil
			}
			names := make([]string, 0, len(cfg.Vaults))
			for _, vault := range cfg.Vaults {
				names = append(names, vault.Name)
			}
			return names
		},
	})
}
