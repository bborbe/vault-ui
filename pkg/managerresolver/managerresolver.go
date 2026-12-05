// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package managerresolver builds the manager gate an approval operation uses.
// The gate is off unless vault-cli's require_manager_on_approve config key is
// true; with the gate off, the approval writes no manager_at_approval key and
// never shells out.
//
// The provider is resolved once at startup, so a config change takes effect on
// the next restart. Both config reads fail open, matching vault-cli's CLI: a
// RequireManagerOnApprove error leaves the gate off, and a ManagerResolverScript
// error passes an empty script path, which NewScriptManagerResolver resolves to
// its own default-script lookup on the first call.
package managerresolver

import (
	"context"

	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/golang/glog"
)

// Provider resolves the manager resolver an approval operation should use.
type Provider interface {
	// For returns the resolver the approval operation must use, or nil when the
	// manager gate is off.
	For(ctx context.Context) ops.ManagerResolver
}

// New returns a Provider backed by the given config loader.
func New(loader config.Loader) Provider {
	return &provider{loader: loader}
}

type provider struct {
	loader config.Loader
}

// For returns the manager resolver the approval operation uses. It returns nil
// when require_manager_on_approve is false or cannot be read; the approval then
// runs without the gate and writes no manager_at_approval. When the gate is on,
// a ManagerResolverScript error is logged and an empty path is passed on, so the
// resolver falls back to its default-script lookup.
func (p *provider) For(ctx context.Context) ops.ManagerResolver {
	requireManager, err := p.loader.RequireManagerOnApprove(ctx)
	if err != nil {
		glog.Warningf(
			"manager gate: read require_manager_on_approve: %v; gate stays off", err,
		)
		return nil
	}
	if !requireManager {
		return nil
	}
	script, err := p.loader.ManagerResolverScript(ctx)
	if err != nil {
		glog.Warningf(
			"manager gate: read manager_resolver_script: %v; using default script lookup", err,
		)
		script = ""
	}
	return ops.NewScriptManagerResolver(script)
}
