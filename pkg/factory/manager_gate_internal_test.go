// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"

	"github.com/bborbe/vault-cli/mocks"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// managerGateFixture builds the production mutation op set over a temp vault
// holding one todo task with a parent goal — the manager gate applies only to
// a task that names a subject — and an assignee, so the success case's
// post-gate owner resolution has an owner.
func managerGateFixture() (vaultconfig.Vault, string) {
	dir := GinkgoT().TempDir()
	writeVaultFile(dir, "24 Tasks/Approve Me.md",
		"---\nstatus: todo\nphase: todo\nassignee: alice\ngoals:\n  - '[[Gate Goal]]'\n---\n# Approve Me\n")
	return vaultconfig.Vault{
		Name:        "test",
		Path:        dir,
		TasksFolder: "24 Tasks",
		GoalsFolder: "23 Goals",
	}, dir
}

var _ = Describe("mutationOpsFactory manager gate", func() {
	const approveFile = "24 Tasks/Approve Me.md"

	It("refuses an approval when no manager resolves", func() {
		vault, dir := managerGateFixture()
		resolver := &mocks.ManagerResolver{}
		resolver.LiveManagerForGoalReturns("", false, nil)
		before := vaultFileContent(dir, approveFile)

		_, err := mutationOpsFactory(vault, resolver).Approve.Execute(
			context.Background(), dir, "Approve Me", vault.Name, "operator", "", "",
		)

		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("resolves no manager"))
		Expect(vaultFileContent(dir, approveFile)).To(Equal(before))
	})

	It("writes manager_at_approval when a manager resolves", func() {
		vault, dir := managerGateFixture()
		resolver := &mocks.ManagerResolver{}
		resolver.LiveManagerForGoalReturns("Goal Manager", true, nil)

		_, err := mutationOpsFactory(vault, resolver).Approve.Execute(
			context.Background(), dir, "Approve Me", vault.Name, "operator", "", "",
		)

		Expect(err).NotTo(HaveOccurred())
		content := vaultFileContent(dir, approveFile)
		Expect(content).To(ContainSubstring("manager_at_approval: Goal Manager"))
		Expect(content).To(ContainSubstring("approved_by: operator"))
	})
})
