// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/format"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Main", func() {
	It("Compiles", func() {
		var err error
		_, err = gexec.Build(".", "-mod=mod", "-buildvcs=false")
		Expect(err).NotTo(HaveOccurred())
	})
})

// runVersion builds the binary with the given extra build args and runs it with
// --version. Ports 1 are privileged, so a non-root build that tried to serve
// instead of answering would fail the bind and exit non-zero — which is what
// makes the exit-0 assertion prove no listener was created. As root the bind
// would succeed, but the 10s context timeout still turns a serving build into a
// failure.
func runVersion(buildArgs ...string) (string, error) {
	dir, err := os.MkdirTemp("", "vault-ui-version-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	path := filepath.Join(dir, "vault-ui")
	args := append([]string{"build", "-mod=mod", "-buildvcs=false"}, buildArgs...)
	args = append(args, "-o", path, ".")
	if out, err := exec.Command("go", args...).CombinedOutput(); err != nil {
		return string(out), fmt.Errorf("go build: %w", err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = append(os.Environ(),
		"VAULT_UI_LISTEN=127.0.0.1:1",
		"VAULT_UI_ADMIN_LISTEN=127.0.0.1:1",
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

var _ = Describe("Version", func() {
	It("prints devel and exits 0 without binding a port when unstamped", func() {
		out, err := runVersion()
		Expect(err).NotTo(HaveOccurred(), "output: %s", out)
		Expect(out).To(Equal("devel\n"))
	})

	It("prints the stamped version when the linker sets it", func() {
		out, err := runVersion("-ldflags", "-X main.version=v9.9.9")
		Expect(err).NotTo(HaveOccurred(), "output: %s", out)
		Expect(out).To(Equal("v9.9.9\n"))
	})
})

func TestSuite(t *testing.T) {
	// Deliberately no `time.Local = time.UTC` here. That assignment writes a
	// package-level variable, and the runtime's timer goroutines read the same
	// variable through time.Now() (via time.sendTime) whenever a timer fires — so it
	// races the moment a timer lands during suite setup. The root suite has no
	// time-dependent assertion (its only spec compiles the binary), so it needs no
	// fixed zone. Suites that DO assert on local time should pin it via TZ=UTC in the
	// test environment rather than by writing this variable at runtime.
	format.TruncatedDiff = false
	RegisterFailHandler(Fail)
	suiteConfig, reporterConfig := GinkgoConfiguration()
	suiteConfig.Timeout = 60 * time.Second
	RunSpecs(t, "Main Suite", suiteConfig, reporterConfig)
}
