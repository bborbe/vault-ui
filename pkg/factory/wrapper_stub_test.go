// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"context"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// stubWrapperClient is an inert claude-wrapper client for the factory specs: it
// answers every call with an empty, successful result so no spec reaches a
// socket.
type stubWrapperClient struct{}

func (stubWrapperClient) BaseURL() string { return "stub" }

func (stubWrapperClient) Session(context.Context, string) (wrapperapi.Session, error) {
	return wrapperapi.Session{}, nil
}

func (stubWrapperClient) ActivityBatch(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (stubWrapperClient) Pane(context.Context, string) (wrapperapi.Pane, error) {
	return wrapperapi.Pane{}, nil
}

func (stubWrapperClient) Jump(context.Context, string) (wrapperapi.Jump, error) {
	return wrapperapi.Jump{}, nil
}

func (stubWrapperClient) RowState(
	context.Context, string, string, string,
) (wrapperapi.RowState, error) {
	return wrapperapi.RowState{}, nil
}

func (stubWrapperClient) RowStates(
	_ context.Context, rows []wrapperapi.RowStateQuery,
) ([]wrapperapi.RowState, error) {
	answers := make([]wrapperapi.RowState, len(rows))
	for i, row := range rows {
		answers[i] = wrapperapi.RowState{
			Vault: row.Vault, Kind: row.Kind, Name: row.Name, State: "no session",
		}
	}
	return answers, nil
}

func (stubWrapperClient) SessionTab(context.Context, string, wrapperapi.SessionTabAction) error {
	return nil
}
