// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/mocks"
	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/index"
	"github.com/bborbe/vault-cli/pkg/storage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

var _ = Describe("cleanup ops through the page index", func() {
	It("lists each folder once and reads no page file on a warm pass", func() {
		dir := GinkgoT().TempDir()
		writeVaultFile(dir, "24 Tasks/Task A.md", "---\nstatus: next\nassignee: alice\n---\n# Task A\n")
		writeVaultFile(dir, "23 Goals/Goal A.md", "---\nstatus: in_progress\n---\n# Goal A\n")

		realLister := index.NewDirectoryLister()
		lister := &mocks.IndexDirectoryLister{}
		lister.ListFilesCalls(
			func(ctx context.Context, vaultPath, pagesDir string) ([]index.FileEntry, error) {
				return realLister.ListFiles(ctx, vaultPath, pagesDir)
			},
		)

		realStorage := storage.NewPageStorage(storage.DefaultConfig())
		pageStore := &mocks.PageStorage{}
		pageStore.ReadPageCalls(
			func(ctx context.Context, vaultPath, pagesDir, name string) (*domain.Page, error) {
				return realStorage.ReadPage(ctx, vaultPath, pagesDir, name)
			},
		)

		pageIndex := index.NewPageIndex(
			index.NewPageReader(pageStore),
			lister,
			libtime.NewCurrentDateTime(),
			libtime.NewWaiterDuration(),
			NewPageIndexMetrics(),
		)

		resolved := vaultconfig.Vault{
			Name: "test", Path: dir, TasksFolder: "24 Tasks", GoalsFolder: "23 Goals",
		}
		ops := cleanupOpsFor(resolved, pageIndex)

		// Cold pass: one folder listing and one page read per folder.
		tasks, err := ops.ListTasks(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(tasks).To(HaveLen(1))
		goals, err := ops.ListGoals(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(goals).To(HaveLen(1))
		Expect(lister.ListFilesCallCount()).To(Equal(2))
		Expect(pageStore.ReadPageCallCount()).To(Equal(2))

		// Warm pass: the index serves both folders from its snapshots, so no
		// folder is listed again and no page file is read.
		_, err = ops.ListTasks(context.Background())
		Expect(err).NotTo(HaveOccurred())
		_, err = ops.ListGoals(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(lister.ListFilesCallCount()).To(Equal(2))
		Expect(pageStore.ReadPageCallCount()).To(Equal(2))
	})
})
