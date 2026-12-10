// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package pane resolves a live Claude session to its WezTerm pane and proxies a
// jump to that pane.
//
// Both answers come from claude-wrapper: its pane endpoint resolves the session
// to a pane, and its jump endpoint activates it. vault-ui runs no `wezterm`
// subprocess and holds no jump credential.
package pane

import (
	"context"
	stderrors "errors"

	"github.com/bborbe/errors"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// ErrNoPane reports that the wrapper answered that the session has no pane.
// It is a package-level sentinel because github.com/bborbe/errors.New takes a
// ctx and so cannot declare a package var.
var ErrNoPane = stderrors.New("no pane")

// Jumper activates the WezTerm pane a session runs in.
type Jumper interface {
	// Jump asks the wrapper to activate sessionID's pane. It returns nil only
	// when the wrapper reports the pane activated; a session with no pane
	// yields an error that satisfies errors.Is(err, ErrNoPane).
	Jump(ctx context.Context, sessionID string) error
}

// wrapperJumper performs a jump through claude-wrapper, which holds no token:
// the wrapper activates the pane from the session id.
type wrapperJumper struct {
	client wrapperapi.Client
}

// NewWrapperJumper creates a Jumper backed by claude-wrapper's jump endpoint. It
// only stores the client — no jump work happens here.
func NewWrapperJumper(client wrapperapi.Client) Jumper {
	return &wrapperJumper{client: client}
}

// Jump asks the wrapper to activate sessionID's pane and returns nil when the
// wrapper answers `activated: true`. A `no-pane` answer returns ErrNoPane
// wrapped so errors.Is(err, ErrNoPane) holds; `activated: false` and any other
// failure return a wrapped error.
func (j *wrapperJumper) Jump(ctx context.Context, sessionID string) error {
	jump, err := j.client.Jump(ctx, sessionID)
	if err != nil {
		if reason, ok := wrapperapi.IsNotFound(err); ok && reason == wrapperapi.ReasonNoPane {
			return errors.Wrapf(ctx, ErrNoPane, "jump session %s", sessionID)
		}
		return errors.Wrapf(ctx, err, "jump session %s", sessionID)
	}
	if !jump.Activated {
		return errors.Errorf(ctx, "jump session %s was not activated", sessionID)
	}
	return nil
}
