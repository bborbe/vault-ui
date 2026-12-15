// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package wrapperapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// spawnCall is what the fake wrapper recorded about one spawn or message request.
type spawnCall struct {
	method      string
	path        string
	contentType string
	body        map[string]any
}

// spawnServer answers every request with status and body, recording the request
// it received.
func spawnServer(status int, body string, recorded *spawnCall) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorded.method = r.Method
		recorded.path = r.URL.EscapedPath()
		recorded.contentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		recorded.body = map[string]any{}
		_ = json.Unmarshal(raw, &recorded.body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

var _ = Describe("Client.StartSession", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("posts the spawn request and decodes the minted session", func() {
		recorded := &spawnCall{}
		srv := spawnServer(http.StatusCreated,
			`{"id":"minted-id","state":"idle","cwd":"/work","mode":"headless",`+
				`"role":"agent","started_at":"2026-12-15T10:00:00Z"}`, recorded)
		defer srv.Close()

		session, err := wrapperapi.NewClient(srv.URL, nil).StartSession(
			ctx, wrapperapi.StartSessionRequest{
				Cwd:      "/work",
				Mode:     "headless",
				Role:     "agent",
				Vault:    "Personal",
				Label:    "Task A",
				Launcher: "/s/cc-private",
			},
		)

		Expect(err).NotTo(HaveOccurred())
		Expect(recorded.method).To(Equal(http.MethodPost))
		Expect(recorded.path).To(Equal("/api/1.0/sessions"))
		Expect(recorded.contentType).To(Equal("application/json"))
		Expect(recorded.body).To(Equal(map[string]any{
			"cwd":      "/work",
			"mode":     "headless",
			"role":     "agent",
			"vault":    "Personal",
			"label":    "Task A",
			"launcher": "/s/cc-private",
		}))
		Expect(session.ID).To(Equal("minted-id"))
		Expect(session.Cwd).To(Equal("/work"))
		Expect(session.Mode).To(Equal("headless"))
		Expect(session.Role).To(Equal("agent"))
	})

	It("sends resume and omits empty optional fields", func() {
		recorded := &spawnCall{}
		srv := spawnServer(http.StatusCreated,
			`{"id":"recorded-id","state":"idle","cwd":"/work","mode":"headless","role":"manager"}`,
			recorded)
		defer srv.Close()

		session, err := wrapperapi.NewClient(srv.URL, nil).StartSession(
			ctx, wrapperapi.StartSessionRequest{
				Cwd:    "/work",
				Mode:   "headless",
				Role:   "manager",
				Vault:  "Personal",
				Label:  "Goal A",
				Resume: "recorded-id",
			},
		)

		Expect(err).NotTo(HaveOccurred())
		Expect(recorded.body).To(Equal(map[string]any{
			"cwd":    "/work",
			"mode":   "headless",
			"role":   "manager",
			"vault":  "Personal",
			"label":  "Goal A",
			"resume": "recorded-id",
		}))
		Expect(session.ID).To(Equal("recorded-id"))
	})

	It("maps a 409 onto ErrSessionLive and preserves the wrapper message", func() {
		recorded := &spawnCall{}
		srv := spawnServer(http.StatusConflict,
			`{"error":{"code":"Conflict","message":"session still running"}}`, recorded)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).StartSession(
			ctx, wrapperapi.StartSessionRequest{Cwd: "/work", Resume: "live-id"},
		)

		Expect(err).To(HaveOccurred())
		Expect(errors.Is(err, wrapperapi.ErrSessionLive)).To(BeTrue())
		Expect(err.Error()).To(ContainSubstring("session still running"))
	})
})

var _ = Describe("Client.SendMessage", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("posts the turn to the session's message route", func() {
		recorded := &spawnCall{}
		srv := spawnServer(http.StatusAccepted, `{"status":"sent"}`, recorded)
		defer srv.Close()

		err := wrapperapi.NewClient(srv.URL, nil).SendMessage(ctx, "minted-id", "do the thing")

		Expect(err).NotTo(HaveOccurred())
		Expect(recorded.method).To(Equal(http.MethodPost))
		Expect(recorded.path).To(Equal("/api/1.0/sessions/minted-id/message"))
		Expect(recorded.contentType).To(Equal("application/json"))
		Expect(recorded.body).To(Equal(map[string]any{"text": "do the thing"}))
	})

	It("does not map a 409 onto ErrSessionLive", func() {
		recorded := &spawnCall{}
		srv := spawnServer(http.StatusConflict,
			`{"error":{"code":"Conflict","message":"session \"minted-id\" is running a sequence"}}`,
			recorded)
		defer srv.Close()

		err := wrapperapi.NewClient(srv.URL, nil).SendMessage(ctx, "minted-id", "do the thing")

		Expect(err).To(HaveOccurred())
		Expect(errors.Is(err, wrapperapi.ErrSessionLive)).To(BeFalse())
		Expect(err.Error()).To(ContainSubstring("409"))
	})
})
