// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package sessionresolver_test

import (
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
