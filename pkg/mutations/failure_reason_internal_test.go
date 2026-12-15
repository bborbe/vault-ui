// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"
	"testing"

	"github.com/bborbe/errors"

	"github.com/bborbe/vault-ui/pkg/queue"
)

func TestFailureReasonReportsStartingTimeout(t *testing.T) {
	got := failureReason(
		errors.Wrapf(context.Background(), queue.ErrStartingTimeout, "apply task write"),
	)
	if got != "starting-timeout" {
		t.Fatalf("want starting-timeout, got %q", got)
	}
}

func TestFailureReasonKeepsHTTPErrorDetail(t *testing.T) {
	got := failureReason(&HTTPError{Status: 409, Detail: "approval_required"})
	if got != "approval_required" {
		t.Fatalf("want approval_required, got %q", got)
	}
}
