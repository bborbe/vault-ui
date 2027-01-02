// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// This file carries no build tag on purpose: everything here needs no browser,
// so `make precommit` compiles and tests it. The spec that drives it carries
// `//go:build e2e`.

package e2e

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/bborbe/errors"
	"github.com/golang/glog"
)

// defaultVaultAPIVersion is the vault-api release the real-API scenarios run
// against. It is pinned on purpose: the launcher builds that tag instead of
// using the binary installed on the machine, so the suite cannot silently test
// whatever cask happens to be installed. Override it with VAULT_API_VERSION
// (the red run against v0.81.0 sets it) or point VAULT_API_BIN at a prebuilt
// binary. v0.84.0 is the first release whose TaskItem serves `running_set`,
// which the board's `fields=` projection now names; v0.81.1 refuses the poll
// with 400 unknown_field.
const defaultVaultAPIVersion = "v0.100.0"

// realAPIGoalID and realAPITopicID are the same ids in both fixture vaults:
// the scenario proves a write aimed at the second vault leaves the primary's
// same-id page byte-identical.
const (
	realAPIGoalID  = "11111111-1111-4111-8111-111111111111"
	realAPITopicID = "33333333-3333-4333-8333-333333333333"
)

// vaultAPIVersion returns the version tag the launcher builds.
func vaultAPIVersion() string {
	if version := strings.TrimSpace(os.Getenv("VAULT_API_VERSION")); version != "" {
		return version
	}
	return defaultVaultAPIVersion
}

// installVaultAPI returns the path to a vault-api binary built from the pinned
// tag. A VAULT_API_BIN override is used as-is, so a red/green comparison can
// pass a prebuilt binary. The build goes through
// `go install github.com/bborbe/vault-api@<version>` into binDir — never the
// installed cask.
func installVaultAPI(ctx context.Context, version, binDir string) (string, error) {
	if override := strings.TrimSpace(os.Getenv("VAULT_API_BIN")); override != "" {
		glog.V(2).Infof("using VAULT_API_BIN=%s", override)
		return override, nil
	}
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		return "", errors.Wrap(ctx, err, "create vault-api bin dir")
	}
	cmd := exec.CommandContext(ctx, "go", "install", "github.com/bborbe/vault-api@"+version)
	cmd.Dir = binDir
	cmd.Env = append(os.Environ(),
		"GOBIN="+binDir,
		// vault-markdown is public but proxy.golang.org still serves a cached
		// "not found" for it; fetch it straight from GitHub, like the Makefile.
		"GOPRIVATE=github.com/bborbe/vault-markdown",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", errors.Wrapf(ctx, err, "go install vault-api@%s: %s",
			version, tail(string(output), 2000))
	}
	binary := filepath.Join(binDir, "vault-api")
	glog.V(2).Infof("built vault-api %s -> %s", version, binary)
	return binary, nil
}

// seedRealAPIFixture writes the two vaults the real vault-api serves: the
// primary ("fixture") and the non-primary ("second"). Both carry a goal and a
// topic with the same id, so a write aimed at the second vault has a same-id
// page in the primary to leave untouched. The "second" vault also carries a
// goal only it holds.
func seedRealAPIFixture(ctx context.Context, primaryPath, secondPath string) error {
	for _, root := range []string{primaryPath, secondPath} {
		for _, dir := range []string{"25 Tasks", "24 Goals", "23 Topics"} {
			select {
			case <-ctx.Done():
				return errors.Wrap(ctx, ctx.Err(), "seed real-api fixture")
			default:
			}
			if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
				return errors.Wrapf(ctx, err, "create %s/%s", root, dir)
			}
		}
	}
	files := map[string]string{
		filepath.Join(primaryPath, "24 Goals", "Shared Goal.md"):   realAPIPage("goal", "Shared Goal", realAPIGoalID, "primary copy"),
		filepath.Join(secondPath, "24 Goals", "Shared Goal.md"):    realAPIPage("goal", "Shared Goal", realAPIGoalID, "second copy"),
		filepath.Join(secondPath, "24 Goals", "Second Goal.md"):    realAPIPage("goal", "Second Goal", "22222222-2222-4222-8222-222222222222", "second vault only"),
		filepath.Join(primaryPath, "23 Topics", "Shared Topic.md"): realAPIPage("topic", "Shared Topic", realAPITopicID, "primary copy"),
		filepath.Join(secondPath, "23 Topics", "Shared Topic.md"):  realAPIPage("topic", "Shared Topic", realAPITopicID, "second copy"),
	}
	for path, body := range files {
		select {
		case <-ctx.Done():
			return errors.Wrap(ctx, ctx.Err(), "seed real-api fixture")
		default:
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			return errors.Wrapf(ctx, err, "write %s", path)
		}
	}
	return nil
}

// realAPIPage renders a minimal goal or topic page carrying an identifier, so
// vault-api addresses it by id and the same id can live in both vaults.
func realAPIPage(kind, title, id, note string) string {
	return fmt.Sprintf(`---
page_type: %s
status: in_progress
%s_identifier: %s
created_date: "2026-11-13"
---
Tags: [[%s]]

---

%s (%s), written by the e2e fixture.
`, kind, kind, id, kind, title, note)
}

// writeRealAPIConfig writes the vault-ui and vault-cli config halves the
// real-API board reads, under its own HOME so the stub-backed suite's config
// stays untouched. The vault-cli half is also passed to vault-api as
// --vault-cli-config, so both processes read the same two vaults.
func writeRealAPIConfig(ctx context.Context, homeDir, primaryPath, secondPath string) error {
	vaultCLIDir := filepath.Join(homeDir, ".config", "vault-cli")
	if err := os.MkdirAll(vaultCLIDir, 0o750); err != nil {
		return errors.Wrap(ctx, err, "create vault-cli config dir")
	}
	vaultCLI := fmt.Sprintf(`current_user: e2e
vaults:
  fixture:
    name: fixture
    path: %s
    tasks_dir: 25 Tasks
    goals_dir: 24 Goals
    topics_dir: 23 Topics
  second:
    name: second
    path: %s
    tasks_dir: 25 Tasks
    goals_dir: 24 Goals
    topics_dir: 23 Topics
`, primaryPath, secondPath)
	if err := os.WriteFile(filepath.Join(vaultCLIDir, "config.yaml"), []byte(vaultCLI), 0o600); err != nil {
		return errors.Wrap(ctx, err, "write vault-cli config")
	}

	vaultUIDir := filepath.Join(homeDir, ".config", "vault-ui")
	if err := os.MkdirAll(vaultUIDir, 0o750); err != nil {
		return errors.Wrap(ctx, err, "create vault-ui config dir")
	}
	if err := os.WriteFile(filepath.Join(vaultUIDir, "config.yaml"),
		[]byte("vaults:\n  fixture:\n  second:\n"), 0o600); err != nil {
		return errors.Wrap(ctx, err, "write vault-ui config")
	}
	return nil
}

// startRealVaultAPI launches the real vault-api binary serving the primary
// fixture vault in multi-vault local-write mode (the "second" vault attached
// from the same vault-cli config) and waits until its index serves both vaults.
func startRealVaultAPI(
	ctx context.Context, binary, vaultCLIConfig, primaryPath string, port int,
) (*exec.Cmd, error) {
	cmd := exec.Command(binary,
		"--vault-path", primaryPath,
		"--vault-name", "fixture",
		"--local-write",
		"--multi-vault",
		"--vault-cli-config", vaultCLIConfig,
		"--listen", fmt.Sprintf("127.0.0.1:%d", port),
		"--watch",
		"--stale-after", "0",
	)
	// The operator's shell may export GATEWAY_SECRET, which vault-api reads as
	// its inbound gate secret; the fixture is loopback-only and must answer the
	// board without one. GIT_REST_SECRET and KAFKA_BROKERS are cleared the same
	// way, so no remote credential or event producer is picked up.
	cmd.Env = append(os.Environ(),
		"GATEWAY_SECRET=",
		"GIT_REST_SECRET=",
		"KAFKA_BROKERS=",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, errors.Wrap(ctx, err, "start vault-api")
	}
	glog.V(2).Infof("started vault-api pid=%d port=%d", cmd.Process.Pid, port)
	if err := waitRealVaultAPI(ctx, port); err != nil {
		stopProcess(cmd)
		return nil, errors.Wrapf(ctx, err, "wait vault-api ready: %s", tail(stderr.String(), 2000))
	}
	return cmd, nil
}

// waitRealVaultAPI polls /readiness and then the goal list until the attached
// "second" vault's rows are served, so a spec never races the warm-up.
func waitRealVaultAPI(ctx context.Context, port int) error {
	client := &http.Client{Timeout: 2 * time.Second}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return errors.Wrap(ctx, ctx.Err(), "wait vault-api")
		}
		if statusOK(client, base+"/readiness") && goalListHasSecondVault(client, base) {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.Errorf(ctx, "vault-api did not serve both vaults within 60s")
}

// statusOK reports whether url answers 200.
func statusOK(client *http.Client, url string) bool {
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// goalListHasSecondVault reports whether the multi-vault goal list carries a
// row from the attached "second" vault.
func goalListHasSecondVault(client *http.Client, base string) bool {
	resp, err := client.Get(base + "/api/v1/goals")
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false
	}
	return resp.StatusCode == http.StatusOK && strings.Contains(string(body), `"vault":"second"`)
}

// startRealAPIBoard launches a second vault-ui binary on its own HOME, on free
// ports, pointed at the real vault-api. The first board stays on the stub so
// the existing scenarios keep their knobs.
func startRealAPIBoard(
	ctx context.Context, home, vaultAPIURL, wrapperURL string,
) (*exec.Cmd, string, error) {
	port, err := freePort(ctx)
	if err != nil {
		return nil, "", errors.Wrap(ctx, err, "reserve API port")
	}
	admin, err := freePort(ctx)
	if err != nil {
		return nil, "", errors.Wrap(ctx, err, "reserve admin port")
	}
	cmd := exec.Command(binaryPath)
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("VAULT_UI_LISTEN=127.0.0.1:%d", port),
		fmt.Sprintf("VAULT_UI_ADMIN_LISTEN=127.0.0.1:%d", admin),
		"HOME="+home,
		"VAULT_API_URL="+vaultAPIURL,
		"CLAUDE_WRAPPER_URL="+wrapperURL,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, "", errors.Wrap(ctx, err, "start board")
	}
	boardURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	glog.V(2).Infof("started real-API board pid=%d port=%d admin=%d",
		cmd.Process.Pid, port, admin)
	if err := waitRealBoardReady(ctx, admin, boardURL); err != nil {
		stopProcess(cmd)
		return nil, "", errors.Wrapf(ctx, err, "wait board ready: %s", tail(stderr.String(), 2000))
	}
	return cmd, boardURL, nil
}

// waitRealBoardReady polls the board's admin /readiness, then proves the API
// port serves the merged vault config.
func waitRealBoardReady(ctx context.Context, adminPort int, boardURL string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return errors.Wrap(ctx, ctx.Err(), "wait board")
		}
		if statusOK(client, fmt.Sprintf("http://127.0.0.1:%d/readiness", adminPort)) &&
			statusOK(client, boardURL+"/api/vaults") {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.Errorf(ctx, "board did not answer readiness and /api/vaults within 30s")
}

// stopProcess terminates a child process and waits for it, so no process is
// left behind after a spec or suite ends.
func stopProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}
