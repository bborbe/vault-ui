// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// A flag click counts as landed only once the read-back names the flag's writer,
// so every kind must carry it.
var _ = Describe("RunningRead", func() {
	It("serves running, mode and the flag's writer for a task, a goal and a topic", func() {
		mode := "headless"
		h := newHarness(item("Row"))
		h.source = vaultapi.NewSourceFromData(
			[]vaultapi.Task{{
				Title: "Row", Vault: vault.VaultName, Status: "in_progress",
				Running: true, RunningSet: true, Mode: &mode, FlagSetBy: "operator",
			}},
			[]vaultapi.Goal{{
				Title: "Row", Vault: vault.VaultName, Status: "in_progress",
				Running: true, RunningSet: true, Mode: mode, FlagSetBy: "operator",
			}},
			[]vaultapi.Topic{{
				Title: "Row", Vault: vault.VaultName, Status: "in_progress",
				Running: true, RunningSet: true, Mode: mode, FlagSetBy: "operator",
			}},
			nil,
		)
		h.build()
		for _, kind := range []string{"task", "goal", "topic"} {
			row, err := h.board.RunningRead(context.Background(), vault.Name, kind, "Row")
			Expect(err).NotTo(HaveOccurred(), kind)
			Expect(row).To(Equal(api.RunningReadResponse{
				Running: true, RunningSet: true, Mode: mode, FlagSetBy: "operator",
			}), kind)
		}
	})
})
