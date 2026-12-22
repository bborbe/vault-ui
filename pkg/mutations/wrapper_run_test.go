// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations_test

import (
	"context"
	"errors"
	"strings"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/mutations"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
	"github.com/bborbe/vault-ui/pkg/vaultuiops"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// wrapperMessageCall is one SendMessage call the recording wrapper received.
type wrapperMessageCall struct {
	sessionID string
	text      string
}

// recordingWrapperClient is a fake wrapperapi.Client that records spawn and
// message calls and can fail either. It implements every Client method.
type recordingWrapperClient struct {
	spawnRequests []wrapperapi.StartSessionRequest
	messageCalls  []wrapperMessageCall
	spawnErr      error
	messageErr    error
	spawnID       string
	onSendMessage func(sessionID, text string)
}

func (c *recordingWrapperClient) BaseURL() string { return "recording" }

func (c *recordingWrapperClient) Sessions(context.Context) ([]wrapperapi.Session, error) {
	return nil, nil
}

func (c *recordingWrapperClient) Session(context.Context, string) (wrapperapi.Session, error) {
	return wrapperapi.Session{}, nil
}

func (c *recordingWrapperClient) ActivityBatch(
	context.Context, []string,
) (map[string]string, error) {
	return map[string]string{}, nil
}

func (c *recordingWrapperClient) ActivityEvidence(
	context.Context, []string,
) (map[string]wrapperapi.ResumeEvidence, error) {
	return map[string]wrapperapi.ResumeEvidence{}, nil
}

func (c *recordingWrapperClient) Pane(context.Context, string) (wrapperapi.Pane, error) {
	return wrapperapi.Pane{}, nil
}

func (c *recordingWrapperClient) Jump(context.Context, string) (wrapperapi.Jump, error) {
	return wrapperapi.Jump{}, nil
}

func (c *recordingWrapperClient) Terminate(
	context.Context, string, string,
) (wrapperapi.Terminate, error) {
	return wrapperapi.Terminate{}, nil
}

func (c *recordingWrapperClient) StartSession(
	_ context.Context, req wrapperapi.StartSessionRequest,
) (wrapperapi.Session, error) {
	c.spawnRequests = append(c.spawnRequests, req)
	if c.spawnErr != nil {
		return wrapperapi.Session{}, c.spawnErr
	}
	id := c.spawnID
	if req.Resume != "" {
		id = req.Resume
	}
	return wrapperapi.Session{ID: id}, nil
}

func (c *recordingWrapperClient) SendMessage(_ context.Context, sessionID, text string) error {
	c.messageCalls = append(c.messageCalls, wrapperMessageCall{sessionID: sessionID, text: text})
	if c.onSendMessage != nil {
		c.onSendMessage(sessionID, text)
	}
	return c.messageErr
}

func (c *recordingWrapperClient) Liveness(context.Context) ([]wrapperapi.Liveness, error) {
	return nil, nil
}

func (c *recordingWrapperClient) RowState(
	context.Context, string, string, string,
) (wrapperapi.RowState, error) {
	return wrapperapi.RowState{}, nil
}

// newWrapperHarness builds the standard harness with the real wrapper session
// adapter backed by the given recording client.
func newWrapperHarness(
	mutate func(*vaultconfig.Vault),
	client *recordingWrapperClient,
) *harness {
	h := newHarnessWith(mutate)
	vault := h.config.Vaults[0]
	adapter := vaultuiops.NewWrapperSessionAdapter(client, vault.VaultName)
	h.service = mutations.New(mutations.Deps{
		Config:     configProvider{cfg: h.cfgPtr},
		Ops:        opsFactoryWithSessionAdapter(vault, adapter, h.writer),
		Launch:     h.launch,
		Locks:      sessionlock.NewRegistry(),
		Publisher:  h.publisher,
		Queue:      h.queue,
		Clock:      libtime.NewCurrentDateTime(),
		Terminator: &fakeTerminator{},
		Jump:       h.jump,
	})
	return h
}

func wrapperMutate(vault *vaultconfig.Vault) {
	vault.ClaudeScript = "/s/cc-private"
	vault.SessionProjectDir = "/sessions/project"
}

var _ = Describe("Mutation service wrapper session start and resume", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("starts a task through the wrapper and persists the minted id before messaging", func() {
		client := &recordingWrapperClient{spawnID: "wrapper-minted-1"}
		h := newWrapperHarness(wrapperMutate, client)
		persistedBeforeMessage := false
		client.onSendMessage = func(_, _ string) {
			persistedBeforeMessage = strings.Contains(
				h.writer.Content("task", taskOneID), "wrapper-minted-1",
			)
		}

		result, err := h.service.RunTask(ctx, "personal", taskOneID)

		Expect(err).NotTo(HaveOccurred())
		Expect(result.SessionID).To(Equal("wrapper-minted-1"))
		Expect(client.spawnRequests).To(HaveLen(1))
		spawn := client.spawnRequests[0]
		Expect(spawn.Cwd).To(Equal("/sessions/project"))
		Expect(spawn.Vault).To(Equal("Personal"))
		Expect(spawn.Mode).To(Equal("headless"))
		Expect(spawn.Role).To(Equal("agent"))
		Expect(spawn.Label).To(Equal(taskOneID))
		Expect(spawn.Launcher).To(Equal("/s/cc-private"))
		Expect(spawn.Resume).To(BeEmpty())
		Expect(client.messageCalls).To(HaveLen(1))
		Expect(client.messageCalls[0].sessionID).To(Equal("wrapper-minted-1"))
		Expect(client.messageCalls[0].text).To(ContainSubstring("--non-interactive"))
		Expect(persistedBeforeMessage).To(BeTrue())
		Expect(h.readTask(taskOneID)).To(ContainSubstring("wrapper-minted-1"))
		Expect(h.readTask(taskOneID)).To(ContainSubstring("metrics_sessions"))
	})

	It("runs a goal through the wrapper as a manager with a non-cc launcher left empty", func() {
		client := &recordingWrapperClient{spawnID: "wrapper-goal-1"}
		h := newWrapperHarness(func(vault *vaultconfig.Vault) {
			vault.ClaudeScript = "/s/claude"
			vault.SessionProjectDir = "/sessions/project"
		}, client)

		result, err := h.service.RunGoal(ctx, "personal", goalOneID)

		Expect(err).NotTo(HaveOccurred())
		Expect(result.SessionID).To(Equal("wrapper-goal-1"))
		Expect(client.spawnRequests).To(HaveLen(1))
		spawn := client.spawnRequests[0]
		Expect(spawn.Cwd).To(Equal("/sessions/project"))
		Expect(spawn.Vault).To(Equal("Personal"))
		Expect(spawn.Mode).To(Equal("headless"))
		Expect(spawn.Role).To(Equal("manager"))
		Expect(spawn.Label).To(Equal(goalOneID))
		Expect(spawn.Launcher).To(BeEmpty())
		Expect(client.messageCalls).To(HaveLen(1))
		Expect(client.messageCalls[0].sessionID).To(Equal("wrapper-goal-1"))
		Expect(client.messageCalls[0].text).To(ContainSubstring("--non-interactive"))
		Expect(h.readGoal(goalOneID)).To(ContainSubstring("wrapper-goal-1"))
	})

	It("runs a topic through the wrapper as a manager", func() {
		client := &recordingWrapperClient{spawnID: "wrapper-topic-1"}
		h := newWrapperHarness(wrapperMutate, client)

		result, err := h.service.RunTopic(ctx, "personal", topicOneID)

		Expect(err).NotTo(HaveOccurred())
		Expect(result.SessionID).To(Equal("wrapper-topic-1"))
		Expect(client.spawnRequests).To(HaveLen(1))
		Expect(client.spawnRequests[0].Role).To(Equal("manager"))
		Expect(client.spawnRequests[0].Label).To(Equal(topicOneID))
		Expect(client.messageCalls).To(HaveLen(1))
		Expect(client.messageCalls[0].sessionID).To(Equal("wrapper-topic-1"))
		Expect(h.readTopic(topicOneID)).To(ContainSubstring("wrapper-topic-1"))
	})

	It("resumes a task with a recorded session id through the wrapper", func() {
		client := &recordingWrapperClient{spawnID: "should-not-be-used"}
		h := newWrapperHarness(wrapperMutate, client)

		result, err := h.service.RunTask(ctx, "personal", taskTwoID)

		Expect(err).NotTo(HaveOccurred())
		Expect(result.SessionID).To(Equal(uuidOne))
		Expect(client.spawnRequests).To(HaveLen(1))
		spawn := client.spawnRequests[0]
		Expect(spawn.Resume).To(Equal(uuidOne))
		Expect(spawn.Cwd).To(Equal("/sessions/project"))
		Expect(spawn.Vault).To(Equal("Personal"))
		Expect(spawn.Mode).To(Equal("headless"))
		Expect(spawn.Role).To(Equal("agent"))
		Expect(spawn.Label).To(Equal(taskTwoID))
		Expect(spawn.Launcher).To(Equal("/s/cc-private"))
		Expect(client.messageCalls).To(HaveLen(1))
		Expect(client.messageCalls[0].sessionID).To(Equal(uuidOne))
		Expect(client.messageCalls[0].text).To(ContainSubstring("--non-interactive"))
		Expect(h.readTask(taskTwoID)).To(ContainSubstring(uuidOne))
		Expect(h.readTask(taskTwoID)).To(ContainSubstring("metrics_sessions"))
	})

	It("persists nothing when a fresh spawn fails", func() {
		client := &recordingWrapperClient{spawnErr: errors.New("spawn boom")}
		h := newWrapperHarness(wrapperMutate, client)

		_, err := h.service.RunTask(ctx, "personal", taskOneID)

		Expect(httpStatus(err)).To(Equal(500))
		Expect(h.readTask(taskOneID)).NotTo(ContainSubstring("claude_session_id"))
		Expect(h.readTask(taskOneID)).NotTo(ContainSubstring("metrics_sessions"))
		Expect(client.messageCalls).To(BeEmpty())
	})

	It("keeps the recorded id when a resume spawn fails", func() {
		client := &recordingWrapperClient{spawnErr: errors.New("resume boom")}
		h := newWrapperHarness(wrapperMutate, client)

		_, err := h.service.RunTask(ctx, "personal", taskTwoID)

		Expect(httpStatus(err)).To(Equal(500))
		Expect(h.readTask(taskTwoID)).To(ContainSubstring(uuidOne))
		Expect(client.messageCalls).To(BeEmpty())
	})

	It("keeps the minted id and metrics entry when the fresh opening message fails", func() {
		client := &recordingWrapperClient{
			spawnID:    "wrapper-minted-keep",
			messageErr: errors.New("message boom"),
		}
		h := newWrapperHarness(wrapperMutate, client)

		_, err := h.service.RunTask(ctx, "personal", taskOneID)

		Expect(httpStatus(err)).To(Equal(500))
		Expect(h.readTask(taskOneID)).To(ContainSubstring("wrapper-minted-keep"))
		Expect(h.readTask(taskOneID)).To(ContainSubstring("metrics_sessions"))
	})

	It("keeps the recorded id when the resume opening message fails", func() {
		client := &recordingWrapperClient{messageErr: errors.New("message boom")}
		h := newWrapperHarness(wrapperMutate, client)

		_, err := h.service.RunTask(ctx, "personal", taskTwoID)

		Expect(httpStatus(err)).To(Equal(500))
		Expect(h.readTask(taskTwoID)).To(ContainSubstring(uuidOne))
	})

	It("maps a wrapper 409 on a task resume to the board's 409", func() {
		client := &recordingWrapperClient{
			spawnErr: &wrapperapi.SessionLiveError{Message: "session still running"},
		}
		h := newWrapperHarness(wrapperMutate, client)

		_, err := h.service.RunTask(ctx, "personal", taskTwoID)

		Expect(httpStatus(err)).To(Equal(409))
	})

	It("maps a wrapper 409 on a goal resume to the board's 409", func() {
		client := &recordingWrapperClient{
			spawnErr: &wrapperapi.SessionLiveError{Message: "session still running"},
		}
		h := newWrapperHarness(wrapperMutate, client)

		_, err := h.service.RunGoal(ctx, "personal", goalTwoID)

		Expect(httpStatus(err)).To(Equal(409))
	})
})
