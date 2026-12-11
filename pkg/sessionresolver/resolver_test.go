// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package sessionresolver_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/sessionresolver"
)

var _ = Describe("IsUUID", func() {
	It("accepts a canonical UUID in either case", func() {
		Expect(sessionresolver.IsUUID("02b9b907-f905-4bbb-a0d8-8ec536d5366d")).To(BeTrue())
		Expect(sessionresolver.IsUUID("02B9B907-F905-4BBB-A0D8-8EC536D5366D")).To(BeTrue())
	})

	It("rejects a display name and a malformed id", func() {
		Expect(sessionresolver.IsUUID("Fleet Manager")).To(BeFalse())
		Expect(sessionresolver.IsUUID("")).To(BeFalse())
		Expect(sessionresolver.IsUUID("02b9b907-f905-4bbb-a0d8-8ec536d5366")).To(BeFalse())
	})
})

var _ = Describe("ResolveSessionID", func() {
	ctx := context.Background()

	It("resolves a name the wrapper lists live", func() {
		sessionID, ok := sessionresolver.ResolveSessionID(
			ctx,
			"Attention Board Carries No Agent-Doable Done Cards",
			map[string]string{
				"Attention Board Carries No Agent-Doable Done Cards": "1b006db5-44a7-4a6a-912d-099b7c8d36c6",
			},
		)
		Expect(ok).To(BeTrue())
		Expect(sessionID).To(Equal("1b006db5-44a7-4a6a-912d-099b7c8d36c6"))
	})

	It("refuses a name no live session carries", func() {
		sessionID, ok := sessionresolver.ResolveSessionID(
			ctx,
			"Released Session",
			map[string]string{"Other": "1b006db5-44a7-4a6a-912d-099b7c8d36c6"},
		)
		Expect(ok).To(BeFalse())
		Expect(sessionID).To(BeEmpty())
	})

	It("refuses an ambiguous name, which the map builder omits", func() {
		sessionID, ok := sessionresolver.ResolveSessionID(
			ctx,
			"Shared Title",
			map[string]string{},
		)
		Expect(ok).To(BeFalse())
		Expect(sessionID).To(BeEmpty())
	})

	It("refuses when the wrapper could not be read", func() {
		sessionID, ok := sessionresolver.ResolveSessionID(ctx, "Anything", nil)
		Expect(ok).To(BeFalse())
		Expect(sessionID).To(BeEmpty())
	})
})
