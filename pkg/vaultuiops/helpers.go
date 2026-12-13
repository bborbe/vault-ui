// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultuiops

import (
	libtime "github.com/bborbe/time"

	"github.com/bborbe/vault-cli/pkg/domain"
)

// metricsSessionIDs extracts the session ids from metrics_sessions entries.
func metricsSessionIDs(sessions []domain.MetricsSession) []string {
	ids := make([]string, 0, len(sessions))
	for _, s := range sessions {
		ids = append(ids, s.SessionID)
	}
	return ids
}

// earliestStartedAt returns the minimum StartedAt across the sessions. Callers
// guarantee a non-empty slice; an empty slice returns the zero value rather than
// panicking.
func earliestStartedAt(sessions []domain.MetricsSession) libtime.DateOrDateTime {
	if len(sessions) == 0 {
		return libtime.DateOrDateTime{}
	}
	earliest := sessions[0].StartedAt
	for _, s := range sessions[1:] {
		if s.StartedAt.Before(earliest) {
			earliest = s.StartedAt
		}
	}
	return earliest
}
