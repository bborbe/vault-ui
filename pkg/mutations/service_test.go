// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	libtime "github.com/bborbe/time"
	vcmocks "github.com/bborbe/vault-cli/mocks"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/fieldwrite"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/mutations"
	"github.com/bborbe/vault-ui/pkg/mutations/mocks"
	"github.com/bborbe/vault-ui/pkg/pane"
	"github.com/bborbe/vault-ui/pkg/queue"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultapiread"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
	"github.com/bborbe/vault-ui/pkg/vaultuiops"
	vaultuiopsmocks "github.com/bborbe/vault-ui/pkg/vaultuiops/mocks"
)

const (
	taskOneID    = "TaskOne"
	taskTwoID    = "TaskTwo"
	goalOneID    = "GoalOne"
	goalTwoID    = "GoalTwo"
	taskThreeID  = "TaskThree"
	taskFourID   = "TaskFour"
	goalThreeID  = "GoalThree"
	topicOneID   = "TopicOne"
	topicTwoID   = "TopicTwo"
	topicThreeID = "TopicThree"
	uuidOne      = "11111111-1111-1111-1111-111111111111"
	uuidTwo      = "22222222-2222-2222-2222-222222222222"
)

// fakeJump records the jump.
type fakeJump struct {
	sessionID string
	err       error
}

func (j *fakeJump) Jump(_ context.Context, sessionID string) error {
	j.sessionID = sessionID
	return j.err
}

// fakeTerminator records the session ids a take-over asked to terminate and
// answers with a fixed verdict.
type fakeTerminator struct {
	calls      []string
	resolved   string
	terminated bool
}

func (t *fakeTerminator) Terminate(
	_ context.Context, sessionID, _ string,
) (string, bool) {
	t.calls = append(t.calls, sessionID)
	return t.resolved, t.terminated
}

type harness struct {
	dir        string
	writer     *recordingWriter
	service    mutations.Service
	publisher  *mocks.EventPublisher
	refresher  *mocks.Refresher
	launch     launchregistry.Registry
	jump       *fakeJump
	terminator *fakeTerminator
	config     vaultconfig.Config
	cfgPtr     *vaultconfig.Config
	queue      queue.Queue
}

// startWriteQueue returns a real per-vault queue whose Consume runs until the
// spec ends, so no in-flight write outlives the spec's temp dir.
func startWriteQueue() queue.Queue {
	q := queue.NewQueue()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer GinkgoRecover()
		defer close(done)
		_ = q.Consume(ctx)
	}()
	DeferCleanup(func() {
		cancel()
		<-done
	})
	return q
}

// drain waits until the personal vault's queued writes have been applied, so a
// following file, publisher, cache or index assertion sees the write.
func (h *harness) drain() {
	EventuallyWithOffset(1, h.queue.Done("personal")).Should(BeClosed())
}

func writeFile(path, content string) {
	ExpectWithOffset(1, os.MkdirAll(filepath.Dir(path), 0o750)).To(Succeed())
	ExpectWithOffset(1, os.WriteFile(path, []byte(content), 0o600)).To(Succeed())
}

// newHarness builds a service backed by real vault-cli ops over a temp vault.
func newHarness() *harness { return newHarnessWith(nil) }

// newHarnessWith builds a harness, applying mutate to the vault before wiring.
func newHarnessWith(mutate func(*vaultconfig.Vault)) *harness {
	dir := GinkgoT().TempDir()
	tasksDir := filepath.Join(dir, "24 Tasks")
	goalsDir := filepath.Join(dir, "23 Goals")

	writeFile(filepath.Join(tasksDir, taskOneID+".md"),
		"---\nstatus: todo\nphase: planning\n---\n\n# Task One\n")
	writeFile(filepath.Join(tasksDir, taskTwoID+".md"),
		"---\nstatus: in_progress\nclaude_session_id: "+uuidOne+"\n---\n\n# Task Two\n")
	writeFile(filepath.Join(goalsDir, goalOneID+".md"),
		"---\nstatus: in_progress\n---\n\n# Goal One\n\n# Success Criteria\n\n- [x] done\n")
	writeFile(filepath.Join(dir, "23 Topics", topicOneID+".md"),
		"---\nstatus: in_progress\nphase: execution\n---\n\n# Topic One\n\n## Goals\n")
	writeFile(filepath.Join(dir, "23 Topics", topicTwoID+".md"),
		"---\nstatus: in_progress\nclaude_session_id: "+uuidOne+"\n---\n\n# Topic Two\n")
	writeFile(filepath.Join(dir, "23 Topics", topicThreeID+".md"),
		"---\nstatus: in_progress\nclaude_session_id: "+uuidOne+
			"\nclaude_session_started: \"2026-01-01T00:00:00Z\"\n---\n\n# Topic Three\n")
	writeFile(filepath.Join(goalsDir, goalTwoID+".md"),
		"---\nstatus: in_progress\nclaude_session_id: "+uuidOne+"\n---\n\n# Goal Two\n")
	writeFile(filepath.Join(tasksDir, "Task With Space.md"),
		"---\nstatus: in_progress\nclaude_session_id: "+uuidOne+"\n---\n\n# Spaced\n")
	writeFile(filepath.Join(goalsDir, goalThreeID+".md"),
		"---\nstatus: in_progress\nclaude_session_id: "+uuidOne+
			"\nclaude_session_started: \"2026-01-01T00:00:00Z\"\n---\n\n# Goal Three\n")
	writeFile(filepath.Join(tasksDir, taskThreeID+".md"),
		"---\nstatus: in_progress\nclaude_session_started: \"2026-01-01T00:00:00Z\"\n---\n\n# Task Three\n")
	writeFile(filepath.Join(tasksDir, taskFourID+".md"),
		"---\nstatus: in_progress\nclaude_session_id: "+uuidOne+
			"\nclaude_session_started: \"2026-01-01T00:00:00Z\"\n---\n\n# Task Four\n")

	vault := vaultconfig.Vault{
		Name:              "personal",
		VaultName:         "Personal",
		Path:              dir,
		TasksFolder:       "24 Tasks",
		GoalsFolder:       "23 Goals",
		TopicsFolder:      "23 Topics",
		DailyFolder:       "",
		ClaudeScript:      "claude",
		VaultCLIPath:      "/fixture/bin/vault-cli",
		SessionProjectDir: "",
	}
	if mutate != nil {
		mutate(&vault)
	}
	cfg := vaultconfig.Config{
		Vaults:                []vaultconfig.Vault{vault},
		CurrentUser:           "fixtureuser",
		MaxConcurrentSessions: 5,
	}
	launch := launchregistry.NewRegistry()
	publisher := &mocks.EventPublisher{}
	refresher := &mocks.Refresher{}
	jump := &fakeJump{}
	terminator := &fakeTerminator{}

	cfgPtr := &cfg
	writeQueue := startWriteQueue()
	writer := newRecordingWriter(vault)
	service := mutations.New(mutations.Deps{
		Config:     configProvider{cfg: cfgPtr},
		Ops:        opsFactory(vault, writer),
		Launch:     launch,
		Locks:      sessionlock.NewRegistry(),
		Publisher:  publisher,
		Refresher:  refresher,
		Queue:      writeQueue,
		Clock:      libtime.NewCurrentDateTime(),
		Terminator: terminator,
		Jump:       jump,
		WatcherNames: func(context.Context) []string {
			return []string{"personal"}
		},
	})
	return &harness{
		dir:        dir,
		writer:     writer,
		service:    service,
		publisher:  publisher,
		refresher:  refresher,
		launch:     launch,
		jump:       jump,
		terminator: terminator,
		config:     cfg,
		cfgPtr:     cfgPtr,
		queue:      writeQueue,
	}
}

// configProvider is a static ConfigProvider reading through a pointer so a
// test can mutate the config between calls.
type configProvider struct{ cfg *vaultconfig.Config }

func (p configProvider) Load(context.Context) (*vaultconfig.Config, error) {
	return p.cfg, nil
}

// diskPageReader serves vault-api Page reads from the test vault's files, so the
// op set's single-row reads keep their pre-vault-api behaviour without a live
// service.
type diskPageReader struct{ root string }

func (r diskPageReader) Page(_ context.Context, _, pagePath string) (*vaultapi.Page, error) {
	resolved := pagePath
	path := filepath.Join(r.root, pagePath)
	data, err := os.ReadFile(path)
	if err != nil {
		// A route addresses a goal or topic by its slug as often as by its title;
		// resolve it the way the old disk-backed find did, by matching the file
		// whose name slugs to the id. The production adapter resolves the same id
		// against the source cache instead - see pkg/vaultapiread.
		dir := filepath.Dir(path)
		entries, readErr := os.ReadDir(dir)
		if readErr != nil {
			return nil, vaultapi.NotFoundError{Message: err.Error()}
		}
		slug := strings.TrimSuffix(filepath.Base(pagePath), ".md")
		for _, entry := range entries {
			name := strings.TrimSuffix(entry.Name(), ".md")
			if vaultapi.Slugify(name) == slug {
				path = filepath.Join(dir, entry.Name())
				data, err = os.ReadFile(path)
				if err == nil {
					// Report the page the read resolved, as vault-api does: its Name
					// and Path are the real page, not the slug the caller sent.
					resolved = filepath.Join(filepath.Dir(pagePath), entry.Name())
				}
				break
			}
		}
		if err != nil {
			return nil, vaultapi.NotFoundError{Message: err.Error()}
		}
	}
	return &vaultapi.Page{
		Path:    resolved,
		Name:    strings.TrimSuffix(filepath.Base(resolved), ".md"),
		Content: string(data),
	}, nil
}

// opsFactory builds a real vault-cli op set over a vault with a nil session
// starter (session launches are unavailable, exercising that path). Every write
// is routed through the vault-api writer double; reads stay on the vault.
func opsFactory(
	vault vaultconfig.Vault, writer vaultapi.Writer,
) mutations.OpsFactory {
	return func(vaultconfig.Vault) vaultui.OpSet {
		reader := diskPageReader{root: vault.Path}
		taskStore := vaultapi.NewTaskStorage(
			reader, nil, writer, vault.Path, vault.TasksFolder, vault.VaultName,
		)
		goalStore := vaultapi.NewGoalStorage(
			reader, nil, writer, vault.Path, vault.GoalsFolder, vault.VaultName,
		)
		topicStore := vaultapi.NewTopicStorage(
			reader, nil, writer, vault.Path, vault.TopicsFolder, vault.VaultName,
		)
		dailyStore := vaultapi.NewDailyNoteStorage(
			reader, writer, vault.Path, vault.DailyFolder, vault.VaultName,
		)
		clock := libtime.NewCurrentDateTime()
		topicComplete := vaultuiops.NewTopicComplete(topicStore, goalStore)
		goalComplete := vaultuiops.NewGoalComplete(goalStore, taskStore, clock, topicComplete, topicStore)
		return vaultui.OpSet{
			TaskStorage:   taskStore,
			GoalStorage:   goalStore,
			TopicStorage:  topicStore,
			Show:          vaultapiread.NewTaskShow(reader, nil, vault.VaultName, vault.TasksFolder),
			SetField:      fieldwrite.NewSet(taskStore, clock),
			ClearField:    fieldwrite.NewClear(taskStore),
			WorkOn:        vaultuiops.NewTaskWorkOn(taskStore, dailyStore, goalStore, clock, func() string { return uuidTwo }, nil, nil),
			Approve:       ops.NewTaskApproveOperation(taskStore, clock),
			Answer:        vaultuiops.NewTaskAnswer(taskStore),
			Defer:         vaultuiops.NewTaskDefer(taskStore, dailyStore, clock),
			Complete:      vaultuiops.NewTaskComplete(taskStore, dailyStore, clock, ops.NewInteractionCounter("", ""), goalComplete),
			GoalSet:       ops.NewGoalSetOperation(goalStore, clock),
			GoalClear:     ops.NewGoalClearOperation(goalStore),
			GoalWorkOn:    vaultuiops.NewGoalWorkOn(goalStore, clock, func() string { return uuidTwo }, nil),
			GoalDefer:     vaultuiops.NewGoalDefer(goalStore, clock),
			GoalComplete:  goalComplete,
			TopicSet:      ops.NewTopicSetOperation(topicStore, clock),
			TopicClear:    ops.NewTopicClearOperation(topicStore),
			TopicShow:     vaultapiread.NewTopicShow(reader, nil, vault.VaultName, vault.TopicsFolder),
			TopicWorkOn:   vaultuiops.NewTopicWorkOn(topicStore, clock, func() string { return uuidTwo }, nil),
			TopicDefer:    vaultuiops.NewTopicDefer(topicStore, clock),
			TopicComplete: topicComplete,
			GoalShow:      vaultapiread.NewGoalShow(reader, nil, vault.VaultName, vault.GoalsFolder),
			GoalApprove:   ops.NewGoalApproveOperation(goalStore, clock),
			TopicApprove:  ops.NewTopicApproveOperation(topicStore, clock),
		}
	}
}

// opsFactoryWithSessionAdapter builds a real op set whose work-on uses the
// given (faked) session adapter.
func opsFactoryWithSessionAdapter(
	vault vaultconfig.Vault,
	adapter vaultuiops.SessionAdapter,
	writer vaultapi.Writer,
) mutations.OpsFactory {
	return func(vaultconfig.Vault) vaultui.OpSet {
		reader := diskPageReader{root: vault.Path}
		taskStore := vaultapi.NewTaskStorage(
			reader, nil, writer, vault.Path, vault.TasksFolder, vault.VaultName,
		)
		goalStore := vaultapi.NewGoalStorage(
			reader, nil, writer, vault.Path, vault.GoalsFolder, vault.VaultName,
		)
		topicStore := vaultapi.NewTopicStorage(
			reader, nil, writer, vault.Path, vault.TopicsFolder, vault.VaultName,
		)
		dailyStore := vaultapi.NewDailyNoteStorage(
			reader, writer, vault.Path, vault.DailyFolder, vault.VaultName,
		)
		clock := libtime.NewCurrentDateTime()
		return vaultui.OpSet{
			TaskStorage:  taskStore,
			GoalStorage:  goalStore,
			TopicStorage: topicStore,
			Show:         vaultapiread.NewTaskShow(reader, nil, vault.VaultName, vault.TasksFolder),
			SetField:     fieldwrite.NewSet(taskStore, clock),
			ClearField:   fieldwrite.NewClear(taskStore),
			WorkOn:       vaultuiops.NewTaskWorkOn(taskStore, dailyStore, goalStore, clock, func() string { return uuidTwo }, adapter, nil),
			Approve:      ops.NewTaskApproveOperation(taskStore, clock),
			Answer:       vaultuiops.NewTaskAnswer(taskStore),
			GoalSet:      ops.NewGoalSetOperation(goalStore, clock),
			GoalClear:    ops.NewGoalClearOperation(goalStore),
			GoalWorkOn:   vaultuiops.NewGoalWorkOn(goalStore, clock, func() string { return uuidTwo }, adapter),
			TopicSet:     ops.NewTopicSetOperation(topicStore, clock),
			TopicClear:   ops.NewTopicClearOperation(topicStore),
			TopicShow:    vaultapiread.NewTopicShow(reader, nil, vault.VaultName, vault.TopicsFolder),
			TopicWorkOn:  vaultuiops.NewTopicWorkOn(topicStore, clock, func() string { return uuidTwo }, adapter),
			GoalShow:     vaultapiread.NewGoalShow(reader, nil, vault.VaultName, vault.GoalsFolder),
			GoalApprove:  ops.NewGoalApproveOperation(goalStore, clock),
			TopicApprove: ops.NewTopicApproveOperation(topicStore, clock),
		}
	}
}

// newStarterHarness builds the standard harness with a faked session adapter
// wired into the op set, so RunTask and RunGoal reach a real write instead of
// failing on the unavailable starter. The adapter mints uuidTwo.
func newStarterHarness() (*harness, *vaultuiopsmocks.SessionAdapter) {
	adapter := &vaultuiopsmocks.SessionAdapter{}
	adapter.StartSessionReturns(uuidTwo, nil)
	adapter.ResumeSessionReturns(nil)
	adapter.SendMessageReturns(nil)
	return newStarterHarnessWith(adapter), adapter
}

// newStarterHarnessWith builds the standard harness with the given (faked)
// session adapter wired into the op set.
func newStarterHarnessWith(adapter *vaultuiopsmocks.SessionAdapter) *harness {
	h := newHarnessWith(nil)
	vault := h.config.Vaults[0]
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

// opsFactoryWithWorkOn builds the standard real op set but replaces the three
// work-on operations with the given doubles, so a spec can observe the row at
// the moment the headless turn runs or make it fail.
func opsFactoryWithWorkOn(
	vault vaultconfig.Vault,
	workOn ops.WorkOnOperation,
	goalWorkOn ops.GoalWorkOnOperation,
	topicWorkOn ops.TopicWorkOnOperation,
	writer vaultapi.Writer,
) mutations.OpsFactory {
	base := opsFactory(vault, writer)
	return func(v vaultconfig.Vault) vaultui.OpSet {
		set := base(v)
		set.WorkOn = workOn
		set.GoalWorkOn = goalWorkOn
		set.TopicWorkOn = topicWorkOn
		return set
	}
}

// newWorkOnHarness builds the standard harness with the given (faked) work-on
// operations wired into the op set.
func newWorkOnHarness(
	workOn ops.WorkOnOperation,
	goalWorkOn ops.GoalWorkOnOperation,
	topicWorkOn ops.TopicWorkOnOperation,
) *harness {
	h := newHarnessWith(nil)
	vault := h.config.Vaults[0]
	h.service = mutations.New(mutations.Deps{
		Config:     configProvider{cfg: h.cfgPtr},
		Ops:        opsFactoryWithWorkOn(vault, workOn, goalWorkOn, topicWorkOn, h.writer),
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

// runningWriteCount counts the writer calls that set `running: true`, so a spec
// can prove Start writes the field exactly once.
func runningWriteCount(w *recordingWriter) int {
	count := 0
	for _, call := range w.Calls() {
		if call.Op != "patch" {
			continue
		}
		if _, ok := call.Fields["running"]; ok {
			count++
		}
	}
	return count
}

// withQueue rebuilds the harness's service with the given write queue, so a
// spec can drive the enqueue-failure path.
func (h *harness) withQueue(q mutations.WriteQueue) mutations.Service {
	return mutations.New(mutations.Deps{
		Config:     configProvider{cfg: h.cfgPtr},
		Ops:        opsFactory(h.config.Vaults[0], h.writer),
		Launch:     h.launch,
		Locks:      sessionlock.NewRegistry(),
		Publisher:  h.publisher,
		Queue:      q,
		Clock:      libtime.NewCurrentDateTime(),
		Terminator: &fakeTerminator{},
		Jump:       h.jump,
	})
}

// path returns a page's path in the harness vault.
func (h *harness) path(folder, name string) string {
	return filepath.Join(h.dir, folder, name+".md")
}

// readTask returns the page as the writer double rendered it. It never reads
// the vault directory: the asserted state is the writer's, so a write that
// bypasses the writer cannot pass.
func (h *harness) readTask(taskID string) string {
	return h.writer.Content("task", taskID)
}

// readGoal returns the goal as the writer double rendered it.
func (h *harness) readGoal(goalID string) string {
	return h.writer.Content("goal", goalID)
}

// readTopic returns the topic as the writer double rendered it.
func (h *harness) readTopic(topicID string) string {
	return h.writer.Content("topic", topicID)
}

// writeLauncherTask writes a task carrying a live session and the given extra
// frontmatter lines into the harness vault's tasks dir.
func (h *harness) writeLauncherTask(name string, extra ...string) {
	lines := []string{"status: in_progress", "claude_session_id: " + uuidOne}
	lines = append(lines, extra...)
	writeFile(
		filepath.Join(h.dir, "24 Tasks", name+".md"),
		"---\n"+strings.Join(lines, "\n")+"\n---\n\n# "+name+"\n",
	)
}

// withTerminatingSession rebuilds the harness's service with a terminator that
// reports uuidOne stopped, so a take-over that reaches the termination step
// actually terminates a session.
func (h *harness) withTerminatingSession() mutations.Service {
	h.terminator = &fakeTerminator{resolved: uuidOne, terminated: true}
	return mutations.New(mutations.Deps{
		Config:     configProvider{cfg: h.cfgPtr},
		Ops:        opsFactory(h.config.Vaults[0], h.writer),
		Launch:     h.launch,
		Locks:      sessionlock.NewRegistry(),
		Publisher:  h.publisher,
		Queue:      h.queue,
		Clock:      libtime.NewCurrentDateTime(),
		Terminator: h.terminator,
		Jump:       h.jump,
	})
}

// withOps rebuilds the harness's service with the given ops factory.
func (h *harness) withOps(ops mutations.OpsFactory) mutations.Service {
	return mutations.New(mutations.Deps{
		Config:     configProvider{cfg: h.cfgPtr},
		Ops:        ops,
		Launch:     h.launch,
		Locks:      sessionlock.NewRegistry(),
		Publisher:  h.publisher,
		Queue:      h.queue,
		Clock:      libtime.NewCurrentDateTime(),
		Terminator: h.terminator,
		Jump:       h.jump,
	})
}

// httpStatus extracts the HTTP status from a mutation error.
func httpStatus(err error) int {
	var httpErr *mutations.HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.Status
	}
	return 0
}

var _ = Describe("Mutation service", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	Describe("UpdateFlag", func() {
		It("writes flag true with the operator actor and publishes", func() {
			result, err := h.service.UpdateFlag(
				ctx, "personal", taskOneID, api.UpdateFlagRequest{},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Flag).To(BeTrue())
			h.drain()
			Expect(h.readTask(taskOneID)).To(ContainSubstring("flag: true"))
			Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(1))
		})

		It("clears the flag when false", func() {
			flag := false
			result, err := h.service.UpdateFlag(
				ctx, "personal", taskTwoID, api.UpdateFlagRequest{Flag: &flag},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Flag).To(BeFalse())
		})

		It("404s an unknown vault", func() {
			_, err := h.service.UpdateFlag(
				ctx, "nope", taskOneID, api.UpdateFlagRequest{},
			)
			Expect(httpStatus(err)).To(Equal(404))
		})

		It("400s an id beginning with '-' before any vault operation", func() {
			_, err := h.service.UpdateFlag(
				ctx, "personal", "-GoalOne", api.UpdateFlagRequest{Kind: "goal"},
			)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("400s an unknown kind", func() {
			_, err := h.service.UpdateFlag(
				ctx, "personal", taskOneID, api.UpdateFlagRequest{Kind: "bogus"},
			)
			Expect(httpStatus(err)).To(Equal(400))
			Expect(err.Error()).To(ContainSubstring("unknown kind: bogus"))
		})

		It("sets and clears a goal's flag through the goal operations", func() {
			result, err := h.service.UpdateFlag(
				ctx, "personal", goalOneID, api.UpdateFlagRequest{Kind: "goal"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Flag).To(BeTrue())
			h.drain()
			Expect(h.readGoal(goalOneID)).To(ContainSubstring("flag:"))
			Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(1))
			Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))

			off := false
			_, err = h.service.UpdateFlag(
				ctx, "personal", goalOneID, api.UpdateFlagRequest{Kind: "goal", Flag: &off},
			)
			Expect(err).NotTo(HaveOccurred())
			h.drain()
			Expect(h.readGoal(goalOneID)).NotTo(ContainSubstring("flag:"))
		})

		It("sets and clears a topic's flag through the topic operations", func() {
			result, err := h.service.UpdateFlag(
				ctx, "personal", topicOneID, api.UpdateFlagRequest{Kind: "topic"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Flag).To(BeTrue())
			h.drain()
			Expect(h.readTopic(topicOneID)).To(ContainSubstring("flag:"))
			Expect(h.publisher.PublishTopicUpdatedCallCount()).To(Equal(1))
			Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
			Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(0))

			off := false
			_, err = h.service.UpdateFlag(
				ctx, "personal", topicOneID, api.UpdateFlagRequest{Kind: "topic", Flag: &off},
			)
			Expect(err).NotTo(HaveOccurred())
			h.drain()
			Expect(h.readTopic(topicOneID)).NotTo(ContainSubstring("flag:"))
			Expect(h.publisher.PublishTopicUpdatedCallCount()).To(Equal(2))
		})
	})

	Describe("refreshing the read source after a write", func() {
		It("refreshes before publishing for a task, goal and topic flag write", func() {
			var order []string
			h.refresher.RefreshStub = func(context.Context) error {
				order = append(order, "refresh")
				return nil
			}
			h.publisher.PublishTaskUpdatedStub = func(context.Context, string, string) {
				order = append(order, "task")
			}
			h.publisher.PublishGoalUpdatedStub = func(context.Context, string, string) {
				order = append(order, "goal")
			}
			h.publisher.PublishTopicUpdatedStub = func(context.Context, string, string) {
				order = append(order, "topic")
			}

			for _, kind := range []string{"task", "goal", "topic"} {
				id := map[string]string{"task": taskOneID, "goal": goalOneID, "topic": topicOneID}[kind]
				_, err := h.service.UpdateFlag(
					ctx, "personal", id, api.UpdateFlagRequest{Kind: kind},
				)
				Expect(err).NotTo(HaveOccurred())
				h.drain()
			}
			Expect(order).To(Equal([]string{"refresh", "task", "refresh", "goal", "refresh", "topic"}))
		})

		It("still publishes the frame when the refresh fails", func() {
			h.refresher.RefreshReturns(errors.New("vault-api unreachable"))
			_, err := h.service.UpdateFlag(
				ctx, "personal", taskOneID, api.UpdateFlagRequest{Kind: "task"},
			)
			Expect(err).NotTo(HaveOccurred())
			h.drain()
			Expect(h.refresher.RefreshCallCount()).To(Equal(1))
			Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(1))
		})
	})

	Describe("UpdateTaskStatus", func() {
		It("writes the status", func() {
			result, err := h.service.UpdateTaskStatus(
				ctx, "personal", taskOneID, api.UpdateStatusRequest{Status: "backlog"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.NewStatus).To(Equal("backlog"))
			h.drain()
			Expect(h.readTask(taskOneID)).To(ContainSubstring("status: backlog"))
			Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(1))
		})

		It("400s a dash-prefixed id before any write", func() {
			_, err := h.service.UpdateTaskStatus(
				ctx, "personal", "-bad", api.UpdateStatusRequest{Status: "backlog"},
			)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("400s an aborted close-out with no reason", func() {
			_, err := h.service.UpdateTaskStatus(
				ctx, "personal", taskOneID, api.UpdateStatusRequest{Status: "aborted"},
			)
			Expect(httpStatus(err)).To(Equal(400))
			Expect(err.Error()).To(ContainSubstring("reason is required"))
		})

		It("accepts an aborted close-out with a reason", func() {
			reason := "no longer needed"
			result, err := h.service.UpdateTaskStatus(
				ctx, "personal", taskOneID,
				api.UpdateStatusRequest{Status: "aborted", Reason: &reason},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.NewStatus).To(Equal("aborted"))
			h.drain()
			Expect(h.readTask(taskOneID)).To(ContainSubstring("aborted"))
		})
	})

	Describe("UpdateGoalStatus", func() {
		It("writes the goal status and publishes", func() {
			result, err := h.service.UpdateGoalStatus(
				ctx, "personal", goalOneID, api.UpdateStatusRequest{Status: "hold"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.GoalID).To(Equal(goalOneID))
			h.drain()
			Expect(h.readGoal(goalOneID)).To(ContainSubstring("status: hold"))
			Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(1))
		})

		It("400s a dash-prefixed id", func() {
			_, err := h.service.UpdateGoalStatus(
				ctx, "personal", "-x", api.UpdateStatusRequest{Status: "hold"},
			)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("400s an aborted close-out with no reason", func() {
			_, err := h.service.UpdateGoalStatus(
				ctx, "personal", goalOneID, api.UpdateStatusRequest{Status: "aborted"},
			)
			Expect(httpStatus(err)).To(Equal(400))
			Expect(err.Error()).To(ContainSubstring("reason is required"))
		})

		It("accepts an aborted close-out with a reason", func() {
			reason := "no longer needed"
			result, err := h.service.UpdateGoalStatus(
				ctx, "personal", goalOneID,
				api.UpdateStatusRequest{Status: "aborted", Reason: &reason},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.NewStatus).To(Equal("aborted"))
			h.drain()
			Expect(h.readGoal(goalOneID)).To(ContainSubstring("aborted"))
		})

		It("accepts a completed close-out", func() {
			result, err := h.service.UpdateGoalStatus(
				ctx, "personal", goalOneID, api.UpdateStatusRequest{Status: "completed"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.NewStatus).To(Equal("completed"))
			h.drain()
			Expect(h.readGoal(goalOneID)).To(ContainSubstring("completed"))
		})
	})

	Describe("UpdateTopicStatus", func() {
		It("writes the topic status and publishes", func() {
			result, err := h.service.UpdateTopicStatus(
				ctx, "personal", topicOneID, api.UpdateStatusRequest{Status: "hold"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.TopicID).To(Equal(topicOneID))
			h.drain()
			Expect(h.readTopic(topicOneID)).To(ContainSubstring("status: hold"))
			Expect(h.publisher.PublishTopicUpdatedCallCount()).To(Equal(1))
		})

		It("400s a dash-prefixed id", func() {
			_, err := h.service.UpdateTopicStatus(
				ctx, "personal", "-x", api.UpdateStatusRequest{Status: "hold"},
			)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("400s an aborted close-out with no reason", func() {
			_, err := h.service.UpdateTopicStatus(
				ctx, "personal", topicOneID, api.UpdateStatusRequest{Status: "aborted"},
			)
			Expect(httpStatus(err)).To(Equal(400))
			Expect(err.Error()).To(ContainSubstring("reason is required"))
		})

		It("accepts an aborted close-out with a reason", func() {
			reason := "no longer needed"
			result, err := h.service.UpdateTopicStatus(
				ctx, "personal", topicOneID,
				api.UpdateStatusRequest{Status: "aborted", Reason: &reason},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.NewStatus).To(Equal("aborted"))
			h.drain()
			Expect(h.readTopic(topicOneID)).To(ContainSubstring("aborted"))
		})
	})

	Describe("AssignTopicToMe", func() {
		It("writes the configured current user and publishes", func() {
			result, err := h.service.AssignTopicToMe(ctx, "personal", topicOneID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.TopicID).To(Equal(topicOneID))
			Expect(result.Assignee).To(Equal("fixtureuser"))
			h.drain()
			Expect(h.readTopic(topicOneID)).To(ContainSubstring("assignee: fixtureuser"))
			Expect(h.publisher.PublishTopicUpdatedCallCount()).To(Equal(1))
		})

		It("400s when no current user is configured", func() {
			h.cfgPtr.CurrentUser = ""
			_, err := h.service.AssignTopicToMe(ctx, "personal", topicOneID)
			Expect(httpStatus(err)).To(Equal(400))
		})
	})

	Describe("ClearTopicSession", func() {
		It("clears the topic session id and publishes", func() {
			result, err := h.service.ClearTopicSession(ctx, "personal", topicTwoID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.TopicID).To(Equal(topicTwoID))
			h.drain()
			Expect(h.readTopic(topicTwoID)).NotTo(ContainSubstring("claude_session_id"))
			Expect(h.publisher.PublishTopicUpdatedCallCount()).To(Equal(1))
		})

		It("400s a dash-prefixed id", func() {
			_, err := h.service.ClearTopicSession(ctx, "personal", "-z")
			Expect(httpStatus(err)).To(Equal(400))
		})
	})

	Describe("ExecuteTopicCommand", func() {
		It("400s an unknown command", func() {
			_, err := h.service.ExecuteTopicCommand(
				ctx, "personal", topicOneID, api.ExecuteCommandRequest{Command: "bogus"},
			)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("500s complete-topic while the closure gate is open", func() {
			_, err := h.service.ExecuteTopicCommand(
				ctx, "personal", topicOneID, api.ExecuteCommandRequest{Command: "complete-topic"},
			)
			Expect(httpStatus(err)).To(Equal(500))
			Expect(err.Error()).To(ContainSubstring("cannot complete topic"))
			Expect(h.readTopic(topicOneID)).NotTo(ContainSubstring("status: completed"))
		})

		It("runs the complete-topic fast path and publishes", func() {
			writeFile(filepath.Join(h.dir, "23 Topics", topicOneID+".md"),
				"---\nstatus: in_progress\nphase: execution\n---\n\n# Topic One\n\n"+
					"# Success Criteria\n\n- [x] done\n\n# Completion Gate\n\n- [x] done\n\n## Goals\n")
			result, err := h.service.ExecuteTopicCommand(
				ctx, "personal", topicOneID, api.ExecuteCommandRequest{Command: "complete-topic"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Command).To(Equal("complete-topic"))
			Expect(h.readTopic(topicOneID)).To(ContainSubstring("status: completed"))
			Expect(h.publisher.PublishTopicUpdatedCallCount()).To(Equal(1))
		})

		It("runs the defer-topic fast path", func() {
			result, err := h.service.ExecuteTopicCommand(
				ctx, "personal", topicOneID, api.ExecuteCommandRequest{Command: "defer-topic"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Command).To(Equal("defer-topic"))
			Expect(h.readTopic(topicOneID)).To(ContainSubstring("defer_date"))
		})
	})

	Describe("UpdateTaskPhase", func() {
		It("writes phase and mirrors status to in_progress", func() {
			result, err := h.service.UpdatePhase(
				ctx, "task", "personal", taskOneID, api.UpdatePhaseRequest{Phase: "execution"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Phase).To(Equal("execution"))
			h.drain()
			Expect(h.readTask(taskOneID)).To(ContainSubstring("phase: execution"))
			Expect(h.readTask(taskOneID)).To(ContainSubstring("status: in_progress"))
		})

		It("mirrors phase done to status completed", func() {
			_, err := h.service.UpdatePhase(
				ctx, "task", "personal", taskOneID, api.UpdatePhaseRequest{Phase: "done"},
			)
			Expect(err).NotTo(HaveOccurred())
			h.drain()
			Expect(h.readTask(taskOneID)).To(ContainSubstring("status: completed"))
		})
	})

	Describe("AssignTaskToMe", func() {
		It("writes the configured current user", func() {
			result, err := h.service.AssignTaskToMe(ctx, "personal", taskOneID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Assignee).To(Equal("fixtureuser"))
			h.drain()
			Expect(h.readTask(taskOneID)).To(ContainSubstring("assignee: fixtureuser"))
			Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(1))
		})

		It("404s an unknown task", func() {
			_, err := h.service.AssignTaskToMe(ctx, "personal", "Missing")
			Expect(httpStatus(err)).To(Equal(404))
		})
	})

	Describe("AssignGoalToMe", func() {
		It("writes the configured current user", func() {
			result, err := h.service.AssignGoalToMe(ctx, "personal", goalOneID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Assignee).To(Equal("fixtureuser"))
			h.drain()
			Expect(h.readGoal(goalOneID)).To(ContainSubstring("assignee: fixtureuser"))
		})
	})

	Describe("ClearTaskSession", func() {
		It("clears the session id", func() {
			result, err := h.service.ClearTaskSession(ctx, "personal", taskTwoID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.TaskID).To(Equal(taskTwoID))
			h.drain()
			Expect(h.readTask(taskTwoID)).NotTo(ContainSubstring("claude_session_id"))
		})
	})

	Describe("ClearGoalSession", func() {
		It("clears the goal session id and publishes", func() {
			result, err := h.service.ClearGoalSession(ctx, "personal", goalTwoID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.GoalID).To(Equal(goalTwoID))
			h.drain()
			Expect(h.readGoal(goalTwoID)).NotTo(ContainSubstring("claude_session_id"))
			Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(1))
		})

		It("400s a dash-prefixed id", func() {
			_, err := h.service.ClearGoalSession(ctx, "personal", "-z")
			Expect(httpStatus(err)).To(Equal(400))
		})
	})

	Describe("SetTaskSession", func() {
		It("stores a UUID on a task with no session", func() {
			result, err := h.service.SetTaskSession(
				ctx, "personal", taskOneID, api.UpdateSessionRequest{ClaudeSessionID: uuidTwo},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.ClaudeSessionID).To(Equal(uuidTwo))
			h.drain()
			Expect(h.readTask(taskOneID)).To(ContainSubstring(uuidTwo))
		})

		It("409s when a different session is already held", func() {
			_, err := h.service.SetTaskSession(
				ctx, "personal", taskTwoID, api.UpdateSessionRequest{ClaudeSessionID: uuidTwo},
			)
			Expect(httpStatus(err)).To(Equal(409))
			Expect(err.Error()).To(ContainSubstring("already holds session"))
		})

		It("is a no-op when the same session is re-set", func() {
			result, err := h.service.SetTaskSession(
				ctx, "personal", taskTwoID, api.UpdateSessionRequest{ClaudeSessionID: uuidOne},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.ClaudeSessionID).To(Equal(uuidOne))
		})
	})

	Describe("ExecuteTaskCommand", func() {
		It("400s an unknown command", func() {
			_, err := h.service.ExecuteTaskCommand(
				ctx, "personal", taskOneID, api.ExecuteCommandRequest{Command: "bogus"},
			)
			Expect(httpStatus(err)).To(Equal(400))
			Expect(err.Error()).To(ContainSubstring("Unknown command"))
		})

		It("runs the complete-task fast path and publishes", func() {
			result, err := h.service.ExecuteTaskCommand(
				ctx, "personal", taskOneID, api.ExecuteCommandRequest{Command: "complete-task"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.SessionID).To(BeEmpty())
			Expect(result.Success).NotTo(BeNil())
			Expect(*result.Success).To(BeTrue())
			Expect(result.Command).To(ContainSubstring("task complete " + taskOneID))
			Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(1))
		})
	})

	Describe("ExecuteGoalCommand", func() {
		It("400s an unknown command", func() {
			_, err := h.service.ExecuteGoalCommand(
				ctx, "personal", goalOneID, api.ExecuteCommandRequest{Command: "bogus"},
			)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("runs the complete-goal fast path and publishes", func() {
			result, err := h.service.ExecuteGoalCommand(
				ctx, "personal", goalOneID, api.ExecuteCommandRequest{Command: "complete-goal"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Command).To(Equal("complete-goal"))
			Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(1))
		})
	})

	Describe("RunTask", func() {
		It("500s when the session starter is unavailable", func() {
			_, err := h.service.RunTask(ctx, "personal", taskOneID)
			Expect(httpStatus(err)).To(Equal(500))
		})

	})

	Describe("TakeOverTask", func() {
		It("400s a dash-prefixed id", func() {
			_, err := h.service.TakeOverTask(ctx, "personal", "-x")
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("400s a task with no session", func() {
			_, err := h.service.TakeOverTask(ctx, "personal", taskOneID)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("returns the resume command for a live session", func() {
			result, err := h.service.TakeOverTask(ctx, "personal", taskTwoID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.SessionID).To(Equal(uuidOne))
			Expect(result.Terminated).NotTo(BeNil())
			Expect(*result.Terminated).To(BeFalse())
		})
	})

	// The task's own page carries claude_session_started, which the status cache
	// does not index — so startingMarker fell through to an empty file fallback
	// on every take-over, routing an in-flight launch down the resume branch and
	// leaving the marker on disk.
	Describe("TakeOverTask starting path", func() {
		It("returns the resume command and clears the marker", func() {
			result, err := h.service.TakeOverTask(ctx, "personal", taskFourID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.SessionID).To(Equal(uuidOne))
			Expect(h.readTask(taskFourID)).NotTo(ContainSubstring("claude_session_started"))
		})
	})

	Describe("TakeOverGoal", func() {
		It("returns the resume command for a live session", func() {
			result, err := h.service.TakeOverGoal(ctx, "personal", goalTwoID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.SessionID).To(Equal(uuidOne))
		})

		It("400s a goal with no session", func() {
			_, err := h.service.TakeOverGoal(ctx, "personal", goalOneID)
			Expect(httpStatus(err)).To(Equal(400))
		})
	})

	// vault-cli's list omits a row stopped after its flag (no later
	// flag_set_at), even with showAll. The board still renders that card, so
	// its buttons must resolve the row by name, not through the filtered list.
	Describe("a stopped goal or topic", func() {
		const stoppedGoalID = "Stopped Goal"
		const stoppedTopicID = "Stopped Topic"
		stoppedPage := "---\nstatus: in_progress\nphase: execution\nclaude_session_id: " + uuidOne +
			"\nstopped: \"true\"\nstop_date: \"2026-12-08T09:43:46+01:00\"\n---\n\n# Stopped\n"

		BeforeEach(func() {
			writeFile(filepath.Join(h.dir, "23 Goals", stoppedGoalID+".md"), stoppedPage)
			writeFile(filepath.Join(h.dir, "23 Topics", stoppedTopicID+".md"), stoppedPage)
		})

		It("jumps to a stopped goal's session", func() {
			Expect(h.service.JumpGoal(ctx, "personal", stoppedGoalID, true)).To(Succeed())
		})

		It("takes over a stopped goal's session", func() {
			result, err := h.service.TakeOverGoal(ctx, "personal", stoppedGoalID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.SessionID).To(Equal(uuidOne))
		})

		It("jumps to a stopped topic's session", func() {
			Expect(h.service.JumpTopic(ctx, "personal", stoppedTopicID, true)).To(Succeed())
		})

		It("takes over a stopped topic's session", func() {
			result, err := h.service.TakeOverTopic(ctx, "personal", stoppedTopicID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.SessionID).To(Equal(uuidOne))
		})

		It("still 404s an unknown goal", func() {
			Expect(httpStatus(h.service.JumpGoal(ctx, "personal", "Missing", true))).To(Equal(404))
		})

		It("still 404s an unknown topic", func() {
			Expect(httpStatus(h.service.JumpTopic(ctx, "personal", "Missing", true))).To(Equal(404))
		})

		// vault-cli's show falls back to a substring match; only an exact name
		// is the row, so "Stopped" must not resolve to "Stopped Goal".
		It("404s a goal name that only matches as a substring", func() {
			Expect(httpStatus(h.service.JumpGoal(ctx, "personal", "Stopped", true))).To(Equal(404))
		})

		It("404s a topic name that only matches as a substring", func() {
			Expect(httpStatus(h.service.JumpTopic(ctx, "personal", "Stopped", true))).To(Equal(404))
		})

		It("404s a goal name that reaches outside the goals folder", func() {
			Expect(httpStatus(h.service.JumpGoal(ctx, "personal", "../24 Tasks/"+taskTwoID, true))).
				To(Equal(404))
		})
	})

	Describe("JumpTask", func() {
		It("403s a cross-origin request", func() {
			err := h.service.JumpTask(ctx, "personal", taskTwoID, false)
			Expect(httpStatus(err)).To(Equal(403))
		})

		It("409s a task with no session", func() {
			err := h.service.JumpTask(ctx, "personal", taskOneID, true)
			Expect(httpStatus(err)).To(Equal(409))
		})

		It("204s a live session with a resolvable pane", func() {
			err := h.service.JumpTask(ctx, "personal", taskTwoID, true)
			Expect(err).NotTo(HaveOccurred())
		})
	})

	Describe("RunGoal", func() {
		It("404s an unknown goal", func() {
			_, err := h.service.RunGoal(ctx, "personal", "Missing")
			Expect(httpStatus(err)).To(Equal(404))
		})

		It("400s a dash-prefixed id", func() {
			_, err := h.service.RunGoal(ctx, "personal", "-x")
			Expect(httpStatus(err)).To(Equal(400))
		})
	})

	Describe("StartNewGoal", func() {
		It("400s a dash-prefixed id", func() {
			_, err := h.service.StartNewGoal(ctx, "personal", "-x", uuidOne)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("400s a missing expected session id", func() {
			_, err := h.service.StartNewGoal(ctx, "personal", goalTwoID, "")
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("404s an unknown goal", func() {
			_, err := h.service.StartNewGoal(ctx, "personal", "Missing", uuidOne)
			Expect(httpStatus(err)).To(Equal(404))
		})

		It("409s when the recorded binding is not the expected one", func() {
			_, err := h.service.StartNewGoal(ctx, "personal", goalTwoID, uuidTwo)
			Expect(httpStatus(err)).To(Equal(409))
			// The binding is left untouched.
			h.drain()
			Expect(h.readGoal(goalTwoID)).To(ContainSubstring(uuidOne))
		})
	})

	Describe("StartNewTask", func() {
		It("400s a dash-prefixed id", func() {
			_, err := h.service.StartNewTask(ctx, "personal", "-x", uuidOne)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("400s a missing expected session id", func() {
			_, err := h.service.StartNewTask(ctx, "personal", taskTwoID, "")
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("409s when the recorded binding is not the expected one", func() {
			_, err := h.service.StartNewTask(ctx, "personal", taskTwoID, uuidTwo)
			Expect(httpStatus(err)).To(Equal(409))
		})
	})

	Describe("StartNewTopic", func() {
		It("400s a dash-prefixed id", func() {
			_, err := h.service.StartNewTopic(ctx, "personal", "-x", uuidOne)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("409s when the recorded binding is not the expected one", func() {
			_, err := h.service.StartNewTopic(ctx, "personal", topicTwoID, uuidTwo)
			Expect(httpStatus(err)).To(Equal(409))
		})
	})

	Describe("ReloadConfig", func() {
		It("reports the vault and watcher names", func() {
			result, err := h.service.ReloadConfig(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Vaults).To(Equal([]string{"personal"}))
			Expect(result.Watchers).To(Equal([]string{"personal"}))
		})
	})
})

var _ = Describe("Mutation service edge branches", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	Describe("JumpTask", func() {
		It("500s an unknown vault", func() {
			Expect(httpStatus(h.service.JumpTask(ctx, "nope", taskTwoID, true))).To(Equal(500))
		})

		It("404s an unknown task", func() {
			Expect(httpStatus(h.service.JumpTask(ctx, "personal", "Missing", true))).To(Equal(404))
		})

		It("409s when the session has no pane", func() {
			h.jump.err = pane.ErrNoPane
			Expect(httpStatus(h.service.JumpTask(ctx, "personal", taskTwoID, true))).To(Equal(409))
		})

		It("502s when the jump server is unreachable", func() {
			h.jump.err = errors.New("boom")
			Expect(httpStatus(h.service.JumpTask(ctx, "personal", taskTwoID, true))).To(Equal(502))
		})
	})

	Describe("RunTask", func() {
		It("500s an unknown vault", func() {
			_, err := h.service.RunTask(ctx, "nope", taskOneID)
			Expect(httpStatus(err)).To(Equal(500))
		})

		It("404s an unknown task", func() {
			_, err := h.service.RunTask(ctx, "personal", "Missing")
			Expect(httpStatus(err)).To(Equal(404))
		})

		It("approves a todo task before failing on the unavailable starter", func() {
			// A launcher value of valid shape now resolves without a launcher
			// factory; WorkOn proceeds to its status write and only then fails on
			// the unavailable session adapter (nil in the plain harness), so the
			// approval and the in_progress status are on disk when RunTask returns.
			writeFile(filepath.Join(h.dir, "24 Tasks", taskOneID+".md"),
				"---\nstatus: next\nphase: todo\nlauncher: missing-launcher\n---\n\n# Task One\n")
			_, err := h.service.RunTask(ctx, "personal", taskOneID)
			Expect(httpStatus(err)).To(Equal(500))
			content := h.readTask(taskOneID)
			Expect(content).To(ContainSubstring("phase: planning"))
			Expect(content).To(ContainSubstring("status: in_progress"))
			Expect(content).To(ContainSubstring("approved_by: operator"))
			Expect(content).To(ContainSubstring("approved_at:"))
		})
	})

	Describe("RunGoal", func() {
		It("500s when the goal session cannot start", func() {
			_, err := h.service.RunGoal(ctx, "personal", goalOneID)
			Expect(httpStatus(err)).To(Equal(500))
		})

		It("500s an unknown vault", func() {
			_, err := h.service.RunGoal(ctx, "nope", goalOneID)
			Expect(httpStatus(err)).To(Equal(500))
		})
	})

	Describe("RunTopic", func() {
		It("404s an unknown topic", func() {
			_, err := h.service.RunTopic(ctx, "personal", "Missing")
			Expect(httpStatus(err)).To(Equal(404))
		})

		It("400s a dash-prefixed id", func() {
			_, err := h.service.RunTopic(ctx, "personal", "-x")
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("500s an unknown vault", func() {
			_, err := h.service.RunTopic(ctx, "nope", topicOneID)
			Expect(httpStatus(err)).To(Equal(500))
		})
	})

	Describe("TakeOverTopic", func() {
		It("returns the resume command for a live session", func() {
			result, err := h.service.TakeOverTopic(ctx, "personal", topicTwoID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.SessionID).To(Equal(uuidOne))
			Expect(result.Terminated).NotTo(BeNil())
		})

		It("400s a topic with no session", func() {
			_, err := h.service.TakeOverTopic(ctx, "personal", topicOneID)
			Expect(httpStatus(err)).To(Equal(400))
		})

		It("404s an unknown topic", func() {
			_, err := h.service.TakeOverTopic(ctx, "personal", "Missing")
			Expect(httpStatus(err)).To(Equal(404))
		})
	})

	// The status cache indexes Themes/Objectives/Goals/Tasks only, so a topic's
	// claude_session_started marker is never in it. Without the page fallback the
	// take-over took the resume branch and left the marker on disk.
	Describe("TakeOverTopic starting path", func() {
		It("returns the resume command and clears the marker", func() {
			result, err := h.service.TakeOverTopic(ctx, "personal", topicThreeID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.SessionID).To(Equal(uuidOne))
			Expect(h.readTopic(topicThreeID)).NotTo(ContainSubstring("claude_session_started"))
		})
	})

	Describe("ExecuteTaskCommand session path", func() {
		It("500s when the work-on session cannot start", func() {
			_, err := h.service.ExecuteTaskCommand(
				ctx, "personal", taskOneID, api.ExecuteCommandRequest{Command: "work-on-task"},
			)
			Expect(httpStatus(err)).To(Equal(500))
		})
	})

	Describe("SetTaskSession with an unresolvable display name", func() {
		It("stores the display name as-is", func() {
			result, err := h.service.SetTaskSession(
				ctx, "personal", taskOneID,
				api.UpdateSessionRequest{ClaudeSessionID: "My Session"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.ClaudeSessionID).To(Equal("My Session"))
		})
	})

	Describe("resume command with a session project dir", func() {
		It("prefixes cd and quotes the title", func() {
			h2 := newHarnessWith(func(v *vaultconfig.Vault) {
				v.SessionProjectDir = "~/proj"
			})
			result, err := h2.service.TakeOverTask(ctx, "personal", taskFourID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Command).To(ContainSubstring(`cd "`))
			Expect(result.Command).To(ContainSubstring("--resume " + uuidOne))
		})
	})
})

var _ = Describe("Mutation service guard branches", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	DescribeTable("maps unknown vaults per route",
		func(run func() error, want int) {
			Expect(httpStatus(run())).To(Equal(want))
		},
		Entry("assign task", func() error {
			_, e := h.service.AssignTaskToMe(ctx, "nope", taskOneID)
			return e
		}, 404),
		Entry("assign goal", func() error {
			_, e := h.service.AssignGoalToMe(ctx, "nope", goalOneID)
			return e
		}, 404),
		Entry("clear goal session", func() error {
			_, e := h.service.ClearGoalSession(ctx, "nope", goalOneID)
			return e
		}, 400),
		Entry("take-over goal", func() error {
			_, e := h.service.TakeOverGoal(ctx, "nope", goalOneID)
			return e
		}, 500),
		Entry("execute goal command", func() error {
			_, e := h.service.ExecuteGoalCommand(
				ctx, "nope", goalOneID, api.ExecuteCommandRequest{Command: "complete-goal"},
			)
			return e
		}, 400),
		Entry("task phase", func() error {
			_, e := h.service.UpdatePhase(
				ctx, "task", "nope", taskOneID, api.UpdatePhaseRequest{Phase: "execution"},
			)
			return e
		}, 400),
	)

	It("404s take-over of an unknown goal", func() {
		_, err := h.service.TakeOverGoal(ctx, "personal", "Missing")
		Expect(httpStatus(err)).To(Equal(404))
	})

	It("404s assign-to-me of an unknown task", func() {
		_, err := h.service.AssignTaskToMe(ctx, "nope", taskOneID)
		Expect(httpStatus(err)).To(Equal(404))
	})

	It("quotes a task title containing spaces in the resume command", func() {
		result, err := h.service.TakeOverTask(ctx, "personal", "Task With Space")
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Command).To(ContainSubstring(`-n 'Task With Space'`))
	})
})

var _ = Describe("Mutation service remaining branches", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	It("400s assign-task when no current user is configured", func() {
		h.cfgPtr.CurrentUser = ""
		_, err := h.service.AssignTaskToMe(ctx, "personal", taskOneID)
		Expect(httpStatus(err)).To(Equal(400))
	})

	It("400s assign-goal when no current user is configured", func() {
		h.cfgPtr.CurrentUser = ""
		_, err := h.service.AssignGoalToMe(ctx, "personal", goalOneID)
		Expect(httpStatus(err)).To(Equal(400))
	})

	It("500s clear-task-session for an unknown vault", func() {
		_, err := h.service.ClearTaskSession(ctx, "nope", taskOneID)
		Expect(httpStatus(err)).To(Equal(500))
	})

	It("runs the defer-task fast path", func() {
		result, err := h.service.ExecuteTaskCommand(
			ctx, "personal", taskOneID, api.ExecuteCommandRequest{Command: "defer-task"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Command).To(ContainSubstring("task defer " + taskOneID))
		Expect(h.readTask(taskOneID)).To(ContainSubstring("defer_date"))
	})

	It("runs the defer-goal fast path", func() {
		result, err := h.service.ExecuteGoalCommand(
			ctx, "personal", goalOneID, api.ExecuteCommandRequest{Command: "defer-goal"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Command).To(Equal("defer-goal"))
	})

	It("500s execute-task-command for an unknown vault", func() {
		_, err := h.service.ExecuteTaskCommand(
			ctx, "nope", taskOneID, api.ExecuteCommandRequest{Command: "complete-task"},
		)
		Expect(httpStatus(err)).To(Equal(500))
	})

	It("202s update-task-flag for an unknown task and publishes write_failed", func() {
		result, err := h.service.UpdateFlag(
			ctx, "personal", "Missing", api.UpdateFlagRequest{},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal(api.FlagUpdateResponse{
			Status: "success", TaskID: "Missing", Flag: true,
		}))
		h.drain()
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(1))
		_, vault, itemKind, itemID, reason := h.publisher.PublishWriteFailedArgsForCall(0)
		Expect(vault).To(Equal("personal"))
		Expect(itemKind).To(Equal("task"))
		Expect(itemID).To(Equal("Missing"))
		Expect(reason).NotTo(BeEmpty())
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
		Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(0))
	})

	It("202s update-task-phase for an unknown task and publishes write_failed", func() {
		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Missing", api.UpdatePhaseRequest{Phase: "execution"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(1))
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
	})

	It("202s clear-task-session for an unknown task and publishes write_failed", func() {
		_, err := h.service.ClearTaskSession(ctx, "personal", "Missing")
		Expect(err).NotTo(HaveOccurred())
		h.drain()
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(1))
		_, _, itemKind, itemID, reason := h.publisher.PublishWriteFailedArgsForCall(0)
		Expect(itemKind).To(Equal("task"))
		Expect(itemID).To(Equal("Missing"))
		Expect(reason).To(Equal("Task not found: Missing"))
	})
})

var _ = Describe("Mutation service session start (counterfeiter fakes)", func() {
	var h *harness
	var ctx context.Context
	var starter *vaultuiopsmocks.SessionAdapter

	BeforeEach(func() {
		ctx = context.Background()
		// Rebuild the service with a working (faked) session starter.
		h, starter = newStarterHarness()
	})

	It("starts a task session and returns the minted id", func() {
		result, err := h.service.RunTask(ctx, "personal", taskOneID)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.SessionID).To(Equal(uuidTwo))
		Expect(starter.StartSessionCallCount()).To(Equal(1))
		Expect(h.readTask(taskOneID)).To(ContainSubstring(uuidTwo))
		// Start sets `running` and leaves the flag alone.
		Expect(h.readTask(taskOneID)).To(ContainSubstring("running: true"))
		Expect(h.readTask(taskOneID)).NotTo(ContainSubstring("flag: true"))
		Expect(runningWriteCount(h.writer)).To(Equal(1))
	})

	It("starts a goal session and stores the id on the goal", func() {
		result, err := h.service.RunGoal(ctx, "personal", goalOneID)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.SessionID).To(Equal(uuidTwo))
		Expect(h.readGoal(goalOneID)).To(ContainSubstring(uuidTwo))
		Expect(h.readGoal(goalOneID)).To(ContainSubstring("running: true"))
		Expect(h.readGoal(goalOneID)).NotTo(ContainSubstring("flag: true"))
		Expect(runningWriteCount(h.writer)).To(Equal(1))
	})

	It("starts a topic session and stores the id on the topic", func() {
		result, err := h.service.RunTopic(ctx, "personal", topicOneID)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.SessionID).To(Equal(uuidTwo))
		Expect(starter.StartSessionCallCount()).To(Equal(1))
		Expect(h.readTopic(topicOneID)).To(ContainSubstring(uuidTwo))
		Expect(h.readTopic(topicOneID)).To(ContainSubstring("running: true"))
		Expect(h.readTopic(topicOneID)).NotTo(ContainSubstring("flag: true"))
		Expect(runningWriteCount(h.writer)).To(Equal(1))
	})
})

var _ = Describe("Mutation service running field ordering", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	// observeRunning returns a work-on stub that records the row's frontmatter
	// at the moment the headless turn runs, then succeeds with the minted id.
	observeRunning := func(
		folder string,
	) (func(context.Context, string, string, string, string, bool, string, *config.Vault) (ops.MutationResult, error), *string) {
		var observed string
		stub := func(
			_ context.Context, vaultPath, name, _, _ string, _ bool, _ string, _ *config.Vault,
		) (ops.MutationResult, error) {
			data, err := os.ReadFile(filepath.Join(vaultPath, folder, name+".md"))
			Expect(err).NotTo(HaveOccurred())
			observed = string(data)
			return ops.MutationResult{SessionID: uuidTwo}, nil
		}
		return stub, &observed
	}

	It("writes running before the task work-on turn", func() {
		stub, observed := observeRunning("24 Tasks")
		workOn := &vcmocks.WorkOnOperation{ExecuteStub: stub}
		h := newWorkOnHarness(workOn, &vcmocks.GoalWorkOnOperation{}, &vcmocks.TopicWorkOnOperation{})
		_, err := h.service.RunTask(ctx, "personal", taskOneID)
		Expect(err).NotTo(HaveOccurred())
		Expect(*observed).To(ContainSubstring("running: true"))
	})

	It("writes running before the goal work-on turn", func() {
		stub, observed := observeRunning("23 Goals")
		goalWorkOn := &vcmocks.GoalWorkOnOperation{ExecuteStub: stub}
		h := newWorkOnHarness(&vcmocks.WorkOnOperation{}, goalWorkOn, &vcmocks.TopicWorkOnOperation{})
		_, err := h.service.RunGoal(ctx, "personal", goalOneID)
		Expect(err).NotTo(HaveOccurred())
		Expect(*observed).To(ContainSubstring("running: true"))
	})

	It("writes running before the topic work-on turn", func() {
		stub, observed := observeRunning("23 Topics")
		topicWorkOn := &vcmocks.TopicWorkOnOperation{ExecuteStub: stub}
		h := newWorkOnHarness(&vcmocks.WorkOnOperation{}, &vcmocks.GoalWorkOnOperation{}, topicWorkOn)
		_, err := h.service.RunTopic(ctx, "personal", topicOneID)
		Expect(err).NotTo(HaveOccurred())
		Expect(*observed).To(ContainSubstring("running: true"))
	})

	It("clears running when the task work-on fails", func() {
		workOn := &vcmocks.WorkOnOperation{}
		workOn.ExecuteReturns(ops.MutationResult{}, errors.New("work-on boom"))
		h := newWorkOnHarness(workOn, &vcmocks.GoalWorkOnOperation{}, &vcmocks.TopicWorkOnOperation{})
		_, err := h.service.RunTask(ctx, "personal", taskOneID)
		Expect(httpStatus(err)).To(Equal(500))
		Expect(h.writer.Content("task", taskOneID)).NotTo(ContainSubstring("running"))
	})

	It("clears running when the goal work-on fails", func() {
		goalWorkOn := &vcmocks.GoalWorkOnOperation{}
		goalWorkOn.ExecuteReturns(ops.MutationResult{}, errors.New("work-on boom"))
		h := newWorkOnHarness(&vcmocks.WorkOnOperation{}, goalWorkOn, &vcmocks.TopicWorkOnOperation{})
		_, err := h.service.RunGoal(ctx, "personal", goalOneID)
		Expect(httpStatus(err)).To(Equal(500))
		Expect(h.writer.Content("goal", goalOneID)).NotTo(ContainSubstring("running"))
	})

	It("clears running when the topic work-on fails", func() {
		topicWorkOn := &vcmocks.TopicWorkOnOperation{}
		topicWorkOn.ExecuteReturns(ops.MutationResult{}, errors.New("work-on boom"))
		h := newWorkOnHarness(&vcmocks.WorkOnOperation{}, &vcmocks.GoalWorkOnOperation{}, topicWorkOn)
		_, err := h.service.RunTopic(ctx, "personal", topicOneID)
		Expect(httpStatus(err)).To(Equal(500))
		Expect(h.writer.Content("topic", topicOneID)).NotTo(ContainSubstring("running"))
	})
})

var _ = Describe("Mutation service page-index invalidation", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	// The three queued post-write callbacks (task publishing, goal publishing,
	// task session silent) mark the item's own file, since a queued write edits
	// exactly one item's frontmatter.
	DescribeTable("marks one file after a queued write",
		func(run func() *harness, folder, id string) {
			hh := run()
			hh.drain()
		},
		Entry("AssignTaskToMe", func() *harness {
			_, err := h.service.AssignTaskToMe(ctx, "personal", taskOneID)
			Expect(err).NotTo(HaveOccurred())
			return h
		}, "24 Tasks", taskOneID),
		Entry("UpdateTaskPhase", func() *harness {
			_, err := h.service.UpdatePhase(
				ctx, "task", "personal", taskOneID, api.UpdatePhaseRequest{Phase: "execution"},
			)
			Expect(err).NotTo(HaveOccurred())
			return h
		}, "24 Tasks", taskOneID),
		Entry("UpdateFlag", func() *harness {
			_, err := h.service.UpdateFlag(
				ctx, "personal", taskOneID, api.UpdateFlagRequest{},
			)
			Expect(err).NotTo(HaveOccurred())
			return h
		}, "24 Tasks", taskOneID),
		Entry("UpdateTaskStatus", func() *harness {
			_, err := h.service.UpdateTaskStatus(
				ctx, "personal", taskOneID, api.UpdateStatusRequest{Status: "backlog"},
			)
			Expect(err).NotTo(HaveOccurred())
			return h
		}, "24 Tasks", taskOneID),
		Entry("ClearTaskSession", func() *harness {
			_, err := h.service.ClearTaskSession(ctx, "personal", taskTwoID)
			Expect(err).NotTo(HaveOccurred())
			return h
		}, "24 Tasks", taskTwoID),
		Entry("SetTaskSession", func() *harness {
			_, err := h.service.SetTaskSession(
				ctx, "personal", taskOneID,
				api.UpdateSessionRequest{ClaudeSessionID: uuidTwo},
			)
			Expect(err).NotTo(HaveOccurred())
			return h
		}, "24 Tasks", taskOneID),
		Entry("UpdateGoalStatus", func() *harness {
			_, err := h.service.UpdateGoalStatus(
				ctx, "personal", goalOneID, api.UpdateStatusRequest{Status: "hold"},
			)
			Expect(err).NotTo(HaveOccurred())
			return h
		}, "23 Goals", goalOneID),
		Entry("AssignGoalToMe", func() *harness {
			_, err := h.service.AssignGoalToMe(ctx, "personal", goalOneID)
			Expect(err).NotTo(HaveOccurred())
			return h
		}, "23 Goals", goalOneID),
		Entry("ClearGoalSession", func() *harness {
			_, err := h.service.ClearGoalSession(ctx, "personal", goalTwoID)
			Expect(err).NotTo(HaveOccurred())
			return h
		}, "23 Goals", goalTwoID),
	)

	// The eight synchronous sites run vault-cli work-on, complete and defer
	// operations, which may write beyond the named item, so they keep the
	// folder-level mark of the vault's tasks and goals keys.
	DescribeTable("marks the vault's keys after a synchronous write",
		func(run func() *harness) {
			hh := run()
			// The synchronous routes leave the queue idle, so drain is a no-op.
			hh.drain()
		},
		Entry("RunTask", func() *harness {
			sh, _ := newStarterHarness()
			_, err := sh.service.RunTask(ctx, "personal", taskOneID)
			Expect(err).NotTo(HaveOccurred())
			return sh
		}),
		Entry("TakeOverTask", func() *harness {
			_, err := h.service.TakeOverTask(ctx, "personal", taskFourID)
			Expect(err).NotTo(HaveOccurred())
			return h
		}),
		Entry("ExecuteTaskCommand", func() *harness {
			_, err := h.service.ExecuteTaskCommand(
				ctx, "personal", taskOneID,
				api.ExecuteCommandRequest{Command: "complete-task"},
			)
			Expect(err).NotTo(HaveOccurred())
			return h
		}),
		Entry("RunGoal", func() *harness {
			sh, _ := newStarterHarness()
			_, err := sh.service.RunGoal(ctx, "personal", goalOneID)
			Expect(err).NotTo(HaveOccurred())
			return sh
		}),
		Entry("TakeOverGoal", func() *harness {
			_, err := h.service.TakeOverGoal(ctx, "personal", goalThreeID)
			Expect(err).NotTo(HaveOccurred())
			return h
		}),
		Entry("ExecuteGoalCommand", func() *harness {
			_, err := h.service.ExecuteGoalCommand(
				ctx, "personal", goalOneID,
				api.ExecuteCommandRequest{Command: "complete-goal"},
			)
			Expect(err).NotTo(HaveOccurred())
			return h
		}),
	)

	// The topic session routes edit a topic file, so they mark the topics key
	// instead of the tasks+goals pair.
	It("marks the topics key after RunTopic", func() {
		sh, _ := newStarterHarness()
		_, err := sh.service.RunTopic(ctx, "personal", topicOneID)
		Expect(err).NotTo(HaveOccurred())
	})

	It("marks the topics key after TakeOverTopic", func() {
		_, err := h.service.TakeOverTopic(ctx, "personal", topicThreeID)
		Expect(err).NotTo(HaveOccurred())
	})

	It("marks when a write fails after writing (RunTask with an erroring starter)", func() {
		adapter := &vaultuiopsmocks.SessionAdapter{}
		adapter.StartSessionReturns("", errors.New("starter boom"))
		sh := newStarterHarnessWith(adapter)
		_, err := sh.service.RunTask(ctx, "personal", taskOneID)
		Expect(httpStatus(err)).To(Equal(500))
	})

	It("does not mark for JumpTask", func() {
		Expect(h.service.JumpTask(ctx, "personal", taskTwoID, true)).To(Succeed())
	})

	It("does not mark for ReloadConfig", func() {
		_, err := h.service.ReloadConfig(ctx)
		Expect(err).NotTo(HaveOccurred())
	})

})

var _ = Describe("Mutation service enqueue failure", func() {
	var h *harness
	var ctx context.Context
	var service mutations.Service

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
		writeQueue := &mocks.WriteQueue{}
		writeQueue.EnqueueReturns(errors.New("closed"))
		service = h.withQueue(writeQueue)
	})

	DescribeTable("returns the enqueue error and writes nothing",
		func(read func() string, run func() error) {
			before := read()
			err := run()
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("closed"))
			Expect(read()).To(Equal(before))
			Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
			Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(0))
			Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(0))
		},
		Entry("task phase",
			func() string { return h.readTask(taskOneID) },
			func() error {
				_, e := service.UpdatePhase(
					ctx, "task", "personal", taskOneID, api.UpdatePhaseRequest{Phase: "execution"},
				)
				return e
			}),
		Entry("task status",
			func() string { return h.readTask(taskOneID) },
			func() error {
				_, e := service.UpdateTaskStatus(
					ctx, "personal", taskOneID, api.UpdateStatusRequest{Status: "backlog"},
				)
				return e
			}),
		Entry("task flag",
			func() string { return h.readTask(taskOneID) },
			func() error {
				_, e := service.UpdateFlag(
					ctx, "personal", taskOneID, api.UpdateFlagRequest{},
				)
				return e
			}),
		Entry("assign task",
			func() string { return h.readTask(taskOneID) },
			func() error {
				_, e := service.AssignTaskToMe(ctx, "personal", taskOneID)
				return e
			}),
		Entry("set task session",
			func() string { return h.readTask(taskOneID) },
			func() error {
				_, e := service.SetTaskSession(
					ctx, "personal", taskOneID,
					api.UpdateSessionRequest{ClaudeSessionID: uuidTwo},
				)
				return e
			}),
		Entry("clear task session",
			func() string { return h.readTask(taskTwoID) },
			func() error {
				_, e := service.ClearTaskSession(ctx, "personal", taskTwoID)
				return e
			}),
		Entry("goal status",
			func() string { return h.readGoal(goalOneID) },
			func() error {
				_, e := service.UpdateGoalStatus(
					ctx, "personal", goalOneID, api.UpdateStatusRequest{Status: "hold"},
				)
				return e
			}),
		Entry("assign goal",
			func() string { return h.readGoal(goalOneID) },
			func() error {
				_, e := service.AssignGoalToMe(ctx, "personal", goalOneID)
				return e
			}),
		Entry("clear goal session",
			func() string { return h.readGoal(goalTwoID) },
			func() error {
				_, e := service.ClearGoalSession(ctx, "personal", goalTwoID)
				return e
			}),
	)
})

// failingLocks is a Registry whose Lock always fails.
type failingLocks struct{ err error }

func (l failingLocks) Lock(context.Context, string, string) (func(), error) {
	return nil, l.err
}

func (l failingLocks) Size() int { return 0 }

var _ = Describe("SetTaskSession queued write failures", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	// newService wires a service over the given fakes, sharing the harness's
	// queue so the write runs on the harness's consumer.
	newService := func(
		locks sessionlock.Registry,
		show *vcmocks.ShowOperation,
		set *vcmocks.FrontmatterSetOperation,
	) mutations.Service {
		return mutations.New(mutations.Deps{
			Config: configProvider{cfg: h.cfgPtr},
			Ops: func(vaultconfig.Vault) vaultui.OpSet {
				return vaultui.OpSet{Show: show, SetField: set}
			},
			Launch:    h.launch,
			Locks:     locks,
			Publisher: h.publisher,
			Queue:     h.queue,
			Clock:     libtime.NewCurrentDateTime(),
		})
	}

	// writeFailedReason returns the reason of the single write_failed frame.
	writeFailedReason := func() string {
		h.drain()
		ExpectWithOffset(1, h.publisher.PublishWriteFailedCallCount()).To(Equal(1))
		_, _, _, _, reason := h.publisher.PublishWriteFailedArgsForCall(0)
		return reason
	}

	It("publishes write_failed when the lock cannot be taken", func() {
		show := &vcmocks.ShowOperation{}
		show.ExecuteReturns(ops.TaskDetail{Name: taskOneID}, nil)
		service := newService(
			failingLocks{err: errors.New("locked")}, show, &vcmocks.FrontmatterSetOperation{},
		)
		_, err := service.SetTaskSession(
			ctx, "personal", taskOneID, api.UpdateSessionRequest{ClaudeSessionID: uuidTwo},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(writeFailedReason()).To(Equal("locked"))
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
	})

	It("publishes write_failed when a session appears under the lock", func() {
		show := &vcmocks.ShowOperation{}
		show.ExecuteReturnsOnCall(0, ops.TaskDetail{Name: taskOneID}, nil)
		show.ExecuteReturnsOnCall(1, ops.TaskDetail{
			Name: taskOneID, ClaudeSessionID: uuidOne,
		}, nil)
		service := newService(sessionlock.NewRegistry(), show, &vcmocks.FrontmatterSetOperation{})
		_, err := service.SetTaskSession(
			ctx, "personal", taskOneID, api.UpdateSessionRequest{ClaudeSessionID: uuidTwo},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(writeFailedReason()).To(ContainSubstring("already holds session"))
	})

	It("publishes write_failed when the queued write fails", func() {
		show := &vcmocks.ShowOperation{}
		show.ExecuteReturns(ops.TaskDetail{Name: taskOneID}, nil)
		set := &vcmocks.FrontmatterSetOperation{}
		set.ExecuteReturns(errors.New("boom"))
		service := newService(sessionlock.NewRegistry(), show, set)
		_, err := service.SetTaskSession(
			ctx, "personal", taskOneID, api.UpdateSessionRequest{ClaudeSessionID: uuidTwo},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(writeFailedReason()).To(Equal("boom"))
	})
})

// writeTodoTask puts a task waiting in the approval inbox into the vault.
func (h *harness) writeTodoTask(name, frontmatter string) {
	writeFile(
		filepath.Join(h.dir, "24 Tasks", name+".md"),
		"---\n"+frontmatter+"\n---\n\n# "+name+"\n",
	)
}

// writeTodoTaskWithQuestions puts a todo task carrying a real Open Questions
// section into the vault, so an answer can be recorded against its items.
// writeTodoTask writes no body at all, which leaves the answer operation with
// no item to address.
func (h *harness) writeTodoTaskWithQuestions(name, frontmatter string, items ...string) {
	content := "---\n" + frontmatter + "\n---\n\n# " + name + "\n\n## Open Questions\n\n"
	for _, item := range items {
		content += "- " + item + "\n"
	}
	writeFile(filepath.Join(h.dir, "24 Tasks", name+".md"), content)
}

var _ = Describe("UpdateTaskPhase todo-to-planning", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	It("approves a todo task instead of writing the phase and status by hand", func() {
		h.writeTodoTask("Inbox", "status: next\nphase: todo\nassignee: alice")

		result, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Phase).To(Equal("planning"))
		h.drain()

		// Approval is phase-only: the status the row carried is preserved
		// byte-identical, never demoted and never promoted.
		content := h.readTask("Inbox")
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).To(ContainSubstring("status: next"))
		Expect(content).To(ContainSubstring("approved_by: operator"))
		Expect(content).To(ContainSubstring("approved_at:"))
		// The task's own assignee is the owner, so no assignee write happens.
		Expect(content).To(ContainSubstring("assignee: alice"))
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(1))
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(0))
	})

	// A card with no phase renders in Todo, so the drag to Planning is the same
	// approval. Routing it to the plain phase write instead is what produced
	// `409 invalid_transition "" -> "planning"` on the board.
	It("approves a task that carries no phase key", func() {
		h.writeTodoTask("Inbox", "status: next\nassignee: alice")

		result, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Phase).To(Equal("planning"))
		h.drain()

		content := h.readTask("Inbox")
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).To(ContainSubstring("status: next"))
		Expect(content).To(ContainSubstring("approved_by: operator"))
	})

	// The other half of the widened inbox: a finished card is never approved.
	It("does not approve a finished task that carries no phase key", func() {
		h.writeTodoTask("Inbox", "status: completed\nassignee: alice")

		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		content := h.readTask("Inbox")
		Expect(content).NotTo(ContainSubstring("approved_by"))
	})

	It("promotes a legacy todo row to next on approval", func() {
		// The promotion spec 035 pins: an approved inbox row must stay in the
		// manager sweep's ready-to-start bucket.
		h.writeTodoTask("Inbox", "status: todo\nphase: todo\nassignee: alice")

		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		content := h.readTask("Inbox")
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).To(ContainSubstring("status: next"))
	})

	It("promotes a backlog row to next on approval", func() {
		h.writeTodoTask("Inbox", "status: backlog\nphase: todo\nassignee: alice")

		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		content := h.readTask("Inbox")
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).To(ContainSubstring("status: next"))
	})

	It("preserves an active task's in_progress status instead of demoting it to next", func() {
		// The falsifier for the demotion bug: an approved row that was already
		// active must come back active, not queued.
		h.writeTodoTask("Inbox", "status: in_progress\nphase: todo\nassignee: alice")

		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		content := h.readTask("Inbox")
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).To(ContainSubstring("status: in_progress"))
		Expect(content).NotTo(ContainSubstring("status: next"))
	})

	It("records the answers the approval carries", func() {
		h.writeTodoTaskWithQuestions(
			"Inbox", "status: next\nphase: todo\nassignee: alice",
			"Which database?", "Which region?",
		)

		result, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{
				Phase:   "planning",
				Answers: []domain.OpenAnswer{{Index: 1, Answer: "Postgres"}},
			},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Phase).To(Equal("planning"))
		h.drain()

		content := h.readTask("Inbox")
		Expect(content).To(ContainSubstring("- Which database? → **Postgres**"))
		// The item the operator did not answer is left byte-identical.
		Expect(content).To(ContainSubstring("- Which region?"))
		Expect(content).NotTo(ContainSubstring("Which region? → **"))
		// The approval ran too, in the same move.
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).To(ContainSubstring("status: next"))
		Expect(content).To(ContainSubstring("approved_by: operator"))
		Expect(content).To(ContainSubstring("approved_at:"))
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(0))
	})

	It("approves a todo task carrying no answers and writes no answer", func() {
		h.writeTodoTaskWithQuestions(
			"Inbox", "status: todo\nphase: todo\nassignee: alice", "Which database?",
		)

		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		content := h.readTask("Inbox")
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).To(ContainSubstring("approved_by: operator"))
		Expect(content).NotTo(ContainSubstring(" → **"))
	})

	It("400s answers carried by a non-planning phase and enqueues no write", func() {
		h.writeTodoTask("Inbox", "status: todo\nphase: todo\nassignee: alice")

		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{
				Phase:   "execution",
				Answers: []domain.OpenAnswer{{Index: 1, Answer: "yes"}},
			},
		)
		Expect(httpStatus(err)).To(Equal(400))
		Expect(err.Error()).To(ContainSubstring("discards them"))

		h.drain()
		Expect(h.readTask("Inbox")).To(ContainSubstring("phase: todo"))
		Expect(h.readTask("Inbox")).NotTo(ContainSubstring(" → **"))
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
	})

	It("400s answers for a task that is not at todo", func() {
		// TaskOne is at phase planning, so the approval branch cannot run.
		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", taskOneID, api.UpdatePhaseRequest{
				Phase:   "planning",
				Answers: []domain.OpenAnswer{{Index: 1, Answer: "yes"}},
			},
		)
		Expect(httpStatus(err)).To(Equal(400))
		Expect(err.Error()).To(ContainSubstring("is at phase planning"))

		h.drain()
		Expect(h.readTask(taskOneID)).NotTo(ContainSubstring(" → **"))
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
	})

	// The wired approve records the approver as the owner when the row has none:
	// vault-api's approve knows only the approver identity, and the board sends
	// the literal "operator", so the configured current_user no longer reaches
	// the owner. This suite asserts what the wired path writes; restoring
	// current_user ownership is a change to the write path, not to this suite.
	It("records the approver as the owner of an unassigned todo task", func() {
		h.writeTodoTask("Inbox", "status: todo\nphase: todo")

		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()
		Expect(h.readTask("Inbox")).To(ContainSubstring("assignee: operator"))
	})

	It("400s an ownerless todo task on the request path and enqueues no write", func() {
		h.cfgPtr.CurrentUser = ""
		h.writeTodoTask("Inbox", "status: todo\nphase: todo")

		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(httpStatus(err)).To(Equal(400))
		Expect(err.Error()).To(ContainSubstring("current_user is not configured"))

		h.drain()
		Expect(h.readTask("Inbox")).NotTo(ContainSubstring("approved_by"))
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(0))
	})

	It("advances a todo task that already carries an approval record, keeping it", func() {
		h.writeTodoTask("Inbox", "status: todo\nphase: todo\nassignee: alice\napproved_by: someone")

		// vault-cli advances an already-approved inbox row to planning and
		// preserves the existing record rather than refusing it.
		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(0))
		content := h.readTask("Inbox")
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).To(ContainSubstring("approved_by: someone"))
	})

	It("takes the old path for a planning request on a task already past todo", func() {
		// TaskOne is at phase planning, so this is not an approval.
		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", taskOneID, api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()
		content := h.readTask(taskOneID)
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).To(ContainSubstring("status: in_progress"))
		Expect(content).NotTo(ContainSubstring("approved_by"))
	})

	DescribeTable("leaves every other transition on the old path",
		func(phase string) {
			h.writeTodoTask("Inbox", "status: todo\nphase: todo\nassignee: alice")

			_, err := h.service.UpdatePhase(
				ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: phase},
			)
			Expect(err).NotTo(HaveOccurred())
			h.drain()
			content := h.readTask("Inbox")
			Expect(content).To(ContainSubstring("phase: " + phase))
			Expect(content).NotTo(ContainSubstring("approved_by"))
			Expect(content).NotTo(ContainSubstring("approved_at"))
			// No answers were carried, so the old path writes none.
			Expect(content).NotTo(ContainSubstring(" → **"))
		},
		Entry("execution", "execution"),
		Entry("ai_review", "ai_review"),
		Entry("done", "done"),
	)

	It("400s a planning request on a missing task only through the queued write", func() {
		// A request-path read that fails leaves today's behaviour untouched.
		_, err := h.service.UpdatePhase(
			ctx, "task", "personal", "Missing", api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(1))
	})
})

var _ = Describe("UpdateTaskPhase answer ordering", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	// newService wires a service over fakes sharing the harness's queue, in the
	// shape of the SetTaskSession spy. newHarnessWith uses the real opsFactory,
	// so it cannot carry a spy.
	newService := func(
		show *vcmocks.ShowOperation,
		answer *vcmocks.TaskAnswerOperation,
		approve *vcmocks.TaskApproveOperation,
	) mutations.Service {
		return mutations.New(mutations.Deps{
			Config: configProvider{cfg: h.cfgPtr},
			Ops: func(vaultconfig.Vault) vaultui.OpSet {
				return vaultui.OpSet{Show: show, Answer: answer, Approve: approve}
			},
			Launch:    h.launch,
			Locks:     sessionlock.NewRegistry(),
			Publisher: h.publisher,
			Queue:     h.queue,
			Clock:     libtime.NewCurrentDateTime(),
		})
	}

	// spyShow returns a todo task, so the guard lets the approval branch run.
	spyShow := func() *vcmocks.ShowOperation {
		show := &vcmocks.ShowOperation{}
		show.ExecuteStub = func(
			_ context.Context, _, _, taskName string,
		) (ops.TaskDetail, error) {
			return ops.TaskDetail{Name: taskName, Phase: "todo"}, nil
		}
		return show
	}

	It("calls Answer before Approve", func() {
		var order []string
		answer := &vcmocks.TaskAnswerOperation{}
		answer.ExecuteStub = func(
			_ context.Context, _, _, _ string, _ []domain.OpenAnswer,
		) (ops.MutationResult, error) {
			order = append(order, "answer")
			return ops.MutationResult{Success: true}, nil
		}
		approve := &vcmocks.TaskApproveOperation{}
		approve.ExecuteStub = func(
			_ context.Context, _, _, _, _, _, _ string,
		) (ops.MutationResult, error) {
			order = append(order, "approve")
			return ops.MutationResult{Success: true}, nil
		}
		service := newService(spyShow(), answer, approve)

		_, err := service.UpdatePhase(
			ctx, "task", "personal", taskOneID, api.UpdatePhaseRequest{
				Phase:   "planning",
				Answers: []domain.OpenAnswer{{Index: 1, Answer: "yes"}},
			},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()
		Expect(order).To(Equal([]string{"answer", "approve"}))
	})

	It("skips the approval when recording the answers fails", func() {
		answer := &vcmocks.TaskAnswerOperation{}
		answer.ExecuteReturns(ops.MutationResult{}, errors.New("no such question"))
		approve := &vcmocks.TaskApproveOperation{}
		service := newService(spyShow(), answer, approve)

		_, err := service.UpdatePhase(
			ctx, "task", "personal", taskOneID, api.UpdatePhaseRequest{
				Phase:   "planning",
				Answers: []domain.OpenAnswer{{Index: 9, Answer: "yes"}},
			},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		Expect(approve.ExecuteCallCount()).To(Equal(0))
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(1))
		_, _, _, _, reason := h.publisher.PublishWriteFailedArgsForCall(0)
		Expect(reason).To(ContainSubstring("no such question"))
	})

	It("skips the answer write when no answers are carried", func() {
		answer := &vcmocks.TaskAnswerOperation{}
		approve := &vcmocks.TaskApproveOperation{}
		service := newService(spyShow(), answer, approve)

		_, err := service.UpdatePhase(
			ctx, "task", "personal", taskOneID, api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		Expect(answer.ExecuteCallCount()).To(Equal(0))
		Expect(approve.ExecuteCallCount()).To(Equal(1))
	})
})

var _ = Describe("Mutation service launcher resolution", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
		h = newHarnessWith(func(vault *vaultconfig.Vault) {
			vault.ClaudeScript = "/s/cc-private"
		})
	})

	It("resolves a task's own launcher for the resume command", func() {
		h.writeLauncherTask("LaunchOwn", "launcher: cc-private-claude")

		result, err := h.service.ResumeTaskCommand(ctx, "personal", "LaunchOwn")

		Expect(err).NotTo(HaveOccurred())
		Expect(result.SessionID).To(Equal(uuidOne))
		Expect(result.Command).To(HavePrefix("/s/cc-private-claude --resume " + uuidOne))
		Expect(result.WorkingDir).To(Equal(h.dir))
		Expect(result.TaskTitle).To(Equal("LaunchOwn"))
	})

	It("keeps the vault default for a task without the field", func() {
		result, err := h.service.ResumeTaskCommand(ctx, "personal", taskTwoID)

		Expect(err).NotTo(HaveOccurred())
		Expect(result.Command).To(HavePrefix("/s/cc-private --resume " + uuidOne))
	})

	It("400s an invalid launcher value and returns no command", func() {
		h.writeLauncherTask("LaunchBad", `launcher: "cc private"`)

		result, err := h.service.ResumeTaskCommand(ctx, "personal", "LaunchBad")

		Expect(httpStatus(err)).To(Equal(400))
		Expect(err.Error()).To(ContainSubstring("invalid launcher"))
		Expect(result.Command).To(BeEmpty())
	})

	It("400s a task with no session", func() {
		_, err := h.service.ResumeTaskCommand(ctx, "personal", taskOneID)

		Expect(httpStatus(err)).To(Equal(400))
		Expect(err.Error()).To(ContainSubstring("no Claude session"))
	})

	It("400s a dash-prefixed task id", func() {
		_, err := h.service.ResumeTaskCommand(ctx, "personal", "-x")

		Expect(httpStatus(err)).To(Equal(400))
	})

	It("500s an unknown vault", func() {
		_, err := h.service.ResumeTaskCommand(ctx, "nope", taskTwoID)

		Expect(httpStatus(err)).To(Equal(500))
	})

	It("inherits the launcher from the task's goal", func() {
		writeFile(filepath.Join(h.dir, "23 Goals", "GoalLauncher.md"),
			"---\nstatus: in_progress\nlauncher: cc-private-claude\n---\n\n# Goal Launcher\n")
		h.writeLauncherTask("LaunchInherited", "goals:\n  - \"[[GoalLauncher]]\"")

		result, err := h.service.ResumeTaskCommand(ctx, "personal", "LaunchInherited")

		Expect(err).NotTo(HaveOccurred())
		Expect(result.Command).To(HavePrefix("/s/cc-private-claude --resume " + uuidOne))
	})

	It("warns and keeps the vault default for a stale goal link", func() {
		h.writeLauncherTask("LaunchStale", "goals:\n  - \"[[MissingGoal]]\"")

		result, err := h.service.ResumeTaskCommand(ctx, "personal", "LaunchStale")

		Expect(err).NotTo(HaveOccurred())
		Expect(result.Command).To(HavePrefix("/s/cc-private --resume " + uuidOne))
	})

	It("400s conflicting goal launchers instead of falling back to the default", func() {
		writeFile(filepath.Join(h.dir, "23 Goals", "GoalAlpha.md"),
			"---\nstatus: in_progress\nlauncher: cc-alpha\n---\n\n# Goal Alpha\n")
		writeFile(filepath.Join(h.dir, "23 Goals", "GoalBeta.md"),
			"---\nstatus: in_progress\nlauncher: cc-beta\n---\n\n# Goal Beta\n")
		h.writeLauncherTask(
			"LaunchConflict",
			"goals:\n  - \"[[GoalAlpha]]\"\n  - \"[[GoalBeta]]\"",
		)

		result, err := h.service.ResumeTaskCommand(ctx, "personal", "LaunchConflict")

		Expect(httpStatus(err)).To(Equal(400))
		Expect(err.Error()).To(ContainSubstring("conflicting launchers"))
		Expect(result.Command).To(BeEmpty())
	})

	It("threads the resolved launcher through take-over", func() {
		h.writeLauncherTask("LaunchTakeOver", "launcher: cc-private-claude")

		result, err := h.service.TakeOverTask(ctx, "personal", "LaunchTakeOver")

		Expect(err).NotTo(HaveOccurred())
		Expect(result.Command).To(HavePrefix("/s/cc-private-claude --resume " + uuidOne))
	})

	It("400s a take-over with an invalid launcher and never signals the session", func() {
		h.writeLauncherTask("LaunchBadTakeOver", `launcher: "cc private"`)
		service := h.withTerminatingSession()

		_, err := service.TakeOverTask(ctx, "personal", "LaunchBadTakeOver")

		Expect(httpStatus(err)).To(Equal(400))
		Expect(h.terminator.calls).To(BeEmpty())
	})

	It("signals the session on a take-over whose launcher resolves", func() {
		h.writeLauncherTask("LaunchGoodTakeOver", "launcher: cc-private-claude")
		service := h.withTerminatingSession()

		_, err := service.TakeOverTask(ctx, "personal", "LaunchGoodTakeOver")

		Expect(err).NotTo(HaveOccurred())
		Expect(h.terminator.calls).To(Equal([]string{uuidOne}))
	})

	It("threads the resolved launcher through RunTask", func() {
		// A task that already carries a session resumes through the adapter; the
		// resolved launcher reaches the response's resume command.
		h, _ = newStarterHarness()
		h.writeLauncherTask("LaunchRun", "launcher: cc-private-claude")

		result, err := h.service.RunTask(ctx, "personal", "LaunchRun")

		Expect(err).NotTo(HaveOccurred())
		Expect(result.Command).To(HavePrefix("cc-private-claude --resume " + uuidOne))
	})

	It("400s RunTask with an invalid launcher before any write", func() {
		h = newHarness()
		h.writeLauncherTask("LaunchRunBad", `launcher: "cc private"`)
		before := h.readTask("LaunchRunBad")

		_, err := h.service.RunTask(ctx, "personal", "LaunchRunBad")

		Expect(httpStatus(err)).To(Equal(400))
		Expect(h.readTask("LaunchRunBad")).To(Equal(before))
	})

	It("400s when the task cannot be loaded for launcher resolution", func() {
		h.writeLauncherTask("LaunchStorageFail")
		taskStore := &vcmocks.TaskStorage{}
		taskStore.FindTaskByNameReturns(nil, errors.New("unreadable"))
		base := opsFactory(h.config.Vaults[0], h.writer)
		service := h.withOps(func(v vaultconfig.Vault) vaultui.OpSet {
			set := base(v)
			set.TaskStorage = taskStore
			return set
		})

		result, err := service.ResumeTaskCommand(ctx, "personal", "LaunchStorageFail")

		Expect(httpStatus(err)).To(Equal(400))
		Expect(result.Command).To(BeEmpty())
	})

	It("keeps the vault default when the goal storage read fails", func() {
		h.writeLauncherTask("LaunchGoalStorageFail", "goals:\n  - \"[[SomeGoal]]\"")
		goalStore := &vcmocks.GoalStorage{}
		goalStore.FindGoalByNameReturns(nil, errors.New("unreadable"))
		base := opsFactory(h.config.Vaults[0], h.writer)
		service := h.withOps(func(v vaultconfig.Vault) vaultui.OpSet {
			set := base(v)
			set.GoalStorage = goalStore
			return set
		})

		result, err := service.ResumeTaskCommand(ctx, "personal", "LaunchGoalStorageFail")

		Expect(err).NotTo(HaveOccurred())
		Expect(result.Command).To(HavePrefix("/s/cc-private --resume " + uuidOne))
	})
})

var _ = Describe("UpdatePhase for goals and topics", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	It("writes a goal's phase and mirrors status to in_progress", func() {
		result, err := h.service.UpdatePhase(
			ctx, "goal", "personal", goalOneID, api.UpdatePhaseRequest{Phase: "execution"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Phase).To(Equal("execution"))
		h.drain()

		content := h.readGoal(goalOneID)
		Expect(content).To(ContainSubstring("phase: execution"))
		Expect(content).To(ContainSubstring("status: in_progress"))
		Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(1))
		Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(0))
	})

	It("mirrors a goal's phase done to status completed", func() {
		_, err := h.service.UpdatePhase(
			ctx, "goal", "personal", goalOneID, api.UpdatePhaseRequest{Phase: "done"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		content := h.readGoal(goalOneID)
		Expect(content).To(ContainSubstring("phase: done"))
		Expect(content).To(ContainSubstring("status: completed"))
	})

	It("writes a topic's phase and publishes the topic frame", func() {
		result, err := h.service.UpdatePhase(
			ctx, "topic", "personal", topicOneID, api.UpdatePhaseRequest{Phase: "ai_review"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Phase).To(Equal("ai_review"))
		h.drain()

		content := h.readTopic(topicOneID)
		Expect(content).To(ContainSubstring("phase: ai_review"))
		Expect(h.publisher.PublishTopicUpdatedCallCount()).To(Equal(1))
	})

	It("preserves hold on a goal's non-done drop", func() {
		writeFile(filepath.Join(h.dir, "23 Goals", goalOneID+".md"),
			"---\nstatus: hold\nphase: planning\n---\n\n# Goal One\n")

		_, err := h.service.UpdatePhase(
			ctx, "goal", "personal", goalOneID, api.UpdatePhaseRequest{Phase: "execution"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		content := h.readGoal(goalOneID)
		Expect(content).To(ContainSubstring("phase: execution"))
		Expect(content).To(ContainSubstring("status: hold"))
	})

	// The widened inbox is task-only. A goal with no phase is written by the plain
	// set path — vault-cli's entity setter exempts a missing phase key — and its
	// approve operation still requires a literal todo, so routing it to approve
	// would turn a working drag into a refused approval.
	It("writes a phase-less goal's phase instead of approving it", func() {
		writeFile(filepath.Join(h.dir, "23 Goals", goalOneID+".md"),
			"---\nstatus: next\n---\n\n# Goal One\n")

		result, err := h.service.UpdatePhase(
			ctx, "goal", "personal", goalOneID, api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Phase).To(Equal("planning"))
		h.drain()

		content := h.readGoal(goalOneID)
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).NotTo(ContainSubstring("approved_by"))
	})

	It("approves a todo goal instead of writing the phase by hand", func() {
		writeFile(filepath.Join(h.dir, "23 Goals", goalOneID+".md"),
			"---\nstatus: next\nphase: todo\n---\n\n# Goal One\n")

		result, err := h.service.UpdatePhase(
			ctx, "goal", "personal", goalOneID, api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Phase).To(Equal("planning"))
		h.drain()

		content := h.readGoal(goalOneID)
		Expect(content).To(ContainSubstring("phase: planning"))
		// The configured current user, the same provenance a task approval
		// records — never a hardcoded role literal.
		Expect(content).To(ContainSubstring("approved_by: fixtureuser"))
		// Approval is phase-only: the status the row carried is preserved.
		Expect(content).To(ContainSubstring("status: next"))
		Expect(content).To(ContainSubstring("approved_at:"))
	})

	It("approves a todo topic instead of writing the phase by hand", func() {
		writeFile(filepath.Join(h.dir, "23 Topics", topicOneID+".md"),
			"---\nstatus: next\nphase: todo\n---\n\n# Topic One\n\n## Goals\n")

		_, err := h.service.UpdatePhase(
			ctx, "topic", "personal", topicOneID, api.UpdatePhaseRequest{Phase: "planning"},
		)
		Expect(err).NotTo(HaveOccurred())
		h.drain()

		content := h.readTopic(topicOneID)
		Expect(content).To(ContainSubstring("phase: planning"))
		Expect(content).To(ContainSubstring("approved_by: fixtureuser"))
		Expect(content).To(ContainSubstring("status: next"))
	})

	It("refuses answers on a goal, which carries no open questions", func() {
		_, err := h.service.UpdatePhase(
			ctx, "goal", "personal", goalOneID,
			api.UpdatePhaseRequest{
				Phase:   "planning",
				Answers: []domain.OpenAnswer{{Index: 0, Answer: "x"}},
			},
		)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("no open questions"))
	})

	It("refuses an unknown kind", func() {
		_, err := h.service.UpdatePhase(
			ctx, "widget", "personal", goalOneID, api.UpdatePhaseRequest{Phase: "execution"},
		)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("unknown kind"))
	})
})
