// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Client task list reads", func() {
	It("sends the tasks path, repeated status params and an RFC3339 updated_since", func() {
		var got url.Values
		var gotPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.Query()
			gotPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[]}`))
		}))
		defer server.Close()

		_, err := New(Config{BaseURL: server.URL}).ListTaskEnvelope(
			context.Background(),
			url.Values{
				"status":        {"todo", "next", "in_progress"},
				"updated_since": {"2026-12-02T04:00:00Z"},
			},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotPath).To(Equal("/api/v1/tasks"))
		Expect(got["status"]).To(Equal([]string{"todo", "next", "in_progress"}))
		parsed, err := time.Parse(time.RFC3339, got.Get("updated_since"))
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed).To(Equal(time.Date(2026, time.December, 2, 4, 0, 0, 0, time.UTC)))
	})

	It("forwards a fields query parameter verbatim to the server", func() {
		var got url.Values
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.Query()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[]}`))
		}))
		defer server.Close()

		const fields = "title,status,assignee,claude_session_id"
		_, err := New(Config{BaseURL: server.URL}).ListTaskEnvelope(
			context.Background(),
			url.Values{"fields": {fields}},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Get("fields")).To(Equal(fields))
	})

	It("refuses a redirect to a different host", func() {
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"items":[]}`))
		}))
		defer target.Close()
		origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL, http.StatusFound)
		}))
		defer origin.Close()

		_, err := New(Config{BaseURL: origin.URL}).ListTasks(
			context.Background(), url.Values{"status": {"todo"}},
		)
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("Client assignee reads", func() {
	It("sends repeated vault params and decodes the list", func() {
		var gotPath string
		var gotVaults []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotVaults = r.URL.Query()["vault"]
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"named":["alice","bob"],"has_unassigned":true}`))
		}))
		defer server.Close()

		list, err := New(Config{BaseURL: server.URL}).ListAssignees(
			context.Background(), []string{"personal", "work"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotPath).To(Equal("/api/v1/assignees"))
		// Repeated `vault` parameters, never one comma-joined value.
		Expect(gotVaults).To(Equal([]string{"personal", "work"}))
		Expect(list).To(Equal(AssigneeList{
			Named:         []string{"alice", "bob"},
			HasUnassigned: true,
		}))
	})
})

var _ = Describe("Client running fields", func() {
	It("decodes running and running_set on task, goal and topic items", func() {
		cases := []struct {
			name       string
			payload    string
			wantRun    bool
			wantRunSet bool
		}{
			{"running true", `{"running":true,"running_set":true}`, true, true},
			{"running false explicit", `{"running":false,"running_set":true}`, false, true},
			{"running absent", `{"running":false,"running_set":false}`, false, false},
		}
		for _, tc := range cases {
			var task Task
			Expect(json.Unmarshal([]byte(tc.payload), &task)).To(Succeed())
			Expect(task.Running).To(Equal(tc.wantRun), "task %s", tc.name)
			Expect(task.RunningSet).To(Equal(tc.wantRunSet), "task %s", tc.name)

			var goal Goal
			Expect(json.Unmarshal([]byte(tc.payload), &goal)).To(Succeed())
			Expect(goal.Running).To(Equal(tc.wantRun), "goal %s", tc.name)
			Expect(goal.RunningSet).To(Equal(tc.wantRunSet), "goal %s", tc.name)

			var topic Topic
			Expect(json.Unmarshal([]byte(tc.payload), &topic)).To(Succeed())
			Expect(topic.Running).To(Equal(tc.wantRun), "topic %s", tc.name)
			Expect(topic.RunningSet).To(Equal(tc.wantRunSet), "topic %s", tc.name)
		}
	})
})

var _ = Describe("Client page reads", func() {
	It("decodes a page and sends the vault name", func() {
		var gotVault, gotPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotVault = r.URL.Query().Get("vault")
			gotPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"vault":"private-personal",
				"path":"Alpha.md",
				"name":"Alpha",
				"content":"page body",
				"links":{"Beta":"Beta.md"},
				"embeds":{"Gamma":"gamma body"}
			}`))
		}))
		defer server.Close()

		client := New(Config{BaseURL: server.URL})
		page, err := client.Page(context.Background(), "private-personal", "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(gotPath).To(Equal("/api/v1/pages/Alpha.md"))
		Expect(gotVault).To(Equal("private-personal"))
		Expect(page.Name).To(Equal("Alpha"))
		Expect(page.Content).To(Equal("page body"))
		Expect(page.Links).To(Equal(map[string]string{"Beta": "Beta.md"}))
		Expect(page.Embeds).To(Equal(map[string]string{"Gamma": "gamma body"}))
	})

	It("omits the vault query when the name is empty", func() {
		var rawQuery string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rawQuery = r.URL.RawQuery
			_, _ = w.Write([]byte(`{"name":"Alpha"}`))
		}))
		defer server.Close()

		_, err := New(Config{BaseURL: server.URL}).Page(context.Background(), "", "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(rawQuery).To(BeEmpty())
	})

	It("decodes backlinks and sends the vault name", func() {
		var gotVault, gotPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotVault = r.URL.Query().Get("vault")
			gotPath = r.URL.Path
			_, _ = w.Write([]byte(`{"vault":"private-personal","path":"Alpha.md","name":"Alpha","backlinks":[{"path":"24 Goals/Links.md","name":"Links"}]}`))
		}))
		defer server.Close()

		links, err := New(Config{BaseURL: server.URL}).Backlinks(
			context.Background(), "private-personal", "Alpha.md",
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotPath).To(Equal("/api/v1/pages/Alpha.md/backlinks"))
		Expect(gotVault).To(Equal("private-personal"))
		Expect(links).To(Equal([]Backlink{{Path: "24 Goals/Links.md", Name: "Links"}}))
	})

	It("maps a 404 to the typed not-found", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))
		}))
		defer server.Close()

		_, err := New(Config{BaseURL: server.URL}).Page(context.Background(), "v", "Missing.md")
		Expect(err).To(HaveOccurred())
		var notFound NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeTrue())
	})

	It("returns a plain error for a non-404 failure", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer server.Close()

		_, err := New(Config{BaseURL: server.URL}).Page(context.Background(), "v", "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeFalse())
	})

	It("escapes the path per segment and preserves the slashes", func() {
		var escapedPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			escapedPath = r.URL.EscapedPath()
			_, _ = w.Write([]byte(`{"name":"Some Goal"}`))
		}))
		defer server.Close()

		_, err := New(Config{BaseURL: server.URL}).Page(
			context.Background(), "v", "24 Goals/Some Goal.md",
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(escapedPath).To(Equal("/api/v1/pages/24%20Goals/Some%20Goal.md"))
	})
})
