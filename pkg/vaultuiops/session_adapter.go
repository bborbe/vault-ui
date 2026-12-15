// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultuiops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/bborbe/errors"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// Session roles the wrapper's role-mode matrix expects: a task row is an agent,
// a goal or topic row is a manager.
const (
	sessionRoleAgent   = "agent"
	sessionRoleManager = "manager"
)

// SessionAdapter starts, resumes and messages Claude sessions through the
// claude-wrapper daemon. The board's work-on operations depend on this
// interface rather than on vault-cli's process-spawning starter and resumer, so
// every child session is a child of the wrapper daemon, not of vault-ui.
//
//counterfeiter:generate -o ./mocks/session_adapter.go --fake-name SessionAdapter . SessionAdapter
type SessionAdapter interface {
	// StartSession spawns a fresh headless session and returns the wrapper-minted
	// session id. launcher is the resolved launcher input (a task's resolved
	// launcher, or the vault's claude_script for a goal or topic).
	StartSession(ctx context.Context, cwd, name, role, launcher string) (string, error)
	// ResumeSession spawns the wrapper's resume of an existing session. The
	// wrapper keeps the recorded id.
	ResumeSession(ctx context.Context, sessionID, cwd, name, role, launcher string) error
	// SendMessage writes one turn to the session's stdin and returns without
	// waiting for it.
	SendMessage(ctx context.Context, sessionID, prompt string) error
}

// NewWrapperSessionAdapter builds a SessionAdapter backed by client, addressing
// every spawn under vaultName (the vault's vault-api identity).
func NewWrapperSessionAdapter(client wrapperapi.Client, vaultName string) SessionAdapter {
	return &wrapperSessionAdapter{client: client, vaultName: vaultName}
}

type wrapperSessionAdapter struct {
	client    wrapperapi.Client
	vaultName string
}

// StartSession spawns a fresh headless session through the wrapper.
func (a *wrapperSessionAdapter) StartSession(
	ctx context.Context, cwd, name, role, launcher string,
) (string, error) {
	resolvedLauncher, err := resolveWrapperLauncher(ctx, launcher)
	if err != nil {
		return "", err
	}
	session, err := a.client.StartSession(ctx, wrapperapi.StartSessionRequest{
		Cwd:      cwd,
		Mode:     "headless",
		Role:     role,
		Vault:    a.vaultName,
		Label:    name,
		Launcher: resolvedLauncher,
	})
	if err != nil {
		return "", errors.Wrap(ctx, err, "start session")
	}
	return session.ID, nil
}

// ResumeSession spawns the wrapper's resume of sessionID.
func (a *wrapperSessionAdapter) ResumeSession(
	ctx context.Context, sessionID, cwd, name, role, launcher string,
) error {
	resolvedLauncher, err := resolveWrapperLauncher(ctx, launcher)
	if err != nil {
		return err
	}
	if _, err := a.client.StartSession(ctx, wrapperapi.StartSessionRequest{
		Cwd:      cwd,
		Mode:     "headless",
		Role:     role,
		Vault:    a.vaultName,
		Label:    name,
		Resume:   sessionID,
		Launcher: resolvedLauncher,
	}); err != nil {
		return errors.Wrap(ctx, err, "resume session")
	}
	return nil
}

// SendMessage posts the opening turn to the session.
func (a *wrapperSessionAdapter) SendMessage(
	ctx context.Context, sessionID, prompt string,
) error {
	if err := a.client.SendMessage(ctx, sessionID, prompt); err != nil {
		return errors.Wrap(ctx, err, "send session message")
	}
	return nil
}

// resolveWrapperLauncher maps a launcher input onto the wrapper's `launcher`
// spawn field. A leading `~` is expanded (vault-cli does not expand
// claude_script); a bare name (no slash) is resolved with exec.LookPath; a
// relative path containing a slash is made absolute. The resolved path is sent
// only when its basename starts with `cc-` — the wrapper's launcher-script
// convention; anything else yields an empty launcher so the wrapper runs the
// bare `claude` binary. A bare name not found on PATH is an error naming the
// launcher.
func resolveWrapperLauncher(ctx context.Context, launcher string) (string, error) {
	trimmed := strings.TrimSpace(launcher)
	if trimmed == "" {
		return "", nil
	}
	expanded, err := expandLauncherTilde(trimmed)
	if err != nil {
		return "", errors.Wrapf(ctx, err, "expand launcher %q", trimmed)
	}
	resolved := expanded
	switch {
	case !strings.Contains(expanded, "/"):
		found, lookErr := exec.LookPath(expanded)
		if lookErr != nil {
			return "", errors.Wrapf(ctx, lookErr, "launcher %q not found", expanded)
		}
		absolute, absErr := filepath.Abs(found)
		if absErr != nil {
			return "", errors.Wrapf(ctx, absErr, "resolve launcher %q", expanded)
		}
		resolved = absolute
	case !filepath.IsAbs(expanded):
		absolute, absErr := filepath.Abs(expanded)
		if absErr != nil {
			return "", errors.Wrapf(ctx, absErr, "resolve launcher %q", expanded)
		}
		resolved = absolute
	}
	if strings.HasPrefix(filepath.Base(resolved), "cc-") {
		return resolved, nil
	}
	return "", nil
}

// expandLauncherTilde expands a leading `~` or `~/` to the user's home
// directory.
func expandLauncherTilde(launcher string) (string, error) {
	if launcher != "~" && !strings.HasPrefix(launcher, "~/") {
		return launcher, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if launcher == "~" {
		return home, nil
	}
	return filepath.Join(home, launcher[2:]), nil
}
