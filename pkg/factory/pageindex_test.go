// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"os"
	"path/filepath"
	"time"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/index"
	"github.com/bborbe/vault-cli/pkg/storage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/factory"
)

// createTestPageIndex builds the production index over a disk-backed page
// storage and the given metrics adapter.
func createTestPageIndex(metrics *factory.PageIndexMetrics) index.PageIndex {
	return factory.CreatePageIndex(
		ctx,
		storage.NewPageStorage(storage.DefaultConfig()),
		libtime.NewCurrentDateTime(),
		libtime.NewWaiterDuration(),
		metrics,
	)
}

var _ = Describe("CreatePageIndex", func() {
	It("counts the cold build's file reads and none on the warm list", func() {
		dir := GinkgoT().TempDir()
		Expect(os.MkdirAll(filepath.Join(dir, "Tasks"), 0o750)).To(Succeed())
		writeFile(dir, "Tasks/Task A.md", "---\nstatus: next\n---\n# Task A\n")

		metrics := factory.NewPageIndexMetrics()
		pageIndex := createTestPageIndex(metrics)

		pages, err := pageIndex.ListPages(ctx, dir, "Tasks")
		Expect(err).NotTo(HaveOccurred())
		Expect(pages).To(HaveLen(1))
		Expect(metrics.FileReads()).To(Equal(int64(1)))

		_, err = pageIndex.ListPages(ctx, dir, "Tasks")
		Expect(err).NotTo(HaveOccurred())
		Expect(metrics.FileReads()).To(Equal(int64(1)))
	})

	It("serves the same items as the disk-backed list op", func() {
		vaultDir := tempVault()
		writeFile(vaultDir, "Tasks/Task B.md",
			"---\nstatus: in_progress\npage_type: task\n"+
				"claude_session_id: 11111111-1111-1111-1111-111111111111\n---\n# Task B\n")

		diskSet := createOpSet(vaultDir)
		indexSet := createOpSetWithListStore(
			vaultDir, createTestPageIndex(factory.NewPageIndexMetrics()),
		)

		diskItems, err := diskSet.List.Execute(ctx, vaultDir, "test", "Tasks", nil, true, "", "")
		Expect(err).NotTo(HaveOccurred())
		indexItems, err := indexSet.List.Execute(ctx, vaultDir, "test", "Tasks", nil, true, "", "")
		Expect(err).NotTo(HaveOccurred())

		Expect(indexItems).To(Equal(diskItems))
		Expect(indexItems).To(HaveLen(2))
		Expect(indexItems[0].Name).To(Equal("Task B"))
		Expect(indexItems[0].Status).To(Equal("in_progress"))
		Expect(indexItems[0].ClaudeSessionID).
			To(Equal("11111111-1111-1111-1111-111111111111"))
		Expect(indexItems[1].Name).To(Equal("Task A"))
	})

	It("reflects a changed file once the index refreshes", func() {
		vaultDir := tempVault()
		pageIndex := createTestPageIndex(factory.NewPageIndexMetrics())
		set := createOpSetWithListStore(vaultDir, pageIndex)

		items, err := set.List.Execute(ctx, vaultDir, "test", "Tasks", nil, true, "", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(1))
		Expect(items[0].Status).To(Equal("next"))

		path := filepath.Join(vaultDir, taskFile)
		Expect(os.WriteFile(
			path,
			[]byte("---\nstatus: in_progress\npage_type: task\n---\n# Task A\n\nchanged.\n"),
			0o600,
		)).To(Succeed())
		future := time.Now().Add(2 * time.Second)
		Expect(os.Chtimes(path, future, future)).To(Succeed())

		Expect(pageIndex.Refresh(ctx, index.NewKey(vaultDir, "Tasks"))).To(Succeed())

		items, err = set.List.Execute(ctx, vaultDir, "test", "Tasks", nil, true, "", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(1))
		Expect(items[0].Status).To(Equal("in_progress"))
	})

	It("hydrates a restart from the store instead of re-reading every file", func() {
		vaultDir := tempVault()
		storePath := filepath.Join(GinkgoT().TempDir(), "page-index.bolt")
		logf := func(format string, args ...any) { GinkgoT().Logf(format, args...) }

		cold := factory.NewPageIndexMetrics()
		coldStore := index.NewBoltStore(
			ctx, storePath, index.CurrentWriterIdentity(ctx), logf, logf,
		)
		coldIndex := factory.CreatePageIndexWithStore(
			storage.NewPageStorage(storage.DefaultConfig()),
			libtime.NewCurrentDateTime(),
			libtime.NewWaiterDuration(),
			cold,
			coldStore,
		)
		coldPages, err := coldIndex.ListPages(ctx, vaultDir, "Tasks")
		Expect(err).NotTo(HaveOccurred())
		Expect(coldPages).NotTo(BeEmpty())
		Expect(cold.FileReads()).To(BeNumerically(">", 0))
		Expect(coldStore.Close()).To(Succeed())

		warm := factory.NewPageIndexMetrics()
		warmIndex := factory.CreatePageIndexWithStore(
			storage.NewPageStorage(storage.DefaultConfig()),
			libtime.NewCurrentDateTime(),
			libtime.NewWaiterDuration(),
			warm,
			index.NewBoltStore(ctx, storePath, index.CurrentWriterIdentity(ctx), logf, logf),
		)
		warmPages, err := warmIndex.ListPages(ctx, vaultDir, "Tasks")
		Expect(err).NotTo(HaveOccurred())
		Expect(warmPages).To(HaveLen(len(coldPages)))
		Expect(warm.FileReads()).To(Equal(int64(0)))
	})
})
