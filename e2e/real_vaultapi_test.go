// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSeedRealAPIFixtureWritesBothVaults proves the real-API fixture carries
// the second, non-primary vault with the same-id goal and topic pages as the
// primary — the same-id page is what proves a write aimed at the second vault
// leaves the primary alone.
func TestSeedRealAPIFixtureWritesBothVaults(t *testing.T) {
	root := t.TempDir()
	primary := filepath.Join(root, "primary")
	second := filepath.Join(root, "second")
	if err := seedRealAPIFixture(context.Background(), primary, second); err != nil {
		t.Fatalf("seedRealAPIFixture: %v", err)
	}
	for _, rel := range []string{
		filepath.Join("24 Goals", "Shared Goal.md"),
		filepath.Join("23 Topics", "Shared Topic.md"),
	} {
		primaryBody, err := os.ReadFile(filepath.Join(primary, rel))
		if err != nil {
			t.Fatalf("read primary %s: %v", rel, err)
		}
		secondBody, err := os.ReadFile(filepath.Join(second, rel))
		if err != nil {
			t.Fatalf("read second %s: %v", rel, err)
		}
		if string(primaryBody) == string(secondBody) {
			t.Fatalf("%s must differ between the vaults so a wrong-vault write is visible", rel)
		}
		if !strings.Contains(string(primaryBody), "primary copy") ||
			!strings.Contains(string(secondBody), "second copy") {
			t.Fatalf("%s pages do not carry their vault's copy marker", rel)
		}
	}
	goalID := "goal_identifier: " + realAPIGoalID
	for _, path := range []string{
		filepath.Join(primary, "24 Goals", "Shared Goal.md"),
		filepath.Join(second, "24 Goals", "Shared Goal.md"),
	} {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if !strings.Contains(string(body), goalID) {
			t.Fatalf("%s does not carry the shared goal id %s", path, realAPIGoalID)
		}
	}
}

// TestWriteRealAPIConfigWritesBothHalves proves the real-API board gets both
// config halves listing the primary and the second vault.
func TestWriteRealAPIConfigWritesBothHalves(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := writeRealAPIConfig(context.Background(), home, "/tmp/p", "/tmp/s"); err != nil {
		t.Fatalf("writeRealAPIConfig: %v", err)
	}
	cliConfig, err := os.ReadFile(filepath.Join(home, ".config", "vault-cli", "config.yaml"))
	if err != nil {
		t.Fatalf("read vault-cli config: %v", err)
	}
	for _, want := range []string{"fixture:", "second:", "path: /tmp/p", "path: /tmp/s"} {
		if !strings.Contains(string(cliConfig), want) {
			t.Fatalf("vault-cli config missing %q", want)
		}
	}
	uiConfig, err := os.ReadFile(filepath.Join(home, ".config", "vault-ui", "config.yaml"))
	if err != nil {
		t.Fatalf("read vault-ui config: %v", err)
	}
	if !strings.Contains(string(uiConfig), "second:") {
		t.Fatalf("vault-ui config missing the second vault")
	}
}

// TestVaultAPIVersionPinsTheDefault proves the launcher pins a release tag
// unless VAULT_API_VERSION overrides it, so the suite never silently runs the
// locally installed cask.
func TestVaultAPIVersionPinsTheDefault(t *testing.T) {
	t.Setenv("VAULT_API_VERSION", "")
	if got := vaultAPIVersion(); got != defaultVaultAPIVersion {
		t.Fatalf("vaultAPIVersion() = %q, want %q", got, defaultVaultAPIVersion)
	}
	t.Setenv("VAULT_API_VERSION", "v0.81.0")
	if got := vaultAPIVersion(); got != "v0.81.0" {
		t.Fatalf("vaultAPIVersion() with override = %q, want v0.81.0", got)
	}
}
