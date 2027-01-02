// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

// Package e2e drives the board in a real browser against a real binary.
//
// The suite never runs automatically: it is not part of `make precommit` and
// not part of CI. `make e2e` is the only entry point, and it needs Chromium and
// a free :9090 (the binary binds the admin port unconditionally).
//
// It shares package e2e with harness.go so the specs can read the harness's
// unexported state — never split this into package e2e_test.
package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var (
	pw        *playwright.Playwright
	browser   playwright.Browser
	vaultPath string
)

func TestE2E(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Vault UI Board E2E Suite")
}

var _ = BeforeSuite(func(ctx SpecContext) {
	root, err := os.MkdirTemp("", "vault-ui-e2e-")
	Expect(err).NotTo(HaveOccurred())
	homeDir = root

	repoRoot, err := filepath.Abs("..")
	Expect(err).NotTo(HaveOccurred())

	// VAULT_UI_E2E_BINARY runs the suite against an installed or older release
	// instead of this checkout.
	if binaryPath = os.Getenv("VAULT_UI_E2E_BINARY"); binaryPath == "" {
		binaryPath = filepath.Join(root, "vault-ui")
		Expect(buildBinary(ctx, repoRoot, binaryPath)).To(Succeed(), "build failed:\n%s", procStderr)
	}

	vaultPath = filepath.Join(root, "vault")
	Expect(seedFixture(ctx, vaultPath)).To(Succeed())
	Expect(writeConfig(ctx, homeDir, vaultPath)).To(Succeed())

	Expect(startStub(ctx, vaultPath)).To(Succeed(), "fixture vault-api stub failed to start")
	port, err := freePort(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(startBinary(ctx, port)).To(Succeed(), "binary failed to start:\n%s", procStderr)

	pw, err = playwright.Run()
	Expect(err).NotTo(HaveOccurred())
	browser, err = pw.Chromium.Launch()
	Expect(err).NotTo(HaveOccurred())
})

// AfterEach restores the fixture stub if a spec left it down. Ginkgo
// randomises spec order, so a spec that simulates an outage and fails before
// its own restart would strand every spec scheduled after it with no source —
// their boards then render last-good rows that never change. Restoring here
// makes the outage a spec-local state rather than a suite-wide one.
var _ = AfterEach(func(ctx SpecContext) {
	// A spec that left the stream blocked would strand every spec after it with
	// a permanently unavailable source. Unblocking here makes a stream-only
	// outage spec-local, the same way restartStub makes a stopped stub local.
	unblockStreams()
	// A spec that left the flagged-states stub answering 503 or an unticked
	// family would strand every spec after it with no verdicts. Restoring the
	// healthy defaults makes that outage spec-local too.
	resetFlaggedStatesStub()
	// A spec that slowed the folders route to hold the Goals view loading must
	// not slow every goals read scheduled after it.
	resetStubFoldersDelay()
	armStubReconcileDelay(0)
	stubStoresFlags.Store(false)
	if stubServer == nil {
		Expect(restartStub(ctx)).To(Succeed(), "restore the fixture stub for the next spec")
	}
})

var _ = AfterSuite(func() {
	stopStub()
	stopBinary()
	if browser != nil {
		_ = browser.Close()
	}
	if pw != nil {
		_ = pw.Stop()
	}
	if homeDir != "" {
		_ = os.RemoveAll(homeDir)
	}
})

// newPage opens path on the served board with a loaded DOM.
func newPage(path string) playwright.Page {
	page, err := browser.NewPage()
	Expect(err).NotTo(HaveOccurred())
	_, err = page.Goto(baseURL+path, playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateLoad,
	})
	Expect(err).NotTo(HaveOccurred())
	return page
}
