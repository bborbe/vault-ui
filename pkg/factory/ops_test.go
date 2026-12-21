// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/mocks"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/bborbe/vault-cli/pkg/storage"
	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/factory"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	vaultuiopsmocks "github.com/bborbe/vault-ui/pkg/vaultuiops/mocks"
)

const (
	taskFile  = "Tasks/Task A.md"
	goalFile  = "Goals/Goal A.md"
	topicFile = "23 Topics/Topic A.md"
)

// tempVault creates a temp vault fixture with the tasks, goals, and topics
// directories the ops are driven against, and returns its root path.
func tempVault() string {
	vaultDir := tempDir()
	for _, dir := range []string{"Tasks", "Goals", "23 Topics", "Daily Notes"} {
		Expect(os.MkdirAll(filepath.Join(vaultDir, dir), 0750)).To(Succeed())
	}
	writeFile(vaultDir, taskFile, "---\nstatus: next\npage_type: task\n---\n# Task A\n\nA task.\n")
	writeFile(vaultDir, goalFile, "---\nstatus: active\npage_type: goal\n---\n# Goal A\n\nA goal.\n\n# Success Criteria\n\n- [x] done\n")
	writeFile(vaultDir, topicFile, "---\npage_type: topic\n---\n# Topic A\n\nA topic.\n")
	return vaultDir
}

// writeFile writes content to a vault-relative path.
func writeFile(vaultDir, relPath, content string) {
	Expect(os.WriteFile(filepath.Join(vaultDir, relPath), []byte(content), 0600)).
		To(Succeed())
}

// frontmatterValue reads a vault file and returns the value of key in its
// leading "---"-delimited frontmatter block, or "" when the key is absent.
func frontmatterValue(vaultDir, relPath, key string) string {
	data, err := os.ReadFile(filepath.Join(vaultDir, relPath))
	Expect(err).NotTo(HaveOccurred())
	content := string(data)
	if !strings.HasPrefix(content, "---\n") {
		return ""
	}
	rest := content[len("---\n"):]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return ""
	}
	for _, line := range strings.Split(rest[:end], "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[0]) == key {
			return strings.Trim(strings.TrimSpace(parts[1]), `"'`)
		}
	}
	return ""
}

// snapshotVault returns the bytes of every file under dir, keyed by path.
func snapshotVault(dir string) map[string]string {
	snapshot := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		snapshot[path] = string(data)
		return nil
	})
	Expect(err).NotTo(HaveOccurred())
	return snapshot
}

// createOpSet builds the real op set from the fixture vault, with fakes for the
// session-spawning and publishing dependencies.
func createOpSet(vaultDir string) vaultui.OpSet {
	vault := mustVault(vaultDir)

	adapter := &vaultuiopsmocks.SessionAdapter{}
	adapter.StartSessionReturns(uuid.NewString(), nil)
	adapter.ResumeSessionReturns(nil)
	adapter.SendMessageReturns(nil)
	counter := &mocks.InteractionCounter{}
	counter.CountReturns(0)
	publisher := ops.NewEscalationPublisher("", "", ops.NewKafkaNotificationSenderFactory())
	return factory.CreateOpSet(
		vault,
		"private-personal",
		libtime.NewCurrentDateTime(),
		publisher,
		adapter,
		counter,
		uuid.NewString,
		newDiskWriter(vault),
		diskPageReader{vaultDir},
		nil,
	)
}

// diskPageReader serves vault-api Page reads from the temp vault's files so a
// test can keep asserting read behaviour without a live service.
type diskPageReader struct{ root string }

func (r diskPageReader) Page(_ context.Context, _, pagePath string) (*vaultapi.Page, error) {
	data, err := os.ReadFile(filepath.Join(r.root, pagePath))
	if err != nil {
		return nil, vaultapi.NotFoundError{Message: err.Error()}
	}
	return &vaultapi.Page{
		Path:    pagePath,
		Name:    strings.TrimSuffix(path.Base(pagePath), ".md"),
		Content: string(data),
	}, nil
}

// Document serves the typed entity document read from the same fixture vault:
// the file whose name (or slug) matches the id, split into its parsed
// frontmatter and its content.
func (r diskPageReader) Document(
	ctx context.Context, _ string, _ vaultapi.DocumentKind, id string,
) (*vaultapi.EntityDocument, error) {
	matches, _ := filepath.Glob(filepath.Join(r.root, "*", "*.md"))
	for _, match := range matches {
		base := strings.TrimSuffix(filepath.Base(match), ".md")
		if base != id && vaultapi.Slugify(base) != id {
			continue
		}
		raw, err := os.ReadFile(match)
		if err != nil {
			return nil, vaultapi.NotFoundError{Message: err.Error()}
		}
		frontmatter, parseErr := storage.ParseFrontmatterMap(ctx, raw)
		if parseErr != nil {
			return nil, parseErr
		}
		return &vaultapi.EntityDocument{
			Title:       base,
			Frontmatter: frontmatter,
			Body:        testDocumentBody(raw),
		}, nil
	}
	return nil, vaultapi.NotFoundError{Message: "document not found: " + id}
}

// listOperation builds the vault-cli list operation over the fixture vault's
// disk pages. The board serves this read through vault-api in production; here
// the disk store is the same read, so the list semantics stay vault-cli's.
func listOperation(vaultDir string) ops.ListOperation {
	vault := mustVault(vaultDir)
	return ops.NewListOperation(
		storage.NewPageStorage(storage.NewConfigFromVault(vault)),
	)
}

// diskWriter applies a vault-api write to the temp vault's own file. It stands in
// for the HTTP client so a spec can assert the frontmatter a write produces
// without a live vault-api — the storage wrapper's diff and its dispatch to the
// writer still run, which is the seam under test.
type diskWriter struct {
	vault  *config.Vault
	tasks  storage.TaskStorage
	goals  storage.GoalStorage
	topics storage.TopicStorage
}

func newDiskWriter(vault *config.Vault) *diskWriter {
	storageConfig := storage.NewConfigFromVault(vault)
	return &diskWriter{
		vault:  vault,
		tasks:  storage.NewTaskStorage(storageConfig),
		goals:  storage.NewGoalStorage(storageConfig),
		topics: storage.NewTopicStorage(storageConfig),
	}
}

func (d *diskWriter) PatchTask(ctx context.Context, vault, id string, fields map[string]any) error {
	task, err := d.tasks.FindTaskByName(ctx, d.vault.Path, id)
	if err != nil {
		return err
	}
	applyFields(task, fields)
	return d.tasks.WriteTask(ctx, task)
}

func (d *diskWriter) ApproveTask(ctx context.Context, vault, id, approvedBy string) error {
	return d.PatchTask(ctx, vault, id, map[string]any{
		"approved_by": approvedBy,
		"phase":       "planning",
	})
}

func (d *diskWriter) DeleteTaskField(ctx context.Context, vault, id, key string) error {
	task, err := d.tasks.FindTaskByName(ctx, d.vault.Path, id)
	if err != nil {
		return err
	}
	task.Set(key, nil)
	return d.tasks.WriteTask(ctx, task)
}

func (d *diskWriter) PatchGoal(ctx context.Context, vault, id string, fields map[string]any) error {
	goal, err := d.goals.FindGoalByName(ctx, d.vault.Path, id)
	if err != nil {
		return err
	}
	applyFields(goal, fields)
	return d.goals.WriteGoal(ctx, goal)
}

func (d *diskWriter) ApproveGoal(ctx context.Context, vault, id, approvedBy string) error {
	return d.PatchGoal(ctx, vault, id, map[string]any{"approved_by": approvedBy, "phase": "planning"})
}

func (d *diskWriter) DeleteGoalField(ctx context.Context, vault, id, key string) error {
	goal, err := d.goals.FindGoalByName(ctx, d.vault.Path, id)
	if err != nil {
		return err
	}
	goal.Set(key, nil)
	return d.goals.WriteGoal(ctx, goal)
}

func (d *diskWriter) PatchTopic(ctx context.Context, vault, id string, fields map[string]any) error {
	topic, err := d.topics.FindTopicByName(ctx, d.vault.Path, id)
	if err != nil {
		return err
	}
	applyFields(topic, fields)
	return d.topics.WriteTopic(ctx, topic)
}

func (d *diskWriter) ApproveTopic(ctx context.Context, vault, id, approvedBy string) error {
	return d.PatchTopic(ctx, vault, id, map[string]any{"approved_by": approvedBy, "phase": "planning"})
}

// WriteDailyNote applies the route's one-entry splice to the temp vault's daily
// note, so a spec driving WorkOn/Defer/Complete sees the page vault-api would
// have written.
func (d *diskWriter) WriteDailyNote(
	ctx context.Context, _, date, section, entry string, remove bool,
) (vaultapi.DailyNoteAction, error) {
	path := filepath.Join(d.vault.Path, d.vault.GetDailyDir(), date+".md")
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	content := string(raw)
	updated := applyDailyNoteWrite(content, section, entry, remove)
	if updated == content {
		return vaultapi.DailyNoteUnchanged, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(updated), 0o600); err != nil {
		return "", err
	}
	return vaultapi.DailyNoteAppended, nil
}

// applyDailyNoteWrite mirrors vault-api's spliceDailyNote: the window is the
// named section when it exists and the whole page otherwise, identity is the
// entry's leading wikilink, and an absent page is the entry alone.
func applyDailyNoteWrite(content, section, entry string, remove bool) string {
	if content == "" {
		if remove {
			return content
		}
		return entry + "\n"
	}
	lines := strings.Split(content, "\n")
	name := strings.ToLower(strings.TrimSpace(section))
	start := -1
	for i, line := range lines {
		low := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(low, "## "+name) || strings.HasPrefix(low, "### "+name) {
			start = i
			break
		}
	}
	from, to := 0, len(lines)
	if start >= 0 {
		from, to = start+1, len(lines)
		for i := start + 1; i < len(lines); i++ {
			if strings.HasPrefix(strings.TrimSpace(lines[i]), "##") {
				to = i
				break
			}
		}
	}
	target := dailyNoteWikilinkTarget(entry)
	own := func(line string) bool {
		return target != "" && strings.Contains(line, "[["+target+"]]")
	}
	if remove {
		kept := make([]string, 0, len(lines))
		removed := false
		for i, line := range lines {
			if i >= from && i < to && own(line) {
				removed = true
				continue
			}
			kept = append(kept, line)
		}
		if !removed {
			return content
		}
		return strings.Join(kept, "\n")
	}
	for i := from; i < to; i++ {
		if own(lines[i]) {
			out := append([]string{}, lines...)
			out[i] = entry
			return strings.Join(out, "\n")
		}
	}
	if start < 0 {
		return strings.TrimRight(content, "\n") + "\n" + entry + "\n"
	}
	out := append([]string{}, lines[:to]...)
	out = append(out, entry)
	out = append(out, lines[to:]...)
	return strings.Join(out, "\n")
}

func dailyNoteWikilinkTarget(entry string) string {
	opening := strings.Index(entry, "[[")
	if opening < 0 {
		return ""
	}
	rest := entry[opening+2:]
	closing := strings.Index(rest, "]]")
	if closing < 0 {
		return ""
	}
	return rest[:closing]
}

func (d *diskWriter) DeleteTopicField(ctx context.Context, vault, id, key string) error {
	topic, err := d.topics.FindTopicByName(ctx, d.vault.Path, id)
	if err != nil {
		return err
	}
	topic.Set(key, nil)
	return d.topics.WriteTopic(ctx, topic)
}

// applyFields writes a patch's frontmatter onto a page, skipping the "body" key:
// the body is not frontmatter, and no factory spec here moves it.
func applyFields(page interface {
	Set(key string, value any)
}, fields map[string]any) {
	for key, value := range fields {
		if key == "body" {
			continue
		}
		page.Set(key, value)
	}
}

var _ = Describe("CreateOpSet", func() {
	It("populates every operation", func() {
		set := createOpSet(tempVault())

		Expect(set.Show).NotTo(BeNil())
		Expect(set.SetField).NotTo(BeNil())
		Expect(set.ClearField).NotTo(BeNil())
		Expect(set.WorkOn).NotTo(BeNil())
		Expect(set.Approve).NotTo(BeNil())
		Expect(set.GoalApprove).NotTo(BeNil())
		Expect(set.TopicApprove).NotTo(BeNil())
		Expect(set.Answer).NotTo(BeNil())
		Expect(set.Defer).NotTo(BeNil())
		Expect(set.Complete).NotTo(BeNil())
		Expect(set.GoalSet).NotTo(BeNil())
		Expect(set.GoalShow).NotTo(BeNil())
		Expect(set.GoalClear).NotTo(BeNil())
		Expect(set.GoalWorkOn).NotTo(BeNil())
		Expect(set.GoalDefer).NotTo(BeNil())
		Expect(set.GoalComplete).NotTo(BeNil())
		Expect(set.TopicShow).NotTo(BeNil())
		Expect(set.TopicSet).NotTo(BeNil())
		Expect(set.TopicClear).NotTo(BeNil())
	})

	Context("read ops against the temp vault", func() {
		It("lists the task under the tasks dir", func() {
			vaultDir := tempVault()

			items, err := listOperation(vaultDir).Execute(
				ctx, vaultDir, "test", "Tasks", nil, true, "", "",
			)

			Expect(err).NotTo(HaveOccurred())
			Expect(items).To(HaveLen(1))
			Expect(items[0].Name).To(Equal("Task A"))
			Expect(items[0].Status).To(Equal("next"))
		})

		It("shows one task's frontmatter", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			detail, err := set.Show.Execute(ctx, vaultDir, "test", "Task A")

			Expect(err).NotTo(HaveOccurred())
			Expect(detail.Name).To(Equal("Task A"))
			Expect(detail.Status).To(Equal("next"))
		})

		It("shows a topic", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			result, err := set.TopicShow.Execute(ctx, vaultDir, "test", "Topic A")

			Expect(err).NotTo(HaveOccurred())
			Expect(result.Name).To(Equal("Topic A"))
		})
	})

	Context("goal and topic listing reuse the generic list op", func() {
		It("returns two distinct result sets for two directories", func() {
			vaultDir := tempVault()

			goals, err := listOperation(vaultDir).Execute(
				ctx, vaultDir, "test", "Goals", nil, true, "", "",
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(goals).To(HaveLen(1))
			Expect(goals[0].Name).To(Equal("Goal A"))

			topics, err := listOperation(vaultDir).Execute(
				ctx, vaultDir, "test", "23 Topics", nil, true, "", "",
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(topics).To(HaveLen(1))
			Expect(topics[0].Name).To(Equal("Topic A"))

			Expect(goals[0].Name).NotTo(Equal(topics[0].Name))
		})
	})

	Context("write ops produce the expected frontmatter", func() {
		It("sets and clears a task frontmatter field", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			Expect(set.SetField.Execute(
				ctx, vaultDir, "Task A", "priority", "5", "", "", "tester", false,
			)).To(Succeed())
			Expect(frontmatterValue(vaultDir, taskFile, "priority")).To(Equal("5"))

			Expect(set.ClearField.Execute(
				ctx, vaultDir, "Task A", "priority",
			)).To(Succeed())
			Expect(frontmatterValue(vaultDir, taskFile, "priority")).To(BeEmpty())
		})

		It("work-on sets the task session field", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			result, err := set.WorkOn.Execute(
				ctx, vaultDir, "Task A", "alice", "test", false, vaultDir,
				mustVault(vaultDir),
			)

			Expect(err).NotTo(HaveOccurred())
			Expect(result.Success).To(BeTrue())
			Expect(frontmatterValue(vaultDir, taskFile, "claude_session_id")).
				NotTo(BeEmpty())
		})

		It("threads the resolved launcher to the session adapter", func() {
			vaultDir := tempVault()
			writeFile(vaultDir, "Tasks/Launcher Task.md",
				"---\nstatus: in_progress\npage_type: task\nlauncher: cc-private-claude\n---\n"+
					"# Launcher Task\n\nA task.\n")

			vault := mustVault(vaultDir)
			adapter := &vaultuiopsmocks.SessionAdapter{}
			adapter.StartSessionReturns(uuid.NewString(), nil)
			adapter.SendMessageReturns(nil)
			counter := &mocks.InteractionCounter{}
			counter.CountReturns(0)
			set := factory.CreateOpSet(
				vault,
				"private-personal",
				libtime.NewCurrentDateTime(),
				ops.NewEscalationPublisher("", "", ops.NewKafkaNotificationSenderFactory()),
				adapter,
				counter,
				uuid.NewString,
				newDiskWriter(vault),
				diskPageReader{vaultDir},
				nil,
			)

			result, err := set.WorkOn.Execute(
				ctx, vaultDir, "Launcher Task", "alice", "test", false, vaultDir, vault,
			)

			Expect(err).NotTo(HaveOccurred())
			Expect(result.Success).To(BeTrue())
			Expect(adapter.StartSessionCallCount()).To(Equal(1))
			_, _, _, role, launcher := adapter.StartSessionArgsForCall(0)
			Expect(role).To(Equal("agent"))
			Expect(launcher).To(Equal("cc-private-claude"))
		})

		It("defer sets the task defer_date", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			_, err := set.Defer.Execute(ctx, vaultDir, "Task A", "2026-12-31", "test")

			Expect(err).NotTo(HaveOccurred())
			Expect(frontmatterValue(vaultDir, taskFile, "defer_date")).
				To(HavePrefix("2026-12-31"))
		})

		It("complete sets the task status to completed", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			_, err := set.Complete.Execute(ctx, vaultDir, "Task A", "test", false, "", "")

			Expect(err).NotTo(HaveOccurred())
			Expect(frontmatterValue(vaultDir, taskFile, "status")).To(Equal("completed"))
		})

		It("goal work-on sets the goal session field", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			_, err := set.GoalWorkOn.Execute(
				ctx, vaultDir, "Goal A", "alice", "test", false, vaultDir,
				mustVault(vaultDir),
			)

			Expect(err).NotTo(HaveOccurred())
			Expect(frontmatterValue(vaultDir, goalFile, "claude_session_id")).
				NotTo(BeEmpty())
		})

		It("goal defer sets the goal defer_date", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			_, err := set.GoalDefer.Execute(ctx, vaultDir, "Goal A", "2026-12-31", "test")

			Expect(err).NotTo(HaveOccurred())
			Expect(frontmatterValue(vaultDir, goalFile, "defer_date")).
				To(HavePrefix("2026-12-31"))
		})

		It("goal complete sets the goal status to completed", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			_, err := set.GoalComplete.Execute(ctx, vaultDir, "Goal A", "test", false, "", "")

			Expect(err).NotTo(HaveOccurred())
			Expect(frontmatterValue(vaultDir, goalFile, "status")).To(Equal("completed"))
		})

		It("goal set and clear a frontmatter field", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			Expect(set.GoalSet.Execute(
				ctx, vaultDir, "Goal A", "assignee", "alice", "", "", "",
			)).To(Succeed())
			Expect(frontmatterValue(vaultDir, goalFile, "assignee")).To(Equal("alice"))

			Expect(set.GoalClear.Execute(
				ctx, vaultDir, "Goal A", "assignee",
			)).To(Succeed())
			Expect(frontmatterValue(vaultDir, goalFile, "assignee")).To(BeEmpty())
		})

		It("topic set and clear a frontmatter field", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)

			Expect(set.TopicSet.Execute(
				ctx, vaultDir, "Topic A", "assignee", "alice", "", "", "",
			)).To(Succeed())
			Expect(frontmatterValue(vaultDir, topicFile, "assignee")).To(Equal("alice"))

			Expect(set.TopicClear.Execute(
				ctx, vaultDir, "Topic A", "assignee",
			)).To(Succeed())
			Expect(frontmatterValue(vaultDir, topicFile, "assignee")).To(BeEmpty())
		})
	})

	Context("approve verbs", func() {
		It("approves a todo task and writes the owner resolved from currentUser", func() {
			vaultDir := tempVault()
			writeFile(vaultDir, "Tasks/Inbox Task.md",
				"---\nstatus: next\nphase: todo\npage_type: task\n---\n# Inbox Task\n")
			set := createOpSet(vaultDir)

			_, err := set.Approve.Execute(
				ctx, vaultDir, "Inbox Task", "test", "operator", "", "bborbe",
			)

			Expect(err).NotTo(HaveOccurred())
			Expect(frontmatterValue(vaultDir, "Tasks/Inbox Task.md", "approved_by")).
				To(Equal("operator"))
			Expect(frontmatterValue(vaultDir, "Tasks/Inbox Task.md", "phase")).
				To(Equal("planning"))
			// vault-api's approve route writes only the approver when the row is
			// unowned, so the owner resolved from currentUser is the adapter's
			// own follow-up write.
			Expect(frontmatterValue(vaultDir, "Tasks/Inbox Task.md", "assignee")).
				To(Equal("bborbe"))
		})

		It("refuses an unowned task before writing anything", func() {
			vaultDir := tempVault()
			writeFile(vaultDir, "Tasks/Inbox Task.md",
				"---\nstatus: next\nphase: todo\npage_type: task\n---\n# Inbox Task\n")
			set := createOpSet(vaultDir)
			before := snapshotVault(vaultDir)

			_, err := set.Approve.Execute(
				ctx, vaultDir, "Inbox Task", "test", "operator", "", "",
			)

			Expect(err).To(HaveOccurred())
			Expect(snapshotVault(vaultDir)).To(Equal(before))
		})
	})

	Context("write-op errors surface", func() {
		It("returns an error and leaves the vault untouched for a missing entity", func() {
			vaultDir := tempVault()
			set := createOpSet(vaultDir)
			before := snapshotVault(vaultDir)

			_, err := set.Complete.Execute(
				ctx, vaultDir, "Does Not Exist", "test", false, "", "",
			)

			Expect(err).To(HaveOccurred())
			Expect(snapshotVault(vaultDir)).To(Equal(before))
			_, statErr := os.Stat(filepath.Join(vaultDir, "Tasks", "Does Not Exist.md"))
			Expect(os.IsNotExist(statErr)).To(BeTrue())
		})
	})
})

// mustVault resolves the fixture vault through the config loader.
func mustVault(vaultDir string) *config.Vault {
	loader := factory.CreateConfigLoader(writeVaultConfig(vaultDir))
	vault, err := loader.GetVault(ctx, "test")
	Expect(err).NotTo(HaveOccurred())
	return vault
}

// testDocumentBody returns the markdown body after a page's frontmatter block,
// matching the body-only document vault-api's content endpoints serve.
func testDocumentBody(raw []byte) string {
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.HasPrefix(content, "---\n") {
		return content
	}
	rest := strings.TrimPrefix(content, "---\n")
	if end := strings.Index(rest, "\n---\n"); end >= 0 {
		return rest[end+len("\n---\n"):]
	}
	return ""
}
