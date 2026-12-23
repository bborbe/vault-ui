// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"

	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

func pendingBool(v bool) *bool       { return &v }
func pendingString(v string) *string { return &v }

// sourceWithTask builds a vault-api source carrying one task in the harness
// vault, so a spec can record a pending write against it.
func sourceWithTask(name, status string) *vaultapi.Source {
	return vaultapi.NewSourceFromData(
		[]vaultapi.Task{{Title: name, Status: status, Vault: vault.VaultName}},
		nil, nil, nil,
	)
}

var _ = Describe("Read-your-writes on the task-list read path", func() {
	It("serves a pending flag on a warm snapshot read, and never reverts it", func() {
		ctx := context.Background()
		h := newHarness(item("A", func(i *ops.TaskListItem) { i.Status = "in_progress" }))
		h.source = sourceWithTask("A", "in_progress")
		h.useRealOps()

		query := board.TaskQuery{UpcomingHours: board.DefaultUpcomingHours}
		first, err := h.board.ListTasks(ctx, query)
		Expect(err).NotTo(HaveOccurred())
		Expect(first).To(HaveLen(1))
		Expect(first[0].Flag).To(BeFalse())

		// Record the write the board's flag route would: pending flag=true.
		h.source.RecordPending(vault.VaultName, vaultapi.KindTask, "A", vaultapi.PendingFields{
			Flag: pendingBool(true),
		})

		// Immediate read: the warm snapshot serves the held pre-write row, and the
		// read path overlays the pending write.
		second, err := h.board.ListTasks(ctx, query)
		Expect(err).NotTo(HaveOccurred())
		Expect(second).To(HaveLen(1))
		Expect(second[0].Flag).To(BeTrue())

		// After the rebuild publishes, the value still holds — never a false read.
		Eventually(func() bool {
			rows, err := h.board.ListTasks(ctx, query)
			Expect(err).NotTo(HaveOccurred())
			return len(rows) == 1 && rows[0].Flag
		}).Should(BeTrue())
	})

	It("applies the overlay before the filters, so a written status selects the row", func() {
		ctx := context.Background()
		h := newHarness(item("A", func(i *ops.TaskListItem) { i.Status = "in_progress" }))
		h.source = sourceWithTask("A", "in_progress")
		h.useRealOps()

		// Warm the snapshot at the pre-write status.
		_, err := h.board.ListTasks(ctx, board.TaskQuery{UpcomingHours: board.DefaultUpcomingHours})
		Expect(err).NotTo(HaveOccurred())

		h.source.RecordPending(vault.VaultName, vaultapi.KindTask, "A", vaultapi.PendingFields{
			Status: pendingString("hold"),
		})

		// A query for the written status includes the row ...
		onHold, err := h.board.ListTasks(ctx, board.TaskQuery{
			Statuses: []string{"hold"}, UpcomingHours: board.DefaultUpcomingHours,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(onHold).To(HaveLen(1))

		// ... and a query for the pre-write status drops it.
		inProgress, err := h.board.ListTasks(ctx, board.TaskQuery{
			Statuses: []string{"in_progress"}, UpcomingHours: board.DefaultUpcomingHours,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(inProgress).To(BeEmpty())
	})

	It("names an unconfirmed write by the vault name its card carries", func() {
		ctx := context.Background()
		h := newHarness(item("A", func(i *ops.TaskListItem) { i.Status = "in_progress" }))
		h.source = sourceWithTask("A", "in_progress")
		h.useRealOps()

		h.source.RecordPending(vault.VaultName, vaultapi.KindTask, "A", vaultapi.PendingFields{
			Flag: pendingBool(true),
		})

		cards, err := h.board.ListTasks(ctx, board.TaskQuery{UpcomingHours: board.DefaultUpcomingHours})
		Expect(err).NotTo(HaveOccurred())
		Expect(cards).To(HaveLen(1))
		writes, err := h.board.PendingWrites(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(writes).To(Equal([]api.PendingWriteResponse{{
			Vault: cards[0].Vault, ItemKind: "task", TaskID: "A",
		}}))
		Expect(writes[0].Vault).To(Equal(vault.Name))
	})

	It("re-renders a held body when a write is recorded, before any rebuild publishes", func() {
		var blocked atomic.Bool
		release := make(chan struct{})
		h := newHarness(item("A", func(i *ops.TaskListItem) { i.Status = "in_progress" }))
		h.source = sourceWithTask("A", "in_progress")
		h.useBlockingOps(&blocked, release)
		DeferCleanup(func() { close(release) })

		router := handler.NewTasksHandler(h.board)
		serve := func() []api.TaskResponse {
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/tasks?upcoming_hours=24", nil)
			router.ServeHTTP(recorder, req)
			Expect(recorder.Code).To(Equal(http.StatusOK))
			var decoded []api.TaskResponse
			Expect(json.Unmarshal(recorder.Body.Bytes(), &decoded)).To(Succeed())
			return decoded
		}

		// Warm the snapshot and the body.
		first := serve()
		Expect(first).To(HaveLen(1))
		Expect(first[0].Flag).To(BeFalse())

		// Arm the block, then record the write: the rebuild cannot publish.
		blocked.Store(true)
		h.source.RecordPending(vault.VaultName, vaultapi.KindTask, "A", vaultapi.PendingFields{
			Flag: pendingBool(true),
		})

		// The held body must not be served: the pending version moved the signal,
		// so the body re-renders through the overlaid read path.
		second := serve()
		Expect(second).To(HaveLen(1))
		Expect(second[0].Flag).To(BeTrue())
	})
})
