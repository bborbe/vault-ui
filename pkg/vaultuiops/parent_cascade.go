// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultuiops

import (
	"context"

	"github.com/bborbe/vault-cli/pkg/ops"
)

// parentAttemptFunc completes one parent and returns the operation's result.
type parentAttemptFunc func(ctx context.Context, name string) (ops.MutationResult, error)

// cascadeParents attempts every parent in document order and returns one report
// entry per attempt. It never returns an error: a refusal is recorded, never
// propagated, so the child's outcome and the command's exit code are unaffected.
// Each raw entry is wikilink-normalised before the attempt; an entry that
// normalises to the empty string is skipped rather than attempted.
func cascadeParents(
	ctx context.Context,
	names []string,
	attempt parentAttemptFunc,
) []ops.ParentAttempt {
	attempts := make([]ops.ParentAttempt, 0, len(names))
	for _, raw := range names {
		name := normaliseGoalLink(raw)
		if name == "" {
			continue
		}
		result, err := attempt(ctx, name)
		if result.Success {
			attempts = append(attempts, ops.ParentAttempt{Name: name, Result: ops.ParentResultCompleted})
			attempts = append(attempts, result.Parents...)
			continue
		}
		attempts = append(attempts, ops.ParentAttempt{
			Name:      name,
			Result:    ops.ParentResultRefused,
			OpenItems: refusalItems(result, err),
		})
		attempts = append(attempts, result.Parents...)
	}
	return attempts
}

// refusalItems returns the items a refused attempt reports: the operation's own
// OpenItems, else its error text, else its Error field, else a fixed fallback so
// a refused entry never carries an empty list.
func refusalItems(result ops.MutationResult, err error) []string {
	if len(result.OpenItems) > 0 {
		return result.OpenItems
	}
	if err != nil {
		return []string{err.Error()}
	}
	if result.Error != "" {
		return []string{result.Error}
	}
	return []string{"refused"}
}
