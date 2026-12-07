// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

// flagOpeningActors are the flag_set_by values whose flag counts as the
// operator's word. An agent-set or unattributed flag opens nothing, so it cannot
// lift a stop either.
var flagOpeningActors = []string{"operator", "legacy"}

// stoppedNow reports whether a row's Stop mark is still in force, applying the
// same ordering claude-supervisor's stand-down readers apply
// (`scripts/standdown-order.py`), so the card agrees with what the fleet will do
// with the row.
//
// The raw `stopped` mark holds unless the operator flagged the row again after
// stopping it: the flag must be set, set by the operator, and its flag_set_at
// must not be older than stop_date (a tie lifts the stop). A missing or
// unparseable stop_date or flag_set_at is absent evidence and keeps the row
// stopped — absent evidence never re-surfaces a retired row.
func stoppedNow(stopped bool, stopDate string, flag bool, flagSetBy string, flagSetAt string) bool {
	if !stopped {
		return false
	}
	stoppedAt, ok := parseVaultDate(stopDate)
	if !ok {
		return true
	}
	if !flag || !hasString(flagOpeningActors, flagSetBy) {
		return true
	}
	flaggedAt, ok := parseVaultDate(flagSetAt)
	if !ok {
		return true
	}
	return stoppedAt.After(flaggedAt)
}
