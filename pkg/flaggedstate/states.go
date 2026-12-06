// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package flaggedstate

import (
	"context"
	"reflect"
	"sync"
	"time"

	"github.com/golang/glog"
)

// Lookup answers the board's per-row question: what is claude-wrapper's coarse
// verdict for this row, and is that verdict known? Generation advances whenever
// the verdict set changes, so a cached board body built from an older set is
// discarded.
type Lookup interface {
	// State returns claude-wrapper's verdict for the row. Known is true only for
	// a classified state (running, waiting, waiting-on-operator, broken). An
	// excluded row returns ("excluded", false) so the caller can suppress the
	// marker. An unknown, absent or unticked row returns ("", false).
	State(sessionID, vault, kind, name string) (state string, known bool)
	Generation() uint64
}

// States is a Lookup kept current by Run.
type States interface {
	Lookup
	// Refresh performs one read and reports whether the verdict set changed.
	Refresh(ctx context.Context) bool
	// Run refreshes once, then once per interval until ctx is cancelled. It never
	// returns an error: the wrapper being down only empties the verdict set.
	Run(ctx context.Context) error
}

// StatesParams carries the store's dependencies.
type StatesParams struct {
	Client Client
	// Interval is the poll period; non-positive falls back to DefaultInterval.
	Interval time.Duration
	// Changed, when set, is called after a refresh that changed the verdict set.
	Changed func()
}

// NewStates returns an empty store; it holds no verdicts until the first Refresh.
func NewStates(params StatesParams) States {
	if params.Interval <= 0 {
		params.Interval = DefaultInterval
	}
	return &states{params: params, index: map[string]rowState{}}
}

// rowState is one row's normalised verdict. state is returned verbatim for the
// excluded case so the caller can recognise it even though known is false.
type rowState struct {
	state string
	known bool
}

type states struct {
	params     StatesParams
	mu         sync.RWMutex
	index      map[string]rowState
	generation uint64
}

// Key is the join key of one row in the wrapper's own form: vault/kind/name.
func Key(vault, kind, name string) string {
	return vault + "/" + kind + "/" + name
}

// State resolves a row's verdict. The composite key is tried first, then the
// raw session id, so a row the wrapper keyed either way resolves without the
// store parsing the key. Rows from a family the wrapper has not ticked are
// never indexed, so they read as unknown.
func (s *states) State(sessionID, vault, kind, name string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if row, ok := s.index[Key(vault, kind, name)]; ok {
		return row.state, row.known
	}
	if sessionID != "" {
		if row, ok := s.index[sessionID]; ok {
			return row.state, row.known
		}
	}
	return "", false
}

func (s *states) Generation() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.generation
}

// Refresh performs one read. Only ticked families are indexed; an error leaves
// the index empty and is never returned, so the board fails open.
func (s *states) Refresh(ctx context.Context) bool {
	next := map[string]rowState{}
	families, err := s.params.Client.Families(ctx)
	if err != nil {
		// Fail-open: no wrapper, no verdicts.
		glog.V(3).Infof("[FlaggedState] cannot read claude-wrapper flagged states: %v", err)
	} else {
		for _, family := range families {
			if !family.Ticked {
				continue
			}
			for _, row := range family.Rows {
				state, known := verdict(row.State)
				next[row.Key] = rowState{state: state, known: known}
			}
		}
	}

	s.mu.Lock()
	changed := !reflect.DeepEqual(s.index, next)
	if changed {
		s.index = next
		s.generation++
	}
	s.mu.Unlock()

	if changed && s.params.Changed != nil {
		s.params.Changed()
	}
	return changed
}

// verdict normalises a wrapper row state into the store's verdict. The excluded
// state is returned verbatim with known=false so the caller can suppress it;
// every unrecognised value collapses to ("", false) and reads as unknown.
func verdict(state string) (string, bool) {
	switch state {
	case StateRunning, StateWaiting, StateWaitingOnOperator, StateBroken:
		return state, true
	case StateExcluded:
		return StateExcluded, false
	default:
		return "", false
	}
}

func (s *states) Run(ctx context.Context) error {
	s.Refresh(ctx)
	timer := time.NewTimer(s.params.Interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			s.Refresh(ctx)
			timer.Reset(s.params.Interval)
		}
	}
}
