// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"
	"testing"

	"github.com/bborbe/errors"

	"github.com/bborbe/vault-ui/pkg/pageerr"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultapiread"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// notFoundReader answers every page read the way vault-api answers a missing
// page.
type notFoundReader struct{}

func (notFoundReader) Page(_ context.Context, _, _ string) (*vaultapi.Page, error) {
	return nil, vaultapi.NotFoundError{Message: "not found"}
}

func (notFoundReader) Document(
	_ context.Context, _ string, _ vaultapi.DocumentKind, _ string,
) (*vaultapi.EntityDocument, error) {
	return nil, vaultapi.NotFoundError{Message: "not found"}
}

// TestShowEntityMapsClientNotFound proves the vault-api read feeds the route
// layer the sentinel it classifies: a client not-found becomes
// pageerr.ErrNotFound, clearFailure answers 404, and showByName reports the row
// as absent without an error.
func TestShowEntityMapsClientNotFound(t *testing.T) {
	ctx := context.Background()
	show := vaultapiread.NewGoalShow(notFoundReader{}, nil, "vault", "Goals")

	_, err := show.Execute(ctx, "", "vault", "Missing")
	if !errors.Is(err, pageerr.ErrNotFound) {
		t.Fatalf("want pageerr.ErrNotFound from the adapter, got %v", err)
	}

	httpErr, ok := clearFailure(err, "Missing").(*HTTPError)
	if !ok {
		t.Fatal("want an HTTPError from clearFailure")
	}
	if httpErr.Status != 404 {
		t.Fatalf("want 404 for a missing page, got %d", httpErr.Status)
	}

	_, found, showErr := showByName(
		ctx, show, vaultconfig.Vault{Name: "vault", Path: ""}, "Missing",
	)
	if found {
		t.Fatal("want found=false for a missing page")
	}
	if showErr != nil {
		t.Fatalf("want a nil error for a missing page, got %v", showErr)
	}
}
