// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// These are plain `testing` tests, not Ginkgo specs, and that is deliberate:
// the package already owns exactly one RunSpecs in e2e_suite_test.go, and a
// second Ginkgo suite here would panic in the tagged build. Keeping the
// browser-free half on stdlib testing is what lets `make precommit` run it.
package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bborbe/vault-cli/pkg/storage"
	"github.com/bborbe/vault-ui/pkg/factory"
	"github.com/bborbe/vault-ui/pkg/queue"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// baseFixtureTaskCount is how many task pages seedFixture writes outside the
// deferred set: the sessionless task, the two running-wanted fixtures, the
// second hold fixture task, the refusal fixture task, the held task, the
// aborted task, the card-page task, the link-target task, the two role
// fixtures the badge and chip specs read, and the six flagged-state fixtures
// the marker specs read.
const baseFixtureTaskCount = 17

// TestFreePortReturnsABindablePort proves freePort hands back a port the caller
// can actually bind — the whole harness depends on it and a stale or reused
// value fails as a confusing bind error much later.
func TestFreePortReturnsABindablePort(t *testing.T) {
	port, err := freePort(context.Background())
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	if port <= 0 || port > 65535 {
		t.Fatalf("freePort returned out-of-range port %d", port)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("port %d is not bindable: %v", port, err)
	}
	_ = listener.Close()
}

// TestSeedFixtureWritesTheExpectedTree proves the fixture carries what the
// scenarios need: a sessionless task, a live task, a goal and a topic, under
// the folder names the config declares.
func TestSeedFixtureWritesTheExpectedTree(t *testing.T) {
	root := t.TempDir()
	if err := seedFixture(context.Background(), root); err != nil {
		t.Fatalf("seedFixture: %v", err)
	}
	for _, dir := range []string{"25 Tasks", "24 Goals", "23 Topics"} {
		if _, err := os.Stat(filepath.Join(root, dir)); err != nil {
			t.Fatalf("expected %s to exist: %v", dir, err)
		}
	}
	tasks, err := filepath.Glob(filepath.Join(root, "25 Tasks", "*.md"))
	if err != nil {
		t.Fatalf("glob tasks: %v", err)
	}
	if len(tasks) < 2 {
		t.Fatalf("expected at least two tasks, got %d", len(tasks))
	}
	sessionless, err := os.ReadFile(filepath.Join(root, "25 Tasks", "Sessionless Fixture Task.md"))
	if err != nil {
		t.Fatalf("read sessionless task: %v", err)
	}
	if strings.Contains(string(sessionless), "claude_session_id:") {
		t.Fatalf("sessionless fixture task must carry no claude_session_id")
	}
}

// TestSeedFixtureParsesThroughTheRealLoader is the fixture's only real proof.
// The board's specs cannot run in a container, so a fixture whose markdown the
// loader rejects would fail only in the board-down window. ListTasksStrict is
// used deliberately: it fails on an unreadable file instead of silently listing
// a smaller set, which is exactly the failure a plain ListTasks would hide.
func TestSeedFixtureParsesThroughTheRealLoader(t *testing.T) {
	root := t.TempDir()
	if err := seedFixture(context.Background(), root); err != nil {
		t.Fatalf("seedFixture: %v", err)
	}
	storageConfig := &storage.Config{
		TasksDir:  "25 Tasks",
		GoalsDir:  "24 Goals",
		TopicsDir: "23 Topics",
	}

	tasks, err := storage.NewTaskStorage(storageConfig).ListTasksStrict(context.Background(), root)
	if err != nil {
		t.Fatalf("ListTasksStrict: %v", err)
	}
	if len(tasks) != baseFixtureTaskCount+len(deferredFixtures(time.Now().UTC())) {
		t.Fatalf("expected %d fixture tasks, got %d", baseFixtureTaskCount+len(deferredFixtures(time.Now().UTC())), len(tasks))
	}
	for _, task := range tasks {
		if task.Name == "Sessionless Fixture Task" && task.ClaudeSessionID() != "" {
			t.Fatalf("the sessionless fixture task must carry no claude_session_id")
		}
		if task.Name == "Second Hold Fixture Task" {
			if task.Status() != "in_progress" {
				t.Fatalf("second hold fixture task status = %q, want in_progress", task.Status())
			}
			if task.Phase() == nil || *task.Phase() != "execution" {
				t.Fatalf("second hold fixture task phase = %v, want execution", task.Phase())
			}
			if task.Flag() {
				t.Fatalf("second hold fixture task must not be flagged")
			}
		}
		if task.Name == "Refusal Fixture Task" {
			if task.Status() != "in_progress" {
				t.Fatalf("refusal fixture task status = %q, want in_progress", task.Status())
			}
			if task.Phase() == nil || *task.Phase() != "execution" {
				t.Fatalf("refusal fixture task phase = %v, want execution", task.Phase())
			}
			if task.Flag() {
				t.Fatalf("refusal fixture task must not be flagged")
			}
		}
	}

	if _, err := storage.NewGoalStorage(storageConfig).
		FindGoalByName(context.Background(), root, "Fixture Goal"); err != nil {
		t.Fatalf("fixture goal does not parse: %v", err)
	}
}

// TestStubItemPathIsVaultRelative proves the stub's list items carry a
// vault-relative page path — the only shape vault-api's contract emits and the
// only one pageURL/escapeSegments can resolve. An absolute path here is
// re-joined under stubRoot by stubPage and 404s, which surfaces as "page not
// found" on the write path's find while the board, fed by the stream's relative
// paths, still renders — so the suite fails on one spec for a reason that looks
// like a missing page rather than a wrong path.
func TestStubItemPathIsVaultRelative(t *testing.T) {
	// A non-empty root is load-bearing: with stubRoot empty, filepath.Join drops
	// it and the absolute-path bug reads as a relative path, leaving this guard
	// green on the very defect it exists to catch.
	prevRoot := stubRoot
	stubRoot = t.TempDir()
	t.Cleanup(func() { stubRoot = prevRoot })

	item := stubItemFor("25 Tasks", "Sessionless Fixture Task.md")
	want := "25 Tasks/Sessionless Fixture Task.md"
	if item.Path != want {
		t.Fatalf("stub item path = %q, want %q", item.Path, want)
	}
	if strings.HasPrefix(item.Path, "/") {
		t.Fatalf("stub item path %q is absolute; vault-api's contract is vault-relative", item.Path)
	}
}

// TestWriteConfigProducesAConfigTheLoaderAccepts is the only guard on the two
// hand-written YAML files: `make e2e` cannot run in a container, so a wrong
// config path or a missing current_user would ship silently.
func TestWriteConfigProducesAConfigTheLoaderAccepts(t *testing.T) {
	homeDir := t.TempDir()
	vaultPath := filepath.Join(homeDir, "fixture-vault")
	if err := seedFixture(context.Background(), vaultPath); err != nil {
		t.Fatalf("seedFixture: %v", err)
	}
	if err := writeConfig(context.Background(), homeDir, vaultPath); err != nil {
		t.Fatalf("writeConfig: %v", err)
	}
	t.Setenv("HOME", homeDir)

	path := filepath.Join(homeDir, ".config", "vault-ui", "config.yaml")
	config, err := vaultconfig.Load(context.Background(), factory.CreateConfigLoader(""), path)
	if err != nil {
		t.Fatalf("vaultconfig.Load: %v", err)
	}
	if len(config.Vaults) != 2 {
		t.Fatalf("expected two vaults, got %d", len(config.Vaults))
	}
	vault := config.Vaults[0]
	if vault.Name != "fixture" {
		t.Fatalf("expected vault Name %q, got %q", "fixture", vault.Name)
	}
	if vault.TasksFolder != "25 Tasks" {
		t.Fatalf("expected TasksFolder %q, got %q", "25 Tasks", vault.TasksFolder)
	}
	if vault.GoalsFolder != "24 Goals" {
		t.Fatalf("expected GoalsFolder %q, got %q", "24 Goals", vault.GoalsFolder)
	}
	if vault.TopicsFolder != "23 Topics" {
		t.Fatalf("expected TopicsFolder %q, got %q", "23 Topics", vault.TopicsFolder)
	}
	// The second vault is the one the stub never serves. It must still survive
	// the merge, so the board can list it and mark it no-source.
	if config.Vaults[1].Name != "unserved" {
		t.Fatalf("expected second vault Name %q, got %q", "unserved", config.Vaults[1].Name)
	}
	if config.Vaults[1].TasksFolder != "25 Tasks" {
		t.Fatalf("expected unserved TasksFolder %q, got %q", "25 Tasks", config.Vaults[1].TasksFolder)
	}
}

// TestStubServesEventStream is the serialization contract the browser suite
// would otherwise be the only thing to catch. It proves the stub serves the
// sequence cursor and the SSE stream, and that a fixture write reaches the
// stream as a row_changed frame the client can unmarshal. It does not read a
// line before writing a file: the stream only sends a 15 s ping when idle, so
// a bare line read would block the test for 15 s.
func TestStubServesEventStream(t *testing.T) {
	root := t.TempDir()
	if err := seedFixture(context.Background(), root); err != nil {
		t.Fatalf("seedFixture: %v", err)
	}
	if err := startStub(context.Background(), root); err != nil {
		t.Fatalf("startStub: %v", err)
	}
	defer stopStub()

	seqResp, err := http.Get(stubURL + "/api/v1/events/seq")
	if err != nil {
		t.Fatalf("GET events/seq: %v", err)
	}
	var seqBody struct {
		Seq *int64 `json:"seq"`
	}
	if err := json.NewDecoder(seqResp.Body).Decode(&seqBody); err != nil {
		_ = seqResp.Body.Close()
		t.Fatalf("decode events/seq: %v", err)
	}
	_ = seqResp.Body.Close()
	if seqBody.Seq == nil {
		t.Fatalf("events/seq body has no numeric seq")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, stubURL+"/api/v1/events", nil)
	if err != nil {
		t.Fatalf("build events request: %v", err)
	}
	streamResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET events: %v", err)
	}
	defer func() { _ = streamResp.Body.Close() }()
	if streamResp.StatusCode != http.StatusOK {
		t.Fatalf("events status %d, want 200", streamResp.StatusCode)
	}
	if ct := streamResp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("events Content-Type %q, want text/event-stream", ct)
	}

	title := "Stream Fixture Task"
	if err := writeFixtureTask(ctx, root, title); err != nil {
		t.Fatalf("writeFixtureTask: %v", err)
	}

	scanner := bufio.NewScanner(streamResp.Body)
	var data string
	for scanner.Scan() {
		if line := scanner.Text(); strings.HasPrefix(line, "data: ") {
			data = strings.TrimPrefix(line, "data: ")
			break
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read events stream: %v", err)
	}
	if data == "" {
		t.Fatalf("stream sent no data frame")
	}
	var change vaultapi.RowChange
	if err := json.Unmarshal([]byte(data), &change); err != nil {
		t.Fatalf("unmarshal row change: %v", err)
	}
	if change.Seq <= 0 {
		t.Fatalf("expected Seq > 0, got %d", change.Seq)
	}
	if change.Vault != "fixture" {
		t.Fatalf("expected Vault %q, got %q", "fixture", change.Vault)
	}
	if change.Kind != vaultapi.KindTask {
		t.Fatalf("expected Kind %q, got %q", vaultapi.KindTask, change.Kind)
	}
	if change.ID != title {
		t.Fatalf("expected ID %q, got %q", title, change.ID)
	}
	if change.Deleted {
		t.Fatalf("expected Deleted false for a new file")
	}
	if len(change.Item) == 0 {
		t.Fatalf("expected a non-empty Item")
	}
}

// TestStubWatcherOutlivesCallerContext pins the stub watcher's lifetime to the
// stub, not to the context that started it. Ginkgo cancels the node's
// SpecContext when BeforeSuite ends, so a watcher derived from it dies before
// any spec runs and a fixture write never reaches the open board. This test
// starts the stub with a cancelable caller context, opens the stream, cancels
// that caller context, and then writes: a watcher that inherited the caller's
// lifetime emits nothing and the read below times out.
//
// The stream is opened before the write on purpose: the stub has no replay, so
// a frame emitted before the subscriber registers is dropped and the test
// would flake. The stream's own context derives from Background, so cancelling
// the caller context (the one startStub received) does not tear it down.
func TestStubWatcherOutlivesCallerContext(t *testing.T) {
	root := t.TempDir()
	if err := seedFixture(context.Background(), root); err != nil {
		t.Fatalf("seedFixture: %v", err)
	}
	callerCtx, cancelCaller := context.WithCancel(context.Background())
	if err := startStub(callerCtx, root); err != nil {
		cancelCaller()
		t.Fatalf("startStub: %v", err)
	}
	defer stopStub()

	streamCtx, cancelStream := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelStream()
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, stubURL+"/api/v1/events", nil)
	if err != nil {
		t.Fatalf("build events request: %v", err)
	}
	streamResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET events: %v", err)
	}
	defer func() { _ = streamResp.Body.Close() }()
	if streamResp.StatusCode != http.StatusOK {
		t.Fatalf("events status %d, want 200", streamResp.StatusCode)
	}

	// The node that started the stub has finished: cancel the context it
	// passed. The watcher must keep running anyway.
	cancelCaller()

	title := "Outlives Caller Context Task"
	if err := writeFixtureTask(streamCtx, root, title); err != nil {
		t.Fatalf("writeFixtureTask: %v", err)
	}

	scanner := bufio.NewScanner(streamResp.Body)
	var data string
	for scanner.Scan() {
		if line := scanner.Text(); strings.HasPrefix(line, "data: ") {
			data = strings.TrimPrefix(line, "data: ")
			break
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read events stream: %v", err)
	}
	if data == "" {
		t.Fatalf("stream sent no data frame after the caller context was cancelled")
	}
	var change vaultapi.RowChange
	if err := json.Unmarshal([]byte(data), &change); err != nil {
		t.Fatalf("unmarshal row change: %v", err)
	}
	if change.Seq <= 0 {
		t.Fatalf("expected Seq > 0, got %d", change.Seq)
	}
	if change.ID != title {
		t.Fatalf("expected ID %q, got %q", title, change.ID)
	}
	if change.Kind != vaultapi.KindTask {
		t.Fatalf("expected Kind %q, got %q", vaultapi.KindTask, change.Kind)
	}
	if change.Deleted {
		t.Fatalf("expected Deleted false for a new file")
	}
}

// TestStubWriteFailureKnobs pins the two PATCH-failure knobs apart: a plain
// 503 is a refusal (not transient, never retried), while vault-api's boot
// answer 503 {"status":"starting"} is the boot gate (Starting, transient) the
// hold specs rely on. Runs without a browser, through the real writer.
func TestStubWriteFailureKnobs(t *testing.T) {
	server := httptest.NewServer(stubHandler())
	defer server.Close()
	writer := vaultapi.NewWriter(vaultapi.Config{BaseURL: server.URL})
	t.Cleanup(func() {
		armStubWriteRefusals(0)
		armStubWriteFailures(0)
	})

	t.Run("plain 503 is a refusal", func(t *testing.T) {
		t.Cleanup(func() {
			armStubWriteRefusals(0)
			armStubWriteFailures(0)
		})
		armStubWriteRefusals(1)
		err := writer.PatchTask(
			context.Background(), "fixture", "Task", map[string]any{"flag": true},
		)
		var writeErr vaultapi.WriteError
		if !errors.As(err, &writeErr) {
			t.Fatalf("expected WriteError, got %v", err)
		}
		if writeErr.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected Code 503, got %d", writeErr.Code)
		}
		if writeErr.Starting {
			t.Fatalf("plain 503 must not be classified as starting")
		}
		if queue.IsTransient(err) {
			t.Fatalf("plain 503 must not be transient")
		}
	})

	t.Run("boot answer is starting", func(t *testing.T) {
		t.Cleanup(func() {
			armStubWriteRefusals(0)
			armStubWriteFailures(0)
		})
		armStubWriteFailures(1)
		err := writer.PatchTask(
			context.Background(), "fixture", "Task", map[string]any{"flag": true},
		)
		var writeErr vaultapi.WriteError
		if !errors.As(err, &writeErr) {
			t.Fatalf("expected WriteError, got %v", err)
		}
		if writeErr.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected Code 503, got %d", writeErr.Code)
		}
		if !writeErr.Starting {
			t.Fatalf("boot answer must be classified as starting")
		}
	})
}

// TestDeferredFixturesAreRemovable proves the seeded deferred pages can be
// removed, and that the probe can tell the difference — a cleanup assertion
// that also passes with nothing seeded proves nothing. It runs without a
// browser, on its own temp vault, so it cannot disturb the browser specs that
// assert against the shared fixture vault.
func TestDeferredFixturesAreRemovable(t *testing.T) {
	root := t.TempDir()
	if err := seedFixture(context.Background(), root); err != nil {
		t.Fatalf("seedFixture: %v", err)
	}

	want := 4 * len(deferredFixtureDirs)
	if got := countDeferredFixtures(root); got != want {
		t.Fatalf("positive control: expected %d seeded deferred fixtures, got %d", want, got)
	}

	remaining, err := removeDeferredFixtures(root)
	if err != nil {
		t.Fatalf("removeDeferredFixtures: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("expected 0 deferred fixtures after teardown, got %d", remaining)
	}

	storageConfig := &storage.Config{
		TasksDir:  "25 Tasks",
		GoalsDir:  "24 Goals",
		TopicsDir: "23 Topics",
	}
	tasks, err := storage.NewTaskStorage(storageConfig).ListTasksStrict(context.Background(), root)
	if err != nil {
		t.Fatalf("ListTasksStrict: %v", err)
	}
	if len(tasks) != baseFixtureTaskCount {
		t.Fatalf("expected the %d base fixture tasks to survive the cleanup, got %d", baseFixtureTaskCount, len(tasks))
	}
}
