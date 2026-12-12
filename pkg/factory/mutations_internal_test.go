// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/storage"

	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// resolvedVault builds a vaultconfig.Vault the way Load does, from a vault-cli
// entry that declares dailyDir, so a spec covers both hops of the mapping:
// vault-cli entry → vaultconfig.Vault → config.Vault.
func resolvedVault(dailyDir string) (vaultconfig.Vault, string) {
	vaultPath := GinkgoT().TempDir()
	Expect(os.MkdirAll(filepath.Join(vaultPath, "25 Tasks"), 0o755)).To(Succeed())
	resolved, ok := vaultconfig.BuildVaultConfig(
		"personal",
		&config.Vault{
			Name:     "personal",
			Path:     vaultPath,
			TasksDir: "25 Tasks",
			DailyDir: dailyDir,
		},
		"personal",
		"vault-cli",
	)
	Expect(ok).To(BeTrue())
	return resolved, vaultPath
}

var _ = Describe("vaultCLIConfig", func() {
	It("carries the declared daily_dir into the config the ops read", func() {
		vault, _ := resolvedVault("60 Periodic Notes/Daily")

		Expect(vaultCLIConfig(vault).GetDailyDir()).To(Equal("60 Periodic Notes/Daily"))
	})

	It("keeps vault-cli's default when the vault declares no daily_dir", func() {
		vault, _ := resolvedVault("")

		Expect(vaultCLIConfig(vault).GetDailyDir()).To(Equal("Daily Notes"))
	})

	It("reads the page from the configured daily directory, not the default", func() {
		vault, vaultPath := resolvedVault("60 Periodic Notes/Daily")
		pageDir := filepath.Join(vaultPath, "60 Periodic Notes/Daily")
		Expect(os.MkdirAll(pageDir, 0o755)).To(Succeed())
		Expect(os.WriteFile(
			filepath.Join(pageDir, "2026-12-12.md"),
			[]byte("## Must\n\n- [ ] [[Task A]]\n"),
			0o600,
		)).To(Succeed())

		store := storage.NewDailyNoteStorage(
			storage.NewConfigFromVault(vaultCLIConfig(vault)),
		)
		content, err := store.ReadDailyNote(context.Background(), vaultPath, "2026-12-12")

		Expect(err).NotTo(HaveOccurred())
		Expect(content).To(ContainSubstring("[[Task A]]"))
		Expect(filepath.Join(vaultPath, "Daily Notes")).NotTo(BeADirectory())
	})
})
