// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package standdown decides whether a row's Stop mark is still in force,
// applying the same ordering claude-supervisor's stand-down readers apply
// (`scripts/standdown-order.py`), so the board's card agrees with what the
// fleet will do with the row.
package standdown

import (
	"slices"
	"time"
)

//counterfeiter:generate -o ./mocks/standdown-order.go --fake-name StandDownOrder . Order

// Mark is the Stop mark a page carries: the page's `stopped` and `stop_date`
// plus the flag provenance the re-flag ordering compares against.
type Mark struct {
	Stopped   bool
	StopDate  string
	Flag      bool
	FlagSetBy string
	FlagSetAt string
}

// Order decides whether a page's Stop mark is in force.
type Order interface {
	// Stopped reports whether the mark is stopped and the operator has not
	// flagged the page again since.
	Stopped(mark Mark) bool
}

// NewOrder returns the Order claude-supervisor's stand-down readers apply.
func NewOrder() Order {
	return &order{}
}

// openingActors are the flag_set_by values whose flag counts as the operator's
// word. An agent-set or unattributed flag opens nothing, so it cannot lift a
// stop either.
var openingActors = []string{"operator", "legacy"}

type order struct{}

// Stopped holds the raw `stopped` mark unless the operator flagged the row
// again after stopping it: the flag must be set, set by the operator, and its
// flag_set_at must not be older than stop_date (a tie lifts the stop). A
// missing or unparseable stop_date or flag_set_at is absent evidence and keeps
// the row stopped — absent evidence never re-surfaces a retired row.
func (o *order) Stopped(mark Mark) bool {
	if !mark.Stopped {
		return false
	}
	stoppedAt, err := time.Parse(time.RFC3339Nano, mark.StopDate)
	if err != nil {
		return true
	}
	if !mark.Flag || !slices.Contains(openingActors, mark.FlagSetBy) {
		return true
	}
	flaggedAt, err := time.Parse(time.RFC3339Nano, mark.FlagSetAt)
	if err != nil {
		return true
	}
	return stoppedAt.After(flaggedAt)
}
