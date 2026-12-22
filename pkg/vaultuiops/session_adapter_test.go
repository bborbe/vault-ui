// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultuiops_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bborbe/vault-ui/pkg/vaultuiops"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// stubWrapperClient records the spawn requests the adapter sends and answers
// with a fixed session id.
type stubWrapperClient struct {
	requests []wrapperapi.StartSessionRequest
	spawnErr error
}

func (c *stubWrapperClient) BaseURL() string { return "stub" }

func (c *stubWrapperClient) Sessions(context.Context) ([]wrapperapi.Session, error) {
	return nil, nil
}

func (c *stubWrapperClient) Session(context.Context, string) (wrapperapi.Session, error) {
	return wrapperapi.Session{}, nil
}

func (c *stubWrapperClient) ActivityBatch(
	context.Context, []string,
) (map[string]string, error) {
	return map[string]string{}, nil
}

func (c *stubWrapperClient) ActivityEvidence(
	context.Context, []string,
) (map[string]wrapperapi.ResumeEvidence, error) {
	return map[string]wrapperapi.ResumeEvidence{}, nil
}

func (c *stubWrapperClient) Pane(context.Context, string) (wrapperapi.Pane, error) {
	return wrapperapi.Pane{}, nil
}

func (c *stubWrapperClient) Jump(context.Context, string) (wrapperapi.Jump, error) {
	return wrapperapi.Jump{}, nil
}

func (c *stubWrapperClient) Terminate(
	context.Context, string, string,
) (wrapperapi.Terminate, error) {
	return wrapperapi.Terminate{}, nil
}

func (c *stubWrapperClient) StartSession(
	_ context.Context, req wrapperapi.StartSessionRequest,
) (wrapperapi.Session, error) {
	c.requests = append(c.requests, req)
	if c.spawnErr != nil {
		return wrapperapi.Session{}, c.spawnErr
	}
	return wrapperapi.Session{ID: "minted"}, nil
}

func (c *stubWrapperClient) SendMessage(context.Context, string, string) error { return nil }

func (c *stubWrapperClient) Liveness(context.Context) ([]wrapperapi.Liveness, error) {
	return nil, nil
}

func (c *stubWrapperClient) RowState(
	context.Context, string, string, string,
) (wrapperapi.RowState, error) {
	return wrapperapi.RowState{}, nil
}

// writeExecutable writes an executable file to dir.
func writeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

func TestWrapperSessionAdapterLauncherMapping(t *testing.T) {
	binDir := t.TempDir()
	ccX := writeExecutable(t, binDir, "cc-x")
	writeExecutable(t, binDir, "claude")
	writeExecutable(t, binDir, "my-script")
	t.Setenv("PATH", binDir)
	homeDir := t.TempDir()
	ccZ := writeExecutable(t, homeDir, "cc-z")
	t.Setenv("HOME", homeDir)

	cases := []struct {
		name     string
		launcher string
		want     string
		wantErr  bool
	}{
		{name: "bare cc name resolves via PATH", launcher: "cc-x", want: ccX},
		{name: "absolute cc path is kept", launcher: "/abs/cc-y", want: "/abs/cc-y"},
		{name: "claude runs bare claude", launcher: "claude", want: ""},
		{name: "non-cc script runs bare claude", launcher: "my-script", want: ""},
		{name: "tilde is expanded", launcher: "~/cc-z", want: ccZ},
		{name: "missing bare cc name is an error", launcher: "cc-missing", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &stubWrapperClient{}
			adapter := vaultuiops.NewWrapperSessionAdapter(client, "Personal")

			_, err := adapter.StartSession(
				context.Background(), "/cwd", "Task A", "agent", tc.launcher,
			)

			if tc.wantErr {
				if err == nil {
					t.Fatal("expected an error for a missing launcher")
				}
				if !strings.Contains(err.Error(), tc.launcher) {
					t.Fatalf("error %q does not name the launcher %q", err.Error(), tc.launcher)
				}
				wd, wdErr := os.Getwd()
				if wdErr == nil && strings.Contains(err.Error(), filepath.Join(wd, tc.launcher)) {
					t.Fatalf("error %q resolved the bare name against cwd", err.Error())
				}
				if len(client.requests) != 0 {
					t.Fatalf("spawn called %d times, want 0", len(client.requests))
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(client.requests) != 1 {
				t.Fatalf("spawn called %d times, want 1", len(client.requests))
			}
			if got := client.requests[0].Launcher; got != tc.want {
				t.Fatalf("launcher = %q, want %q", got, tc.want)
			}
		})
	}
}

// boundaryCall is what the fake wrapper recorded about one request.
type boundaryCall struct {
	method      string
	path        string
	contentType string
	body        map[string]any
}

func TestWrapperSessionAdapterBoundary(t *testing.T) {
	var recorded boundaryCall
	status := http.StatusCreated
	responseBody := `{"id":"minted-id","state":"idle","cwd":"/cwd","mode":"headless",` +
		`"role":"agent","started_at":"2026-12-15T10:00:00Z"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorded = boundaryCall{
			method:      r.Method,
			path:        r.URL.EscapedPath(),
			contentType: r.Header.Get("Content-Type"),
		}
		raw, _ := io.ReadAll(r.Body)
		recorded.body = map[string]any{}
		_ = json.Unmarshal(raw, &recorded.body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(responseBody))
	}))
	defer server.Close()

	adapter := vaultuiops.NewWrapperSessionAdapter(
		wrapperapi.NewClient(server.URL, server.Client()), "Personal",
	)

	id, err := adapter.StartSession(
		context.Background(), "/cwd", "Task A", "agent", "/abs/cc-y",
	)
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	if id != "minted-id" {
		t.Fatalf("id = %q, want minted-id", id)
	}
	if recorded.method != http.MethodPost || recorded.path != "/api/1.0/sessions" {
		t.Fatalf("request = %s %s, want POST /api/1.0/sessions", recorded.method, recorded.path)
	}
	if recorded.contentType != "application/json" {
		t.Fatalf("content type = %q, want application/json", recorded.contentType)
	}
	wantBody := map[string]any{
		"cwd":      "/cwd",
		"mode":     "headless",
		"role":     "agent",
		"vault":    "Personal",
		"label":    "Task A",
		"launcher": "/abs/cc-y",
	}
	if !equalMaps(recorded.body, wantBody) {
		t.Fatalf("start body = %v, want %v", recorded.body, wantBody)
	}

	if err := adapter.ResumeSession(
		context.Background(), "recorded-id", "/cwd", "Goal A", "manager", "/abs/cc-y",
	); err != nil {
		t.Fatalf("ResumeSession: %v", err)
	}
	wantResume := map[string]any{
		"cwd":      "/cwd",
		"mode":     "headless",
		"role":     "manager",
		"vault":    "Personal",
		"label":    "Goal A",
		"resume":   "recorded-id",
		"launcher": "/abs/cc-y",
	}
	if !equalMaps(recorded.body, wantResume) {
		t.Fatalf("resume body = %v, want %v", recorded.body, wantResume)
	}

	status = http.StatusConflict
	responseBody = `{"error":{"code":"Conflict","message":"session still running"}}`
	err = adapter.ResumeSession(
		context.Background(), "live-id", "/cwd", "Task A", "agent", "",
	)
	if err == nil {
		t.Fatal("expected a 409 error")
	}
	if !errors.Is(err, wrapperapi.ErrSessionLive) {
		t.Fatalf("error %v does not match ErrSessionLive", err)
	}
}

func equalMaps(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
