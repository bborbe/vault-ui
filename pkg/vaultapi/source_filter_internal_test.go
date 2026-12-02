// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	stderrors "errors"
	"net/url"
	"slices"
	"time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// recordingFilterClient records every task query and answers it the way the
// real endpoint does: it returns only the rows whose status the query asks for,
// and — when `updated_since` is set — only rows updated at or after that bound.
// Filtering the response is what makes "this row was not fetched" assertable;
// a fake that returns the whole list would let the poll pass while the server
// silently dropped the filter.
type recordingFilterClient struct {
	fakeClient
	tasks   []Task
	queries []url.Values
}

func (r *recordingFilterClient) ListTaskEnvelope(
	_ context.Context,
	query url.Values,
) (taskList, error) {
	r.queries = append(r.queries, query)
	return taskList{Items: filterTasksForQuery(r.tasks, query)}, nil
}

// filterTasksForQuery applies the status union and the updated_since window the
// same way vault-api does.
func filterTasksForQuery(tasks []Task, query url.Values) []Task {
	statuses := query["status"]
	var since time.Time
	if value := query.Get("updated_since"); value != "" {
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			since = parsed
		}
	}
	out := make([]Task, 0, len(tasks))
	for _, task := range tasks {
		if len(statuses) > 0 && !slices.Contains(statuses, task.Status) {
			continue
		}
		if !since.IsZero() {
			updated, err := time.Parse(time.RFC3339, task.UpdatedAt)
			if err != nil || updated.Before(since) {
				continue
			}
		}
		out = append(out, task)
	}
	return out
}

var _ = Describe("Source filtered poll request set", func() {
	It("issues exactly two filtered task queries and no unfiltered call", func() {
		client := &recordingFilterClient{tasks: []Task{
			{Title: "Open", Vault: "personal", Status: "todo"},
			{Title: "Done", Vault: "personal", Status: "completed", UpdatedAt: "2026-12-02T11:00:00Z"},
		}}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())

		Expect(client.queries).To(HaveLen(2))
		Expect(client.queries[0]["status"]).To(Equal(
			[]string{"todo", "next", "in_progress", "hold", "backlog"},
		))
		Expect(client.queries[1]["status"]).To(Equal([]string{"completed"}))
		_, err := time.Parse(time.RFC3339, client.queries[1].Get("updated_since"))
		Expect(err).NotTo(HaveOccurred())
		for _, query := range client.queries {
			Expect(query).NotTo(BeEmpty(), "no unfiltered task query")
		}
	})
})

var _ = Describe("Source completed lookback", func() {
	It("requests the 8 h window and drops completions older than it", func() {
		now := time.Now()
		client := &recordingFilterClient{tasks: []Task{
			{
				Title: "Recent", Vault: "personal", Status: "completed",
				UpdatedAt: now.Add(-1 * time.Hour).UTC().Format(time.RFC3339),
			},
			{
				Title: "Old", Vault: "personal", Status: "completed",
				UpdatedAt: now.Add(-9 * time.Hour).UTC().Format(time.RFC3339),
			},
		}}
		source := NewSource(client, libtime.NewCurrentDateTime())
		Expect(source.completedLookback).To(Equal(8 * time.Hour))
		Expect(source.poll(context.Background())).To(Succeed())

		Expect(client.queries).To(HaveLen(2))
		since, err := time.Parse(time.RFC3339, client.queries[1].Get("updated_since"))
		Expect(err).NotTo(HaveOccurred())
		Expect(since).To(BeTemporally("~", time.Now().Add(-8*time.Hour), time.Minute))

		titles := make([]string, 0)
		for _, task := range source.Tasks("personal") {
			titles = append(titles, task.Title)
		}
		Expect(titles).To(ConsistOf("Recent"))
	})
})

// flakyCompletedClient answers both queries on the first poll and fails only the
// completed query once failCompleted is set.
type flakyCompletedClient struct {
	fakeClient
	open          []Task
	completed     []Task
	failCompleted bool
}

func (f *flakyCompletedClient) ListTaskEnvelope(
	_ context.Context,
	query url.Values,
) (taskList, error) {
	if len(query["status"]) == 1 && query["status"][0] == "completed" {
		if f.failCompleted {
			return taskList{}, stderrors.New("completed query failed")
		}
		return taskList{Items: f.completed}, nil
	}
	return taskList{Items: f.open}, nil
}

var _ = Describe("Source partial fetch failure", func() {
	It("keeps the previous poll's rows for both queries when the completed query fails", func() {
		client := &flakyCompletedClient{
			open:      []Task{{Title: "Open", Vault: "personal", Status: "in_progress"}},
			completed: []Task{{Title: "Done", Vault: "personal", Status: "completed"}},
		}
		source := newTestSource(client)
		Expect(source.Refresh(context.Background())).To(Succeed())
		Expect(source.Tasks("personal")).To(HaveLen(2))

		client.failCompleted = true
		Expect(source.Refresh(context.Background())).To(HaveOccurred())
		Expect(source.Unavailable()).To(BeTrue())

		// Neither query's rows are swapped: a half set must not replace the cache.
		titles := make([]string, 0)
		for _, task := range source.Tasks("personal") {
			titles = append(titles, task.Title)
		}
		Expect(titles).To(ConsistOf("Open", "Done"))
	})
})
