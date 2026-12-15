// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"
	stderrors "errors"

	"github.com/bborbe/errors"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/queue"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

var _ = Describe("HTTPError preserves its cause", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("keeps a StatusError boot answer reachable through the HTTPError", func() {
		cause := errors.Wrapf(ctx, vaultapi.StatusError{Code: 503, Starting: true}, "find task")
		httpErr := newHTTPErrorFrom(cause)
		wrapped := errors.Wrapf(ctx, httpErr, "apply task write")

		Expect(queue.IsTransient(wrapped)).To(BeTrue())
		Expect(httpErr.Detail).To(Equal(cause.Error()))

		var statusErr vaultapi.StatusError
		Expect(stderrors.As(wrapped, &statusErr)).To(BeTrue())
		Expect(statusErr.Starting).To(BeTrue())
	})

	It("keeps a WriteError boot answer reachable through the HTTPError", func() {
		cause := errors.Wrapf(ctx, vaultapi.WriteError{Code: 503, Starting: true}, "patch task")
		httpErr := newHTTPErrorFrom(cause)
		wrapped := errors.Wrapf(ctx, httpErr, "apply task write")

		Expect(queue.IsTransient(wrapped)).To(BeTrue())
		Expect(httpErr.Detail).To(Equal(cause.Error()))
	})

	It("does not classify an ordinary failure as transient", func() {
		httpErr := newHTTPErrorFrom(stderrors.New("boom"))

		Expect(queue.IsTransient(httpErr)).To(BeFalse())
		Expect(httpErr.Detail).To(Equal("boom"))
	})

	It("returns nil for a nil cause", func() {
		Expect(newHTTPErrorFrom(nil)).To(BeNil())
	})
})
