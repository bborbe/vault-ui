// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package queue

import (
	"context"
	"testing"
	"time"

	"github.com/bborbe/errors"
)

func TestHoldUntilReadyExpires(t *testing.T) {
	err := holdUntilReady(context.Background(), func(context.Context) (bool, error) {
		return false, nil
	}, 50*time.Millisecond)

	if !errors.Is(err, ErrStartingTimeout) {
		t.Fatalf("want ErrStartingTimeout, got %v", err)
	}
}

func TestHoldUntilReadyIgnoresPollErrorsUntilTheBound(t *testing.T) {
	err := holdUntilReady(context.Background(), func(ctx context.Context) (bool, error) {
		return false, errors.New(ctx, "readiness unavailable")
	}, 50*time.Millisecond)

	// A poll error means "not ready yet", not "give up": the bound is the
	// backstop, so the result is the timeout rather than the poll error.
	if !errors.Is(err, ErrStartingTimeout) {
		t.Fatalf("want ErrStartingTimeout, got %v", err)
	}
}

func TestHoldUntilReadyReturnsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := holdUntilReady(ctx, func(context.Context) (bool, error) {
		return false, nil
	}, time.Minute)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if errors.Is(err, ErrStartingTimeout) {
		t.Fatal("a shutdown must not be reported as a boot timeout")
	}
}
