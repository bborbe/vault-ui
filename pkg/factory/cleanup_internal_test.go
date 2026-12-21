// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"net/url"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// listClient is the slice of vault-api the cleanup sweep reads. It records the
// task query so the test can assert the sweep scopes the list to its own vault.
type listClient struct {
	tasks   []vaultapi.Task
	goals   []vaultapi.Goal
	topics  []vaultapi.Topic
	taskQry []url.Values
}

func (c *listClient) ListTasks(_ context.Context, query url.Values) ([]vaultapi.Task, error) {
	c.taskQry = append(c.taskQry, query)
	return c.tasks, nil
}

func (c *listClient) ListGoals(_ context.Context) ([]vaultapi.Goal, error) { return c.goals, nil }

func (c *listClient) ListTopics(_ context.Context) ([]vaultapi.Topic, error) {
	return c.topics, nil
}

func (c *listClient) Page(_ context.Context, _, _ string) (*vaultapi.Page, error) {
	return nil, vaultapi.NotFoundError{Message: "not found"}
}

func (c *listClient) Document(
	_ context.Context, _ string, _ vaultapi.DocumentKind, _ string,
) (*vaultapi.EntityDocument, error) {
	return nil, vaultapi.NotFoundError{Message: "not found"}
}

var _ cleanupLister = &listClient{}

var _ = Describe("cleanup ops through vault-api", func() {
	It("addresses the vault by its vault-api name, not the config key", func() {
		client := &listClient{}
		ops := cleanupOpsFor(
			vaultconfig.Vault{Name: "config-key", VaultName: "api-name", Path: GinkgoT().TempDir()},
			client,
			nil,
		)
		_, err := ops.ListTasks(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(client.taskQry[0].Get("vault")).To(Equal("api-name"))
		Expect(client.taskQry[0].Get("fields")).To(Equal(cleanupTaskFields))
		Expect(client.taskQry[0].Get("fields")).To(Equal("title,status,assignee,claude_session_id"))
	})

	It("matches a row's vault case-insensitively, like the board filter", func() {
		client := &listClient{
			goals:  []vaultapi.Goal{{Title: "Goal A", Vault: "Private-Personal"}},
			topics: []vaultapi.Topic{{Title: "Topic A", Vault: "PRIVATE-PERSONAL"}},
		}
		ops := cleanupOpsFor(
			vaultconfig.Vault{Name: "k", VaultName: "private-personal", Path: GinkgoT().TempDir()},
			client,
			nil,
		)
		goals, err := ops.ListGoals(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(goals).To(HaveLen(1))
		topics, err := ops.ListTopics(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(topics).To(HaveLen(1))
	})

	It("lists the vault's tasks, goals and topics through the client", func() {
		sessionID := "11111111-1111-1111-1111-111111111111"
		client := &listClient{
			tasks: []vaultapi.Task{{
				Title: "Task A", Status: "next", Assignee: "alice", ClaudeSessionID: &sessionID,
			}},
			goals: []vaultapi.Goal{
				{Title: "Goal A", Status: "in_progress", Vault: "test"},
				{Title: "Goal Other", Status: "next", Vault: "other"},
			},
			topics: []vaultapi.Topic{
				{Title: "Topic A", Status: "in_progress", Vault: "test"},
				{Title: "Topic Other", Status: "next", Vault: "other"},
			},
		}

		ops := cleanupOpsFor(
			vaultconfig.Vault{Name: "test-key", VaultName: "test", Path: GinkgoT().TempDir()},
			client,
			nil,
		)

		tasks, err := ops.ListTasks(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].ID).To(Equal("Task A"))
		Expect(tasks[0].Status).To(Equal("next"))
		Expect(tasks[0].Assignee).To(Equal("alice"))
		Expect(tasks[0].ClaudeSessionID).To(Equal(sessionID))
		Expect(client.taskQry[0].Get("vault")).To(Equal("test"))

		goals, err := ops.ListGoals(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(goals).To(HaveLen(1))
		Expect(goals[0].Title).To(Equal("Goal A"))

		topics, err := ops.ListTopics(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(topics).To(HaveLen(1))
		Expect(topics[0].Title).To(Equal("Topic A"))
	})
})
