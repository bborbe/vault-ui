// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package terminate holds the process-termination guards for a take-over. It
// stops the session a card is replacing through claude-wrapper, never by
// signalling a pid the board resolved itself: the wrapper owns the harness
// session registry and the pid-identity check that makes a signal safe, so the
// board needs neither a `ps` scan nor a signaller.
//
// A wrapper failure is never fatal. It is logged at debug and reported as "not
// terminated", so a take-over whose target has already exited proceeds to the
// launch exactly as it did when the board swallowed a scanner error.
package terminate

import (
	"context"

	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// Terminator stops one session through claude-wrapper.
type Terminator interface {
	// Terminate stops sessionID, falling back to name when the wrapper does not
	// know the id — a card whose launch has not recorded a session id yet still
	// has the title its launch registered. It returns the id the wrapper
	// resolved and whether a live process was signalled. An unreachable wrapper
	// returns the caller's id and false, never an error.
	Terminate(ctx context.Context, sessionID, name string) (resolvedID string, terminated bool)
}

// WrapperTerminator adapts claude-wrapper's terminate endpoint to Terminator.
type WrapperTerminator struct {
	Client wrapperapi.Client
}

// NewWrapperTerminator creates a Terminator backed by claude-wrapper.
func NewWrapperTerminator(client wrapperapi.Client) *WrapperTerminator {
	return &WrapperTerminator{Client: client}
}

// Terminate asks claude-wrapper to stop the session. The wrapper's own result
// token is logged at debug — a refusal is information, not an error, because the
// take-over goes on to launch either way.
func (t *WrapperTerminator) Terminate(
	ctx context.Context, sessionID, name string,
) (string, bool) {
	answer, err := t.Client.Terminate(ctx, sessionID, name)
	if err != nil {
		glog.V(4).Infof("[Terminate] Cannot reach claude-wrapper for session %s: %v",
			sessionID, err)
		return sessionID, false
	}
	if answer.Result != wrapperapi.Terminated {
		glog.V(4).Infof("[Terminate] Session %s: %s (%s)",
			answer.SessionID, answer.Result, answer.Detail)
	}
	resolved := answer.SessionID
	if resolved == "" {
		resolved = sessionID
	}
	return resolved, answer.Terminated
}

// TerminateResumedSession stops the live claude process holding sessionID and
// returns true only when one was signalled; false when nothing matches.
func TerminateResumedSession(
	ctx context.Context,
	terminator Terminator,
	sessionID string,
) bool {
	_, terminated := terminator.Terminate(ctx, sessionID, "")
	return terminated
}

// TerminateLaunchProcess stops the in-flight LAUNCH of a Starting card and
// returns (resolvedSessionID, terminated).
//
// Resolution is the wrapper's two-step: the card's own id when it holds a live
// process, else the one session registered under the card's title. The resolved
// id is what the caller then binds to the card, so a launch that pinned a fresh
// uuid is recorded rather than lost.
//
// ⚠️ The wrapper does not distinguish a launch (`--session-id`) from an
// interactive resume (`--resume`), so this call can stop a resume of the same id
// where the retired `ps` scan stopped only the launch row. That distinction is
// gone on purpose: the harness registry is keyed by session id, so a name and an
// id both resolve to "the process holding this session", and the board no longer
// parses command lines to tell two rows apart.
func TerminateLaunchProcess(
	ctx context.Context,
	terminator Terminator,
	sessionID, itemName string,
) (string, bool) {
	resolved, terminated := terminator.Terminate(ctx, sessionID, itemName)
	if resolved == "" {
		return sessionID, false
	}
	return resolved, terminated
}
