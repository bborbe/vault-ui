// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package wrapperapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

const sessionID = "e0930886-0843-4ca9-adfa-58819443c032"

// server returns a test server that answers every request with status and body
// and records the escaped path it received.
func server(status int, body string, received *string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if received != nil {
			*received = r.URL.EscapedPath()
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

var _ = Describe("Client", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("decodes one session", func() {
		body := `{"id":"s1","state":"generating","exit_code":3,"last_event_age_seconds":0,` +
			`"pending_turns":1,"assistant_turns":4}`
		srv := server(http.StatusOK, body, nil)
		defer srv.Close()

		session, err := wrapperapi.NewClient(srv.URL, nil).Session(ctx, sessionID)
		Expect(err).NotTo(HaveOccurred())
		Expect(session.ID).To(Equal("s1"))
		Expect(session.State).To(Equal("generating"))
		Expect(session.ExitCode).NotTo(BeNil())
		Expect(*session.ExitCode).To(Equal(3))
		Expect(session.LastEventAgeSeconds).NotTo(BeNil())
		Expect(*session.LastEventAgeSeconds).To(Equal(0))
		Expect(session.PendingTurns).To(Equal(1))
		Expect(session.AssistantTurns).To(Equal(4))
	})

	It("decodes a batched activity answer keyed by session id", func() {
		body := `{"activities":[{"session_id":"s1","last_activity":"2026-12-09T11:00:00Z"},` +
			`{"session_id":"s2","last_activity":null}]}`
		srv := server(http.StatusOK, body, nil)
		defer srv.Close()

		values, err := wrapperapi.NewClient(srv.URL, nil).ActivityBatch(ctx, []string{"s1", "s2"})
		Expect(err).NotTo(HaveOccurred())
		Expect(values).To(HaveLen(1))
		Expect(values["s1"]).To(Equal("2026-12-09T11:00:00Z"))
		Expect(values).NotTo(HaveKey("s2"))
	})

	It("posts the ids as a JSON body to the activity route", func() {
		var (
			method      string
			path        string
			contentType string
			sessions    []string
			decodeErr   error
		)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			method = r.Method
			path = r.URL.Path
			contentType = r.Header.Get("Content-Type")
			var body struct {
				Sessions []string `json:"sessions"`
			}
			decodeErr = json.NewDecoder(r.Body).Decode(&body)
			sessions = body.Sessions
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"activities":[]}`))
		}))
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).ActivityBatch(ctx, []string{"a", "b"})
		Expect(err).NotTo(HaveOccurred())
		Expect(method).To(Equal(http.MethodPost))
		Expect(path).To(Equal("/api/1.0/activity"))
		Expect(contentType).To(Equal("application/json"))
		Expect(decodeErr).NotTo(HaveOccurred())
		Expect(sessions).To(Equal([]string{"a", "b"}))
	})

	It("makes no request for an empty id list", func() {
		requests := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests++
			_, _ = w.Write([]byte(`{"activities":[]}`))
		}))
		defer srv.Close()

		values, err := wrapperapi.NewClient(srv.URL, nil).ActivityBatch(ctx, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(values).To(BeEmpty())
		Expect(requests).To(Equal(0))
	})

	It("decodes a pane", func() {
		body := `{"session_id":"s1","pane_id":"7","window_id":2,"tab_name":"work"}`
		srv := server(http.StatusOK, body, nil)
		defer srv.Close()

		pane, err := wrapperapi.NewClient(srv.URL, nil).Pane(ctx, sessionID)
		Expect(err).NotTo(HaveOccurred())
		Expect(pane.SessionID).To(Equal("s1"))
		Expect(pane.PaneID).To(Equal("7"))
		Expect(pane.WindowID).NotTo(BeNil())
		Expect(*pane.WindowID).To(Equal(2))
		Expect(pane.TabName).To(Equal("work"))
	})

	It("decodes a jump", func() {
		body := `{"session_id":"s1","pane_id":"7","activated":true}`
		srv := server(http.StatusOK, body, nil)
		defer srv.Close()

		jump, err := wrapperapi.NewClient(srv.URL, nil).Jump(ctx, sessionID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jump.SessionID).To(Equal("s1"))
		Expect(jump.PaneID).To(Equal("7"))
		Expect(jump.Activated).To(BeTrue())
	})

	It("reports a no-pane 404 from Pane as no-pane", func() {
		body := `{"error":{"code":"Not Found","message":"no-pane: session \"x\" has no pane"}}`
		srv := server(http.StatusNotFound, body, nil)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).Pane(ctx, "x")
		Expect(err).To(HaveOccurred())
		reason, ok := wrapperapi.IsNotFound(err)
		Expect(ok).To(BeTrue())
		Expect(reason).To(Equal("no-pane"))
	})

	It("reports a no-pane 404 from Jump as no-pane", func() {
		body := `{"error":{"code":"Not Found","message":"no-pane: session \"x\" has no pane"}}`
		srv := server(http.StatusNotFound, body, nil)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).Jump(ctx, "x")
		Expect(err).To(HaveOccurred())
		reason, ok := wrapperapi.IsNotFound(err)
		Expect(ok).To(BeTrue())
		Expect(reason).To(Equal("no-pane"))
	})

	It("reports an unknown-session 404 from Session as not_found", func() {
		body := `{"error":{"code":"Not Found","message":"session \"x\" not found"}}`
		srv := server(http.StatusNotFound, body, nil)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).Session(ctx, "x")
		Expect(err).To(HaveOccurred())
		reason, ok := wrapperapi.IsNotFound(err)
		Expect(ok).To(BeTrue())
		Expect(reason).To(Equal("not_found"))
	})

	It("defaults to not_found when a 404 body does not parse", func() {
		srv := server(http.StatusNotFound, "not json", nil)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).Session(ctx, "x")
		Expect(err).To(HaveOccurred())
		reason, ok := wrapperapi.IsNotFound(err)
		Expect(ok).To(BeTrue())
		Expect(reason).To(Equal("not_found"))
	})

	It("returns a plain error and no NotFoundError for a 500", func() {
		srv := server(http.StatusInternalServerError, `oops`, nil)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).Session(ctx, sessionID)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("HTTP 500"))
		_, ok := wrapperapi.IsNotFound(err)
		Expect(ok).To(BeFalse())
	})

	It("names the path and status in a non-2xx error", func() {
		body := `{"error":{"code":"Bad Gateway","message":"jump-failed: activation failed"}}`
		srv := server(http.StatusBadGateway, body, nil)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).Jump(ctx, "x")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("/api/1.0/sessions/x/jump"))
		Expect(err.Error()).To(ContainSubstring("502"))
		Expect(err.Error()).To(ContainSubstring("Bad Gateway"))
	})

	It("escapes a session id so it stays one path segment", func() {
		var received string
		srv := server(http.StatusOK, `{"session_id":"a/b"}`, &received)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).Session(ctx, "a/b")
		Expect(err).NotTo(HaveOccurred())
		Expect(received).To(Equal("/api/1.0/sessions/a%2Fb"))
	})

	It("falls back to the default base URL for a blank base URL", func() {
		Expect(wrapperapi.NewClient("", nil).BaseURL()).To(Equal(wrapperapi.DefaultBaseURL))
	})

	It("trims a trailing slash from the base URL", func() {
		Expect(wrapperapi.NewClient("http://example.test/", nil).BaseURL()).
			To(Equal("http://example.test"))
	})

	It("returns the configured base URL", func() {
		Expect(wrapperapi.NewClient("http://example.test", nil).BaseURL()).
			To(Equal("http://example.test"))
	})
})

var _ = Describe("RowState", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	DescribeTable("requests the row-state endpoint and decodes the answer",
		func(kind, expectedQuery string) {
			var (
				method string
				target string
			)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method = r.Method
				target = r.URL.RequestURI()
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"vault":"Personal","kind":"` + kind + `",` +
					`"name":"My Task","session_id":"s1","state":"live",` +
					`"session_type":"interactive","pane":"7","detail":""}`))
			}))
			defer srv.Close()

			answer, err := wrapperapi.NewClient(srv.URL, nil).RowState(
				ctx, "Personal", kind, "My Task",
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(method).To(Equal(http.MethodGet))
			Expect(target).To(Equal("/api/1.0/row-state?" + expectedQuery))
			Expect(answer.Vault).To(Equal("Personal"))
			Expect(answer.Kind).To(Equal(kind))
			Expect(answer.Name).To(Equal("My Task"))
			Expect(answer.SessionID).To(Equal("s1"))
			Expect(answer.State).To(Equal("live"))
			Expect(answer.SessionType).To(Equal("interactive"))
			Expect(answer.Pane).To(Equal("7"))
			Expect(answer.Detail).To(Equal(""))
		},
		Entry("task", "task", "kind=task&name=My+Task&vault=Personal"),
		Entry("goal", "goal", "kind=goal&name=My+Task&vault=Personal"),
		Entry("topic", "topic", "kind=topic&name=My+Task&vault=Personal"),
	)

	DescribeTable("decodes each state string verbatim",
		func(state string) {
			body := `{"vault":"Personal","kind":"task","name":"T","state":"` + state + `"}`
			srv := server(http.StatusOK, body, nil)
			defer srv.Close()

			answer, err := wrapperapi.NewClient(srv.URL, nil).RowState(
				ctx, "Personal", "task", "T",
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(answer.State).To(Equal(state))
		},
		Entry("no session", "no session"),
		Entry("starting", "starting"),
		Entry("live", "live"),
		Entry("closing", "closing"),
		Entry("unknown", "unknown"),
	)

	It("returns an error for a non-2xx answer", func() {
		srv := server(http.StatusBadRequest, `{"error":{"code":"Bad Request","message":"bad kind"}}`, nil)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).RowState(ctx, "Personal", "bogus", "T")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("400"))
	})
})

var _ = Describe("RowStates", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("posts the rows and decodes the answers in request order", func() {
		var (
			method      string
			path        string
			contentType string
			queries     []wrapperapi.RowStateQuery
			decodeErr   error
		)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			method = r.Method
			path = r.URL.Path
			contentType = r.Header.Get("Content-Type")
			var body struct {
				Rows []wrapperapi.RowStateQuery `json:"rows"`
			}
			decodeErr = json.NewDecoder(r.Body).Decode(&body)
			queries = body.Rows
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"rows":[` +
				`{"vault":"Personal","kind":"task","name":"One","state":"live",` +
				`"session_type":"interactive","pane":"7"},` +
				`{"vault":"Personal","kind":"goal","name":"Two","state":"closing"},` +
				`{"vault":"Personal","kind":"topic","name":"Three","state":"unknown","detail":"boom"}]}`))
		}))
		defer srv.Close()

		answers, err := wrapperapi.NewClient(srv.URL, nil).RowStates(ctx,
			[]wrapperapi.RowStateQuery{
				{Vault: "Personal", Kind: "task", Name: "One"},
				{Vault: "Personal", Kind: "goal", Name: "Two"},
				{Vault: "Personal", Kind: "topic", Name: "Three"},
			},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(method).To(Equal(http.MethodPost))
		Expect(path).To(Equal("/api/1.0/row-states"))
		Expect(contentType).To(Equal("application/json"))
		Expect(decodeErr).NotTo(HaveOccurred())
		Expect(queries).To(Equal([]wrapperapi.RowStateQuery{
			{Vault: "Personal", Kind: "task", Name: "One"},
			{Vault: "Personal", Kind: "goal", Name: "Two"},
			{Vault: "Personal", Kind: "topic", Name: "Three"},
		}))
		Expect(answers).To(HaveLen(3))
		Expect(answers[0].State).To(Equal("live"))
		Expect(answers[0].SessionType).To(Equal("interactive"))
		Expect(answers[0].Pane).To(Equal("7"))
		Expect(answers[1].Name).To(Equal("Two"))
		Expect(answers[1].State).To(Equal("closing"))
		Expect(answers[2].Detail).To(Equal("boom"))
	})

	It("returns an error for a non-2xx answer", func() {
		srv := server(http.StatusBadRequest, `{"error":{"code":"Bad Request","message":"bad rows"}}`, nil)
		defer srv.Close()

		_, err := wrapperapi.NewClient(srv.URL, nil).RowStates(ctx,
			[]wrapperapi.RowStateQuery{{Vault: "Personal", Kind: "task", Name: "T"}},
		)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("/api/1.0/row-states"))
		Expect(err.Error()).To(ContainSubstring("400"))
	})

	It("waits longer than the client's own timeout, which still bounds other reads", func() {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(200 * time.Millisecond)
			_, _ = w.Write([]byte(`{"rows":[{"name":"T","state":"live"}]}`))
		}))
		defer srv.Close()
		client := wrapperapi.NewClient(srv.URL, &http.Client{Timeout: 50 * time.Millisecond})

		answers, err := client.RowStates(ctx,
			[]wrapperapi.RowStateQuery{{Vault: "Personal", Kind: "task", Name: "T"}},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(answers).To(HaveLen(1))
		_, err = client.Session(ctx, "s1")
		Expect(err).To(HaveOccurred())
	})

	It("makes no request for an empty row list", func() {
		requests := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests++
			_, _ = w.Write([]byte(`{"rows":[]}`))
		}))
		defer srv.Close()

		answers, err := wrapperapi.NewClient(srv.URL, nil).RowStates(ctx, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(answers).To(BeEmpty())
		Expect(requests).To(Equal(0))
	})
})

var _ = Describe("ConfigFromEnv", func() {
	It("returns the default when CLAUDE_WRAPPER_URL is unset", func() {
		GinkgoT().Setenv("CLAUDE_WRAPPER_URL", "")
		Expect(wrapperapi.ConfigFromEnv()).To(Equal(wrapperapi.DefaultBaseURL))
	})

	It("returns CLAUDE_WRAPPER_URL when set", func() {
		GinkgoT().Setenv("CLAUDE_WRAPPER_URL", "http://wrapper.test:9999")
		Expect(wrapperapi.ConfigFromEnv()).To(Equal("http://wrapper.test:9999"))
	})
})
