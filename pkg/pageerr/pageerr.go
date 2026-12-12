// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package pageerr carries vault-ui's own not-found sentinel.
//
// The pages are still read through vault-cli's storage, which is what produces
// its own not-found sentinel. Every operation a route calls passes that error
// through Translate, so the route layer can classify a missing page with
// errors.Is(err, pageerr.ErrNotFound) and without importing vault-cli's storage
// package. It lives in its own leaf package so the root vaultui package, its
// operations and its routes can all import it without a cycle.
package pageerr

import (
	"context"
	stderrors "errors"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/storage"
)

// ErrNotFound reports that the named page does not exist.
var ErrNotFound = stderrors.New("not found")

// Translate rewrites vault-cli's not-found sentinel as ErrNotFound and returns
// every other error unchanged. An operation that reads a page must pass its find
// error through it.
func Translate(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if stderrors.Is(err, storage.ErrNotFound) {
		return ErrNotFound
	}
	return errors.Wrap(ctx, err, "read page")
}
