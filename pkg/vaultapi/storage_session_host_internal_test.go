// Copyright (c) 2027 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// sessionPage is the part of a task, goal or topic these specs change.
type sessionPage interface {
	ClearField(key string)
	SetField(ctx context.Context, key, value string) error
}

// freshDocumentReader serves a new copy of the page on every read, as the API does.
// A shared map would carry the change under test into the "previous" page, and the
// adapter would see nothing to send.
type freshDocumentReader map[string]any

func (r freshDocumentReader) Document(
	context.Context, string, DocumentKind, string,
) (*EntityDocument, error) {
	return &EntityDocument{Title: "Page", Frontmatter: maps.Clone(map[string]any(r))}, nil
}

// The vault library drops claude_session_host whenever claude_session_id changes
// or goes away. vault-api does the same inside the id's own request and refuses a
// DELETE of the host, so the adapter must not send one: the refusal would fail the
// whole session clear.
var _ = Describe("session host writes", func() {
	const (
		oldID = "aaaaaaaa-1111-4111-8111-111111111111"
		newID = "bbbbbbbb-2222-4222-8222-222222222222"
	)
	var requests []string

	// change applies mutate to a page read through the adapter and writes it back
	// to an API that refuses a DELETE of the host, as vault-api does.
	change := func(kind string, frontmatter map[string]any, mutate func(sessionPage)) error {
		ctx := context.Background()
		requests = nil
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			path := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			requests = append(requests, strings.TrimSpace(r.Method+" "+path+" "+string(body)))
			if r.Method == http.MethodDelete && path == "claude_session_host" {
				http.Error(w, `{"error":"field_not_clearable"}`, http.StatusBadRequest)
			}
		}))
		defer server.Close()
		reader := freshDocumentReader(frontmatter)
		writer := NewWriter(Config{BaseURL: server.URL})
		switch kind {
		case KindGoal:
			store := NewGoalStorage(reader, nil, writer, "/vault", "Goals", "test")
			goal, err := store.FindGoalByName(ctx, "/vault", "Page")
			Expect(err).NotTo(HaveOccurred())
			mutate(goal)
			return store.WriteGoal(ctx, goal)
		case KindTopic:
			store := NewTopicStorage(reader, nil, writer, "/vault", "Topics", "test")
			topic, err := store.FindTopicByName(ctx, "/vault", "Page")
			Expect(err).NotTo(HaveOccurred())
			mutate(topic)
			return store.WriteTopic(ctx, topic)
		default:
			store := NewTaskStorage(reader, nil, writer, "/vault", "Tasks", "test")
			task, err := store.FindTaskByName(ctx, "/vault", "Page")
			Expect(err).NotTo(HaveOccurred())
			mutate(task)
			return store.WriteTask(ctx, "/vault", task)
		}
	}

	for _, kind := range []string{KindTask, KindGoal, KindTopic} {
		It("clears a "+kind+"'s session with one request", func() {
			Expect(change(kind,
				map[string]any{"claude_session_id": oldID, "claude_session_host": "burn"},
				func(page sessionPage) { page.ClearField("claude_session_id") },
			)).To(Succeed())
			Expect(requests).To(Equal([]string{"DELETE claude_session_id"}))
		})

		It("replaces a "+kind+"'s session with one request", func() {
			Expect(change(kind,
				map[string]any{"claude_session_id": oldID, "claude_session_host": "burn"},
				func(page sessionPage) {
					Expect(page.SetField(context.Background(), "claude_session_id", newID)).To(Succeed())
				},
			)).To(Succeed())
			Expect(requests).To(Equal([]string{
				`PATCH Page {"claude_session_id":"` + newID + `"}`,
			}))
		})

		It("blanks a "+kind+"'s host when only the host is cleared", func() {
			Expect(change(kind,
				map[string]any{"claude_session_id": oldID, "claude_session_host": "burn"},
				func(page sessionPage) { page.ClearField("claude_session_host") },
			)).To(Succeed())
			Expect(requests).To(Equal([]string{`PATCH Page {"claude_session_host":""}`}))
		})
	}

	It("shows no host for a page without a session id", func() {
		host := "burn"
		source := NewSourceFromData(
			[]Task{{Title: "A", Vault: "test", ClaudeSessionHost: &host}}, nil, nil, nil)
		Expect(TaskListItem(source, "test", source.Tasks("test")[0]).ClaudeSessionHost).To(BeEmpty())
	})
})
