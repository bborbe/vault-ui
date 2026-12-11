// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"
	"testing"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/storage"
)

func TestClearFailureKeepsNotFoundForAMissingTask(t *testing.T) {
	httpErr, ok := clearFailure(
		errors.Wrap(context.Background(), storage.ErrNotFound, "clear"), "Some Task",
	).(*HTTPError)
	if !ok {
		t.Fatal("want an HTTPError")
	}
	if httpErr.Status != 404 {
		t.Fatalf("want 404 for a genuine miss, got %d", httpErr.Status)
	}
	if httpErr.Detail != "Task not found: Some Task" {
		t.Fatalf("unexpected detail %q", httpErr.Detail)
	}
}

func TestClearFailureCarriesTheRealCause(t *testing.T) {
	cause := errors.Errorf(context.Background(), "vault-api write refused: status 400 unknown_field")
	httpErr, ok := clearFailure(cause, "Some Task").(*HTTPError)
	if !ok {
		t.Fatal("want an HTTPError")
	}
	if httpErr.Status != 500 {
		t.Fatalf("want 500 for a non-miss failure, got %d", httpErr.Status)
	}
	if httpErr.Detail == "Task not found: Some Task" {
		t.Fatal("a non-miss failure must not be reported as Task not found")
	}
	if httpErr.Detail != cause.Error() {
		t.Fatalf("want the real cause %q, got %q", cause.Error(), httpErr.Detail)
	}
}
