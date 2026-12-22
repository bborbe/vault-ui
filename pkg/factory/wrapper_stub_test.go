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

func (stubWrapperClient) Sessions(context.Context) ([]wrapperapi.Session, error) {
	return nil, nil
}

func (stubWrapperClient) Session(context.Context, string) (wrapperapi.Session, error) {
	return wrapperapi.Session{}, nil
}

func (stubWrapperClient) ActivityBatch(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (stubWrapperClient) ActivityEvidence(
	context.Context, []string,
) (map[string]wrapperapi.ResumeEvidence, error) {
	return map[string]wrapperapi.ResumeEvidence{}, nil
}

func (stubWrapperClient) Pane(context.Context, string) (wrapperapi.Pane, error) {
	return wrapperapi.Pane{}, nil
}

func (stubWrapperClient) Jump(context.Context, string) (wrapperapi.Jump, error) {
	return wrapperapi.Jump{}, nil
}

func (stubWrapperClient) Liveness(context.Context) ([]wrapperapi.Liveness, error) {
	return nil, nil
}

func (stubWrapperClient) RowState(
	context.Context, string, string, string,
) (wrapperapi.RowState, error) {
	return wrapperapi.RowState{}, nil
}

func (stubWrapperClient) Terminate(
	context.Context, string, string,
) (wrapperapi.Terminate, error) {
	return wrapperapi.Terminate{}, nil
}

func (stubWrapperClient) StartSession(
	context.Context, wrapperapi.StartSessionRequest,
) (wrapperapi.Session, error) {
	return wrapperapi.Session{}, nil
}

func (stubWrapperClient) SendMessage(context.Context, string, string) error {
	return nil
}
