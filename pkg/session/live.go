// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package session

import (
	"context"

	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// LiveIDs is the board's live-session source. It replaces NewPSScanner as the
// source of the live ids the classifier's third signal consults: rather than
// reading a `ps` table and matching `--resume`/`--session-id` rows, it asks
// claude-wrapper which sessions are running. The wrapper does not distinguish a
// resumed process from a launched one, so this set is what the `ps` cross-check
// used to approximate; the distinction was dropped deliberately, not by
// accident.
//
// known is false when the source could not be reached or answered non-2xx. An
// unknown source returns an empty, non-nil slice with known == false, so a
// caller can keep the previous live ids rather than read the empty set as
// "nothing is live". known is not ClassifyParams.LiveIDsUnknown: that flag
// belongs to the attention-store read and gates the store-authority branch, and
// a caller must not map this one onto it.
type LiveIDs interface {
	// LiveSessionIDs returns the live session ids and whether the answer is
	// authoritative. The slice is never nil.
	LiveSessionIDs(ctx context.Context) (ids []string, known bool)
}

// NewWrapperLiveIDs returns a LiveIDs backed by claude-wrapper's liveness
// endpoint. A wrapper error is logged at debug and reported as unknown with an
// empty, non-nil slice, never as "nothing is live".
func NewWrapperLiveIDs(client wrapperapi.Client) LiveIDs {
	return &wrapperLiveIDs{client: client}
}

type wrapperLiveIDs struct {
	client wrapperapi.Client
}

// LiveSessionIDs reads the wrapper's liveness set and keeps the entries whose
// verdict is live. The verdict is the `liveness` field alone: a live entry with
// no pid and no heartbeat is still live.
func (w *wrapperLiveIDs) LiveSessionIDs(ctx context.Context) ([]string, bool) {
	entries, err := w.client.Liveness(ctx)
	if err != nil {
		// A wrapper outage is the whole liveness signal going unknown, which the
		// board reports as "cannot tell" — worth a warning, not a debug line.
		glog.Warningf("[Session] Cannot read wrapper liveness: %v", err)
		return []string{}, false
	}
	ids := []string{}
	for _, entry := range entries {
		if entry.Liveness == wrapperapi.LivenessLive {
			ids = append(ids, entry.SessionID)
		}
	}
	return ids, true
}

// NewWrapperLiveNames returns a live-name source backed by claude-wrapper's
// liveness endpoint. It maps a live session's name to its id, which is what the
// cleanup sweep's title-based re-bind needs; the ids-only LiveIDs source cannot
// answer that question. A name carried by more than one live session is omitted,
// because an ambiguous title must never bind a card to one of them.
//
// The second result reports whether the read answered. A wrapper error yields an
// empty, non-nil map with false — "cannot tell", never "no session carries that
// name": the sweep must retain on an outage, exactly as the UUID path does, or a
// liveness failure would clear every display-name binding.
func NewWrapperLiveNames(client wrapperapi.Client) func(ctx context.Context) (map[string]string, bool) {
	return func(ctx context.Context) (map[string]string, bool) {
		entries, err := client.Liveness(ctx)
		if err != nil {
			glog.V(4).Infof("[Session] Cannot read wrapper liveness: %v", err)
			return map[string]string{}, false
		}
		byName := map[string][]string{}
		for _, entry := range entries {
			if entry.Liveness != wrapperapi.LivenessLive || entry.Name == "" {
				continue
			}
			byName[entry.Name] = append(byName[entry.Name], entry.SessionID)
		}
		names := make(map[string]string, len(byName))
		for name, ids := range byName {
			if len(ids) == 1 {
				names[name] = ids[0]
			}
		}
		return names, true
	}
}
