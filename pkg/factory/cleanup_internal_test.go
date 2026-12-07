// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/index"
	"github.com/bborbe/vault-cli/pkg/storage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/cleanup"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// cleanupAdapterFixture builds the production VaultOps adapter over a temp vault
// seeded with one task and one goal.
func cleanupAdapterFixture() (cleanupVaultOps, string) {
	dir := GinkgoT().TempDir()
	writeVaultFile(dir, "24 Tasks/Task A.md", "---\nstatus: next\nassignee: alice\n---\n# Task A\n")
	writeVaultFile(dir, "23 Goals/Goal A.md", "---\nstatus: in_progress\n---\n# Goal A\n")

	resolved := vaultconfig.Vault{
		Name: "test", Path: dir, TasksFolder: "24 Tasks", GoalsFolder: "23 Goals",
	}
	listStore := storage.NewPageStorage(storage.NewConfigFromVault(vaultCLIConfig(resolved)))
	ops, ok := cleanupOpsFor(resolved, listStore).(*cleanupVaultOps)
	Expect(ok).To(BeTrue())
	return *ops, dir
}

func writeVaultFile(dir, rel, content string) {
	path := filepath.Join(dir, rel)
	Expect(os.MkdirAll(filepath.Dir(path), 0o750)).To(Succeed())
	Expect(os.WriteFile(path, []byte(content), 0o600)).To(Succeed())
}

func vaultFileContent(dir, rel string) string {
	data, err := os.ReadFile(filepath.Join(dir, rel))
	Expect(err).NotTo(HaveOccurred())
	return string(data)
}

var _ = Describe("cleanup VaultOps adapter", func() {
	const taskFile = "24 Tasks/Task A.md"
	const goalFile = "23 Goals/Goal A.md"

	It("lists the on-disk tasks and goals", func() {
		ops, _ := cleanupAdapterFixture()

		tasks, err := ops.ListTasks(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].ID).To(Equal("Task A"))
		Expect(tasks[0].Title).To(Equal("Task A"))
		Expect(tasks[0].Status).To(Equal("next"))

		goals, err := ops.ListGoals(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(goals).To(HaveLen(1))
		Expect(goals[0].ID).To(Equal("Goal A"))
	})

	It("shows a task by id", func() {
		ops, _ := cleanupAdapterFixture()

		task, err := ops.ShowTask(context.Background(), "Task A")
		Expect(err).NotTo(HaveOccurred())
		Expect(task.ID).To(Equal("Task A"))
		Expect(task.Assignee).To(Equal("alice"))
	})

	It("writes a task field into the task's own file", func() {
		ops, dir := cleanupAdapterFixture()

		Expect(ops.SetTaskField(
			context.Background(), "Task A", "claude_session_started", "MARKER",
		)).To(Succeed())
		Expect(vaultFileContent(dir, taskFile)).To(ContainSubstring("claude_session_started"))
		Expect(vaultFileContent(dir, taskFile)).To(ContainSubstring("MARKER"))
		Expect(vaultFileContent(dir, goalFile)).NotTo(ContainSubstring("MARKER"))

		Expect(ops.ClearTaskField(
			context.Background(), "Task A", "claude_session_started",
		)).To(Succeed())
		Expect(vaultFileContent(dir, taskFile)).NotTo(ContainSubstring("claude_session_started"))
	})

	It("writes a goal field into the goal's own file", func() {
		ops, dir := cleanupAdapterFixture()

		Expect(ops.SetGoalField(
			context.Background(), "Goal A", "claude_session_started", "MARKER",
		)).To(Succeed())
		Expect(vaultFileContent(dir, goalFile)).To(ContainSubstring("claude_session_started"))
		Expect(vaultFileContent(dir, goalFile)).To(ContainSubstring("MARKER"))
		Expect(vaultFileContent(dir, taskFile)).NotTo(ContainSubstring("MARKER"))

		Expect(ops.ClearGoalField(
			context.Background(), "Goal A", "claude_session_started",
		)).To(Succeed())
		Expect(vaultFileContent(dir, goalFile)).NotTo(ContainSubstring("claude_session_started"))
	})
})

// reloadLoader is a mutable config.Loader: a test can change the vault list or
// force a Get* error between passes.
type reloadLoader struct {
	vaults      []*config.Vault
	currentUser string
	err         error
}

func (f *reloadLoader) Load(context.Context) (*config.Config, error) {
	return &config.Config{}, nil
}

func (f *reloadLoader) GetVaultPath(context.Context, string) (string, error) { return "", nil }

func (f *reloadLoader) GetVault(context.Context, string) (*config.Vault, error) {
	return nil, nil
}

func (f *reloadLoader) GetAllVaults(context.Context) ([]*config.Vault, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.vaults, nil
}

func (f *reloadLoader) GetCurrentUser(context.Context) (string, error) {
	return f.currentUser, nil
}

// cleanupOpCall records one cleanup.VaultOps invocation.
type cleanupOpCall struct {
	op  string
	id  string
	key string
}

// recordingCleanupOps is a cleanup.VaultOps fake that records every call and
// never applies a write. ListTasks always returns the same item with its
// claude_session_id intact, which is what makes a second pass discriminate.
type recordingCleanupOps struct {
	tasks []cleanup.Item
	calls []cleanupOpCall
}

func (o *recordingCleanupOps) record(op, id, key string) {
	o.calls = append(o.calls, cleanupOpCall{op: op, id: id, key: key})
}

func (o *recordingCleanupOps) callsOf(op string) []cleanupOpCall {
	filtered := []cleanupOpCall{}
	for _, call := range o.calls {
		if call.op == op {
			filtered = append(filtered, call)
		}
	}
	return filtered
}

func (o *recordingCleanupOps) ListTasks(context.Context) ([]cleanup.Item, error) {
	o.record("listTasks", "", "")
	return o.tasks, nil
}

func (o *recordingCleanupOps) ListGoals(context.Context) ([]cleanup.Item, error) {
	return nil, nil
}

func (o *recordingCleanupOps) ListTopics(context.Context) ([]cleanup.Item, error) {
	return nil, nil
}

func (o *recordingCleanupOps) ShowTask(context.Context, string) (cleanup.Item, error) {
	return cleanup.Item{}, nil
}

func (o *recordingCleanupOps) ShowTopic(_ context.Context, itemID string) (cleanup.Item, error) {
	return cleanup.Item{ID: itemID}, nil
}

func (o *recordingCleanupOps) SetTaskField(_ context.Context, itemID, key, _ string) error {
	o.record("setTask", itemID, key)
	return nil
}

func (o *recordingCleanupOps) ClearTaskField(_ context.Context, itemID, key string) error {
	o.record("clearTask", itemID, key)
	return nil
}

func (o *recordingCleanupOps) SetGoalField(_ context.Context, itemID, key, _ string) error {
	o.record("setGoal", itemID, key)
	return nil
}

func (o *recordingCleanupOps) ClearGoalField(_ context.Context, itemID, key string) error {
	o.record("clearGoal", itemID, key)
	return nil
}

func (o *recordingCleanupOps) SetTopicField(_ context.Context, itemID, key, _ string) error {
	o.record("setTopic", itemID, key)
	return nil
}

func (o *recordingCleanupOps) ClearTopicField(_ context.Context, itemID, key string) error {
	o.record("clearTopic", itemID, key)
	return nil
}

// reloadFixture is one vault whose session_project_dir the test can change
// between passes.
type reloadFixture struct {
	loader *reloadLoader
	ops    *recordingCleanupOps
	reg    launchregistry.Registry
	sweep  cleanup.Sweep
	home   string
	dirA   string
	dirB   string
}

const reloadTaskID = "task-1"
const reloadTaskUUID = "11111111-1111-1111-1111-111111111111"

// newReloadFixture builds a sweep over one real vault. The vault's
// session_project_dir starts at dirA; the task's transcript exists only under
// dirB, so the first (stale) pass clears and a reloaded second pass retains.
func newReloadFixture() *reloadFixture {
	root := GinkgoT().TempDir()
	vaultPath := filepath.Join(root, "vault")
	Expect(os.MkdirAll(filepath.Join(vaultPath, "24 Tasks"), 0o750)).To(Succeed())

	home := filepath.Join(root, "home")
	Expect(os.MkdirAll(home, 0o750)).To(Succeed())

	dirA := filepath.Join(root, "project-a")
	dirB := filepath.Join(root, "project-b")

	configPath := filepath.Join(root, "config.yaml")
	Expect(os.WriteFile(configPath, []byte("host: 127.0.0.1\n"), 0o600)).To(Succeed())

	// The transcript lives only under dirB. A pass that reads the stale dirA
	// finds no transcript and clears; a reloaded pass that reads dirB retains.
	projectB := cleanup.DeriveClaudeProjectDir(home, vaultPath, dirB)
	Expect(os.MkdirAll(projectB, 0o750)).To(Succeed())
	Expect(os.WriteFile(
		filepath.Join(projectB, reloadTaskUUID+".jsonl"), []byte("{}\n"), 0o600,
	)).To(Succeed())

	loader := &reloadLoader{
		vaults: []*config.Vault{{
			Name:              "personal",
			Path:              vaultPath,
			TasksDir:          "24 Tasks",
			SessionProjectDir: dirA,
		}},
		currentUser: "alice",
	}

	task := cleanup.Item{
		ID: reloadTaskID, Title: "Task", Assignee: "alice", ClaudeSessionID: reloadTaskUUID,
	}
	ops := &recordingCleanupOps{tasks: []cleanup.Item{task}}

	reg := launchregistry.NewRegistry()
	// The launch record is what makes shouldClearUUID fall through to the clear
	// block: a missing transcript with NO record is retained as non-local.
	reg.Begin("personal", reloadTaskID, "task")
	reg.Finish("personal", reloadTaskID)

	opsFor := func(vaultconfig.Vault, storage.PageStorage) cleanup.VaultOps { return ops }
	params, err := createCleanupSweepParams(
		context.Background(),
		loader,
		configPath,
		reg,
		sessionlock.NewRegistry(),
		home,
		index.PageIndex(nil),
		nil,
		opsFor,
	)
	Expect(err).NotTo(HaveOccurred())
	// The reload is what these tests exercise; the live-name ps scan is not.
	params.LiveNames = func(context.Context) map[string]string { return nil }

	return &reloadFixture{
		loader: loader,
		ops:    ops,
		reg:    reg,
		sweep:  cleanup.NewSweep(params),
		home:   home,
		dirA:   dirA,
		dirB:   dirB,
	}
}

var _ = Describe("cleanup sweep vault config reload", func() {
	It("picks up a session_project_dir change on the next pass", func() {
		f := newReloadFixture()

		cleared, err := f.sweep.Run(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(cleared).To(Equal(1))
		clears := f.ops.callsOf("clearTask")
		Expect(clears).To(HaveLen(1))
		Expect(clears[0].id).To(Equal(reloadTaskID))
		Expect(clears[0].key).To(Equal("claude_session_id"))

		// Correct the config. The second pass must rebuild both the vault list and
		// the ops from it, find the transcript under dirB, and retain.
		f.loader.vaults[0].SessionProjectDir = f.dirB

		cleared, err = f.sweep.Run(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(cleared).To(Equal(0))
		Expect(f.ops.callsOf("clearTask")).To(HaveLen(1))
		// The retention decision turns on the transcript path alone. The task
		// clear path never evicts the launch record — only the topic re-clear
		// pass calls Evict/EvictIfFinished, and only for Kind == "topic" — so the
		// record seeded before pass 1 is still there for pass 2. That is why the
		// second pass discriminates on the transcript path rather than on the
		// record.
		_, present := f.reg.State("personal", reloadTaskID)
		Expect(present).To(BeTrue())
	})

	It("keeps the last good config when a reload fails", func() {
		f := newReloadFixture()

		cleared, err := f.sweep.Run(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(cleared).To(Equal(1))

		// A failing reload must not drop the vault set or abort the pass: the
		// last-good dirA config is reused, so the vault is still listed and the
		// stale session is cleared again.
		f.loader.err = errors.New("reload boom")

		cleared, err = f.sweep.Run(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(cleared).To(Equal(1))
		Expect(f.ops.callsOf("listTasks")).To(HaveLen(2))
		Expect(f.ops.callsOf("clearTask")).To(HaveLen(2))
		// The `vault config reload failed, keeping previous config` warning is
		// logged but unasserted: this package has no log-capture helper.
	})

	It("is fatal when the startup load fails", func() {
		root := GinkgoT().TempDir()
		configPath := filepath.Join(root, "config.yaml")
		Expect(os.WriteFile(configPath, []byte("host: 127.0.0.1\n"), 0o600)).To(Succeed())
		loader := &reloadLoader{err: errors.New("startup boom")}

		params, err := createCleanupSweepParams(
			context.Background(),
			loader,
			configPath,
			launchregistry.NewRegistry(),
			sessionlock.NewRegistry(),
			root,
			index.PageIndex(nil),
			nil,
			func(vaultconfig.Vault, storage.PageStorage) cleanup.VaultOps { return nil },
		)
		Expect(err).To(HaveOccurred())
		Expect(params.Vaults).To(BeNil())
		Expect(params.VaultsFor).To(BeNil())
	})
})
