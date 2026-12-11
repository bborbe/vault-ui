// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package sessionresolver maps a display name to the session id the board
// should bind to. The name→id map comes from claude-wrapper's liveness set —
// the registry names the wrapper spawned the sessions under — so this package
// reads no transcript and derives no harness directory. A name the wrapper does
// not list live is unresolvable here, and the caller keeps the display name
// verbatim rather than guessing.
package sessionresolver

import (
	"context"
	"regexp"

	"github.com/golang/glog"
)

var uuidRe = regexp.MustCompile(
	`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`,
)

// IsUUID reports whether value matches the 8-4-4-4-12 hex UUID format.
func IsUUID(value string) bool {
	return uuidRe.MatchString(value)
}

// ResolveSessionID maps a non-UUID display name to its real UUID using the
// wrapper's live name map. A name carried by more than one live session is
// absent from the map (the map builder omits it), so an ambiguous title is
// never bound to one of its sessions.
func ResolveSessionID(
	ctx context.Context,
	displayName string,
	liveSessionNames map[string]string,
) (string, bool) {
	sessionID, ok := liveSessionNames[displayName]
	if !ok {
		glog.V(4).Infof(
			"[SessionResolver] No live session carries the name '%s'", displayName,
		)
		return "", false
	}
	glog.V(4).Infof(
		"[SessionResolver] Resolved live '%s' -> '%s' from the wrapper liveness set",
		displayName,
		sessionID,
	)
	return sessionID, true
}
