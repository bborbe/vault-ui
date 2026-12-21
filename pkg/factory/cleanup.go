// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"net/url"
	"strings"

	"github.com/bborbe/errors"
	"github.com/bborbe/run"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/golang/glog"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/cleanup"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/session"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// CreateCleanupSweep returns a run.Func that runs the startup orphan
// reconciliation once and then the five-minute cleanup loop until ctx is
// cancelled.
//
// cacheReady is closed by CreateStatusCacheLoader once the status cache has been
// loaded. The startup reconcile reads the marker from that cache, so it waits on
// the channel: the loader sits in the same concurrent run group, and a reconcile
// that started alongside it would read an empty cache and clear nothing.
//
// cache, launches and locks must be the API's own instances. The race the sweep
// closes is observed through the same launch registry the launch path writes,
// and the re-bind write joins the API's per-item critical section.
//
// cleanupLister is the slice of vault-api the cleanup sweep reads: the three
// list endpoints plus one page read. Declaring it here rather than taking the
// whole client keeps the sweep's dependency legible and lets a test drive the
// lists and the page without a running service.
type cleanupLister interface {
	ListTasks(ctx context.Context, query url.Values) ([]vaultapi.Task, error)
	ListGoals(ctx context.Context) ([]vaultapi.Goal, error)
	ListTopics(ctx context.Context) ([]vaultapi.Topic, error)
	Page(ctx context.Context, vaultName string, pagePath string) (*vaultapi.Page, error)
	Document(
		ctx context.Context,
		vaultName string,
		kind vaultapi.DocumentKind,
		id string,
	) (*vaultapi.EntityDocument, error)
}

// client is the vault-api reader the sweep lists tasks, goals and topics
// through: vault-api is the process that indexes the vault, so the sweep does
// not carry an index of its own.
func CreateCleanupSweep(
	loader config.Loader,
	configPath string,
	launches launchregistry.Registry,
	locks sessionlock.Registry,
	homeDir string,
	client cleanupLister,
	wrapper wrapperapi.Client,
) run.Func {
	return func(ctx context.Context) error {
		params, err := createCleanupSweepParams(
			ctx, loader, configPath, launches, locks, homeDir, client, wrapper,
			cleanupOpsFor,
		)
		if err != nil {
			return err
		}
		return cleanup.NewSweep(params).RunLoop(ctx)
	}
}

// cleanupPassConfig builds one pass's vault set AND ops factory from the SAME
// config. A per-pass reload must rebuild both, or the ops keep reading the
// startup paths while the sweep's vault list moves. opsFor is injectable so a
// test can drive the reload without a real vault.
func cleanupPassConfig(
	cfg *vaultconfig.Config,
	client cleanupLister,
	wrapper wrapperapi.Client,
	opsFor func(vault vaultconfig.Vault, client cleanupLister, wrapper wrapperapi.Client) cleanup.VaultOps,
) cleanup.PassConfig {
	byName := make(map[string]vaultconfig.Vault, len(cfg.Vaults))
	vaults := make([]cleanup.Vault, 0, len(cfg.Vaults))
	for _, vault := range cfg.Vaults {
		byName[vault.Name] = vault
		vaults = append(vaults, cleanup.Vault{
			Name:              vault.Name,
			Path:              vault.Path,
			TasksFolder:       vault.TasksFolder,
			SessionProjectDir: vault.SessionProjectDir,
		})
	}

	return cleanup.PassConfig{
		Vaults: vaults,
		OpsFor: func(vault cleanup.Vault) cleanup.VaultOps {
			return opsFor(byName[vault.Name], client, wrapper)
		},
	}
}

// createCleanupSweepParams loads the config once for the startup seed and wires
// every dependency and frozen value. VaultsFor reloads the config at the start
// of every pass, so a config edit reaches the sweep without a restart. Every
// duration comes from the package's Default* constants — no flag, env var or
// config key exists for them.
func createCleanupSweepParams(
	ctx context.Context,
	loader config.Loader,
	configPath string,
	launches launchregistry.Registry,
	locks sessionlock.Registry,
	homeDir string,
	client cleanupLister,
	wrapper wrapperapi.Client,
	opsFor func(vault vaultconfig.Vault, client cleanupLister, wrapper wrapperapi.Client) cleanup.VaultOps,
) (cleanup.SweepParams, error) {
	cfg, err := vaultconfig.Load(ctx, loader, configPath)
	if err != nil {
		return cleanup.SweepParams{}, errors.Wrap(ctx, err, "load vault config for cleanup sweep")
	}
	seed := cleanupPassConfig(cfg, client, wrapper, opsFor)

	return cleanup.SweepParams{
		Vaults: seed.Vaults,
		OpsFor: seed.OpsFor,
		VaultsFor: func(ctx context.Context) (cleanup.PassConfig, error) {
			cfg, err := vaultconfig.Load(ctx, loader, configPath)
			if err != nil {
				return cleanup.PassConfig{}, err
			}
			return cleanupPassConfig(cfg, client, wrapper, opsFor), nil
		},
		HomeDir:        homeDir,
		CurrentUser:    cfg.CurrentUser,
		LaunchRegistry: launches,
		SessionLock:    locks,
		LiveNames:      session.NewWrapperLiveNames(wrapper),
		Sessions: func(ctx context.Context) (map[string]cleanup.Session, bool) {
			sessions, err := wrapper.Sessions(ctx)
			if err != nil {
				// "Cannot tell" must never read as "no session exists": the
				// sweep retains every binding it would otherwise clear.
				glog.Warningf("[Cleanup] Cannot read wrapper sessions: %v", err)
				return map[string]cleanup.Session{}, false
			}
			index := make(map[string]cleanup.Session, len(sessions))
			for _, wrapperSession := range sessions {
				index[wrapperSession.ID] = cleanup.Session{
					ID:  wrapperSession.ID,
					Cwd: wrapperSession.Cwd,
				}
			}
			return index, true
		},
		// A clock, not a snapshot: RunLoop reuses one SweepParams for the whole
		// process lifetime, so a frozen instant would never clear a marker written
		// after startup.
		Now:                libtime.NewCurrentDateTime(),
		MarkerTTL:          cleanup.DefaultMarkerTTL,
		OrphanGrace:        cleanup.DefaultOrphanGrace,
		SetFieldTimeout:    cleanup.DefaultSetFieldTimeout,
		LockAcquireTimeout: cleanup.DefaultLockAcquireTimeout,
		CleanupInterval:    cleanup.DefaultCleanupInterval,
	}, nil
}

// cleanupOpsFor builds the vault-cli ops the cleanup sweep needs for one vault.
// The three list reads go through vault-api; every other operation keeps its own
// storage, because the sweep's writes and its per-item reads are vault-cli's
// (they take the vault path and name and are outside this task's scope).
func cleanupOpsFor(
	vault vaultconfig.Vault, client cleanupLister, wrapper wrapperapi.Client,
) cleanup.VaultOps {
	// vault-api addresses a vault by its registered vault-cli name (VaultName),
	// not by the config key the sweep keys its vault set on. The two differ
	// whenever a vault is registered under a name other than its config entry,
	// and a query sent with the wrong one silently returns nothing.
	apiName := vault.VaultName
	if apiName == "" {
		apiName = vault.Name
	}
	return newCleanupVaultOps(
		vaultCLIConfig(vault),
		// The sweep has no source cache to read, so the single-task read falls
		// through to one by-name page request — correct for a background pass.
		vaultOpsFactory(vault, client, nil, wrapper),
		client,
		apiName,
	)
}

// cleanupVaultOps adapts a vault's vault-cli OpSet to the cleanup sweep's
// VaultOps surface. Every read and write resolves the item's file through the
// ops, which take the vault's path and name — the sweep never reads or writes a
// vault file itself.
type cleanupVaultOps struct {
	vault *config.Vault
	set   vaultui.OpSet
	// apiName is the vault's vault-api identity, which the list queries and the
	// goal/topic row filter use. It is not vault.Name: that is the sweep's own
	// config key.
	apiName string
	client  cleanupLister
}

// newCleanupVaultOps wraps an OpSet as the sweep's VaultOps.
func newCleanupVaultOps(
	vault *config.Vault,
	set vaultui.OpSet,
	client cleanupLister,
	apiName string,
) cleanup.VaultOps {
	return &cleanupVaultOps{vault: vault, set: set, client: client, apiName: apiName}
}

// cleanupTaskFields is the vault-api `fields=` projection for the cleanup
// sweep's task list: exactly the four fields cleanup.Item is built from.
const cleanupTaskFields = "title,status,assignee,claude_session_id"

func (o *cleanupVaultOps) ListTasks(ctx context.Context) ([]cleanup.Item, error) {
	tasks, err := o.client.ListTasks(ctx, url.Values{
		"vault":  []string{o.apiName},
		"fields": {cleanupTaskFields},
	})
	if err != nil {
		return nil, errors.Wrap(ctx, err, "list tasks")
	}
	items := make([]cleanup.Item, 0, len(tasks))
	for _, task := range tasks {
		items = append(items, cleanup.Item{
			ID:              task.Title,
			Title:           task.Title,
			Status:          task.Status,
			Assignee:        task.Assignee,
			ClaudeSessionID: derefString(task.ClaudeSessionID),
		})
	}
	return items, nil
}

func (o *cleanupVaultOps) ListGoals(ctx context.Context) ([]cleanup.Item, error) {
	goals, err := o.client.ListGoals(ctx)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "list goals")
	}
	items := make([]cleanup.Item, 0, len(goals))
	for _, goal := range goals {
		if !sameVault(goal.Vault, o.apiName) {
			continue
		}
		items = append(items, cleanup.Item{
			ID:              goal.Title,
			Title:           goal.Title,
			Status:          goal.Status,
			Assignee:        goal.Assignee,
			ClaudeSessionID: derefString(goal.ClaudeSessionID),
		})
	}
	return items, nil
}

func (o *cleanupVaultOps) ShowTask(ctx context.Context, itemID string) (cleanup.Item, error) {
	detail, err := o.set.Show.Execute(ctx, o.vault.Path, o.vault.Name, itemID)
	if err != nil {
		return cleanup.Item{}, errors.Wrap(ctx, err, "show task")
	}
	return cleanup.Item{
		ID:              detail.Name,
		Title:           detail.Name,
		Status:          detail.Status,
		Assignee:        detail.Assignee,
		ClaudeSessionID: detail.ClaudeSessionID,
	}, nil
}

func (o *cleanupVaultOps) SetTaskField(ctx context.Context, itemID, key, value string) error {
	return o.set.SetField.Execute(
		ctx, o.vault.Path, itemID, key, value, "", "", "", false,
	)
}

func (o *cleanupVaultOps) ClearTaskField(ctx context.Context, itemID, key string) error {
	return o.set.ClearField.Execute(ctx, o.vault.Path, itemID, key)
}

func (o *cleanupVaultOps) SetGoalField(ctx context.Context, itemID, key, value string) error {
	return o.set.GoalSet.Execute(ctx, o.vault.Path, itemID, key, value, "", "", "")
}

func (o *cleanupVaultOps) ClearGoalField(ctx context.Context, itemID, key string) error {
	return o.set.GoalClear.Execute(ctx, o.vault.Path, itemID, key)
}

func (o *cleanupVaultOps) ListTopics(ctx context.Context) ([]cleanup.Item, error) {
	topics, err := o.client.ListTopics(ctx)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "list topics")
	}
	items := make([]cleanup.Item, 0, len(topics))
	for _, topic := range topics {
		if !sameVault(topic.Vault, o.apiName) {
			continue
		}
		items = append(items, cleanup.Item{
			ID:              topic.Title,
			Title:           topic.Title,
			Status:          topic.Status,
			Assignee:        topic.Assignee,
			ClaudeSessionID: derefString(topic.ClaudeSessionID),
		})
	}
	return items, nil
}

// ShowTopic reads a topic's page, including claude_session_started — the field
// the list does not carry and the status cache never indexes for a topic.
func (o *cleanupVaultOps) ShowTopic(ctx context.Context, itemID string) (cleanup.Item, error) {
	detail, err := o.set.TopicShow.Execute(ctx, o.vault.Path, o.vault.Name, itemID)
	if err != nil {
		return cleanup.Item{}, errors.Wrap(ctx, err, "show topic")
	}
	return cleanup.Item{
		ID:                   detail.Name,
		Title:                detail.Name,
		Status:               detail.Fields["status"],
		Assignee:             detail.Fields["assignee"],
		ClaudeSessionID:      detail.Fields["claude_session_id"],
		ClaudeSessionStarted: detail.Fields["claude_session_started"],
	}, nil
}

func (o *cleanupVaultOps) SetTopicField(ctx context.Context, itemID, key, value string) error {
	return o.set.TopicSet.Execute(ctx, o.vault.Path, itemID, key, value, "", "", "")
}

func (o *cleanupVaultOps) ClearTopicField(ctx context.Context, itemID, key string) error {
	return o.set.TopicClear.Execute(ctx, o.vault.Path, itemID, key)
}

// sameVault reports whether a vault-api row belongs to the given vault. An
// empty row vault means the row carries no identity and matches. The comparison
// is case-insensitive because the board's own vault filter is (see
// board.selectVaults): a case-sensitive compare here would silently drop every
// goal and topic row for a vault whose config key differs only in case.
func sameVault(rowVault, apiName string) bool {
	if rowVault == "" {
		return true
	}
	return strings.EqualFold(rowVault, apiName)
}

// derefString reads a vault-api row's optional string field. The sweep's item
// view carries the empty string for "no value", which is what the vault-cli list
// item it replaces produced.
func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
