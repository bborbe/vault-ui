// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"

	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/bborbe/vault-cli/pkg/storage"

	"github.com/bborbe/vault-ui/pkg/pageerr"
)

// notFoundShow translates a show operation's find error into vault-ui's own
// not-found sentinel.
//
// The show verbs are still vault-cli's, so they return vault-cli's sentinel;
// the routes above them must answer 404 without importing vault-cli's storage
// package to recognise it. This wrapper is that boundary — it changes no
// behaviour, only the error's identity.
type notFoundShow struct {
	inner ops.EntityShowOperation
}

// Execute implements ops.EntityShowOperation.
func (s notFoundShow) Execute(
	ctx context.Context, vaultPath, vaultName, entityName string,
) (ops.EntityShowResult, error) {
	result, err := s.inner.Execute(ctx, vaultPath, vaultName, entityName)
	if err != nil {
		return result, pageerr.Translate(ctx, err)
	}
	return result, nil
}

// NewGoalShow returns the goal show operation, with its find error translated to
// pageerr.ErrNotFound so a route can answer 404 without a vault-cli import.
func NewGoalShow(store storage.GoalStorage) ops.EntityShowOperation {
	return notFoundShow{inner: ops.NewGoalShowOperation(store)}
}

// NewTopicShow returns the topic show operation, on the same terms as NewGoalShow.
func NewTopicShow(store storage.TopicStorage) ops.EntityShowOperation {
	return notFoundShow{inner: ops.NewTopicShowOperation(store)}
}
