// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package e2e drives the board in a real browser against a real binary.
//
// This file carries no build tag on purpose: everything here needs no browser,
// so `make precommit` compiles and tests it. Only the Ginkgo specs and the
// Playwright wiring carry `//go:build e2e`.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bborbe/errors"
	markdown "github.com/bborbe/vault-markdown"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/golang/glog"
)

var (
	// binaryPath is the built vault-ui binary under test.
	binaryPath string
	// baseURL is the API origin the specs drive.
	baseURL string
	// proc is the running binary, nil when stopped.
	proc *exec.Cmd
	// procStderr holds the binary's stderr for a failure message.
	procStderr string
	// homeDir is the temp HOME the binary reads its config from.
	homeDir string
	// adminPort is the free port the binary's admin server binds, so the suite
	// never competes with the live board's :9090.
	adminPort int
	// stubServer is the fixture vault-api the binary reads, stubURL its origin,
	// and stubRoot the fixture vault the stub serves from.
	stubServer *http.Server
	stubURL    string
	stubRoot   string

	// stubSeq is the monotonic sequence number the stub's event stream carries.
	// Every emitted row frame increments it, so the stream is strictly ordered.
	stubSeq atomic.Int64
	// stubStreamsBlocked simulates a stream-only outage: when set, the events
	// route refuses with 503 and any live connection is closed while the list
	// routes keep serving.
	stubStreamsBlocked atomic.Bool
	// stubStreamsMu guards stubStreams, the set of live event-stream
	// connections blockStreams can close.
	stubStreamsMu sync.Mutex
	// stubStreams is the live subscriber set: one entry per open stream.
	stubStreams = map[*stubSubscriber]struct{}{}
	// stubBroadcast is the fan-out channel the fixture watcher feeds. A
	// broadcaster goroutine copies each frame to every subscriber without
	// blocking, so a slow subscriber drops its copy rather than stalling the
	// watcher.
	stubBroadcast = make(chan []byte, stubFrameBuffer)
	// stubCancel stops the fixture watcher and broadcaster started by
	// listenStub, so a stub restart never leaks goroutines.
	stubCancel context.CancelFunc
)

var (
	// stubFlaggedStatesMu guards the two mutable flagged-states stub values, so
	// a handler never reads a torn status/body pair while a spec switches them.
	stubFlaggedStatesMu sync.Mutex
	// stubFlaggedStatesStatus is the HTTP status the stub answers for
	// claude-wrapper's flagged-states endpoint.
	stubFlaggedStatesStatus = http.StatusOK
	// stubFlaggedStatesBody is the JSON body the stub answers. The default is the
	// one-row-per-state payload the flagged-state marker specs drive.
	stubFlaggedStatesBody = defaultFlaggedStatesBody
)

// defaultFlaggedStatesBody is the healthy wrapper payload the flagged-state
// specs assert against: one row per state the wrapper can report, plus an
// unflagged row the wrapper still classifies. The unflagged row proves the
// card's own flag gate — a classified row with no flag must render no marker.
// The vault-cli name in the fixture is "fixture".
const defaultFlaggedStatesBody = `{"families":[{"family":"fixture","ticked":true,"ticked_at":"2026-12-06T18:00:00Z","counts":{"running":1,"waiting":1,"waiting_on_operator":1,"broken":2,"excluded":1},"total":6,"rows":[{"key":"fixture/task/Broken Fixture Task","state":"broken","reason":"progress-stalled"},{"key":"fixture/task/Waiting Fixture Task","state":"waiting","reason":"parked-until"},{"key":"fixture/task/Waiting On Operator Fixture Task","state":"waiting-on-operator","reason":"parked-on-pr"},{"key":"fixture/task/Running Fixture Task","state":"running","reason":""},{"key":"fixture/task/Excluded Fixture Task","state":"excluded","reason":""},{"key":"fixture/task/Unflagged Fixture Task","state":"broken","reason":"progress-stalled"}]}]}`

// setFlaggedStatesStub replaces the status and body the stub answers with,
// under the same guard the handler reads under.
func setFlaggedStatesStub(status int, body string) {
	stubFlaggedStatesMu.Lock()
	defer stubFlaggedStatesMu.Unlock()
	stubFlaggedStatesStatus = status
	stubFlaggedStatesBody = body
}

// resetFlaggedStatesStub restores the healthy defaults, so a spec that
// simulated a down wrapper cannot strand the specs scheduled after it.
func resetFlaggedStatesStub() {
	setFlaggedStatesStub(http.StatusOK, defaultFlaggedStatesBody)
}

var (
	// stubFoldersDelayMu guards stubFoldersDelay, the artificial delay the stub
	// adds before answering /api/v1/folders. The board's /api/goals reads the
	// folders on the request path, so a spec holds the Goals view in its
	// loading state deterministically by arming this.
	stubFoldersDelayMu sync.Mutex
	stubFoldersDelay   time.Duration
)

// armStubFoldersDelay makes the next /api/v1/folders answers wait d before
// replying, so the board's /api/goals stays in flight for a spec to observe.
func armStubFoldersDelay(d time.Duration) {
	stubFoldersDelayMu.Lock()
	defer stubFoldersDelayMu.Unlock()
	stubFoldersDelay = d
}

// resetStubFoldersDelay restores the immediate answer, so a spec that slowed
// the folders route cannot strand the specs scheduled after it.
func resetStubFoldersDelay() {
	armStubFoldersDelay(0)
}

var (
	// stubReconcileDelayMu guards stubReconcileDelay, how long the stub holds
	// claude-wrapper's reconcile answer: a session that is slow to start.
	stubReconcileDelayMu sync.Mutex
	stubReconcileDelay   time.Duration
)

// armStubReconcileDelay makes the following reconcile answers wait d.
func armStubReconcileDelay(d time.Duration) {
	stubReconcileDelayMu.Lock()
	defer stubReconcileDelayMu.Unlock()
	stubReconcileDelay = d
}

// stubStoresFlags makes an accepted task write land: the page then reads as the
// operator's flag left it. Off, the stub accepts writes without storing them.
var stubStoresFlags atomic.Bool

// storeStubFlag writes the flagged page of the task named id, by title or slug.
func storeStubFlag(id string) error {
	dir := filepath.Join(stubRoot, "25 Tasks")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		title := strings.TrimSuffix(entry.Name(), ".md")
		if title == id || vaultapi.Slugify(title) == id {
			return os.WriteFile(
				filepath.Join(dir, entry.Name()), []byte(operatorFlaggedTaskBody(title)), 0o600,
			)
		}
	}
	return os.ErrNotExist
}

// stubRefusedSuffix marks the fixture titles the stub's reconcile refuses; it
// opens a session for every other one.
const stubRefusedSuffix = " Refused"

// stubReconcile is claude-wrapper's reconcile endpoint. Its detail names the
// row, so a spec can match each toast to the card it clicked.
func stubReconcile(w http.ResponseWriter, r *http.Request) {
	var row struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&row); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	stubReconcileDelayMu.Lock()
	delay := stubReconcileDelay
	stubReconcileDelayMu.Unlock()
	select {
	case <-time.After(delay):
	case <-r.Context().Done():
		return
	}
	result := map[string]any{
		"name": row.Name, "result": "opened", "detail": "created session for " + row.Name,
	}
	if strings.HasSuffix(row.Name, stubRefusedSuffix) {
		result["result"] = "refused:no-slot"
		result["detail"] = "no slot for " + row.Name
	}
	writeStubJSON(w, mustStubJSON(result))
}

// stubFrameBuffer holds a burst of row frames: one spec's clean-up and the next
// spec's pages can land in the same watcher tick, one frame per file.
const stubFrameBuffer = 1024

// stubSubscriber is one live event-stream connection: frames carries the rows
// the broadcaster fans out, and done is closed by blockStreams to end the
// handler (and with it the HTTP connection).
type stubSubscriber struct {
	frames chan []byte
	done   chan struct{}
}

// startStub runs a fixture vault-api serving the seeded fixture's tasks, goals
// and topics, so the board reads a hermetic source instead of the live one. Its
// vault name is "fixture", which the board's case-insensitive match accepts.
func startStub(ctx context.Context, root string) error {
	port, err := freePort(ctx)
	if err != nil {
		return err
	}
	stubURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	stubRoot = root
	return listenStub(ctx)
}

// restartStub re-listens on the same port after stopStub, so a spec that
// simulated the outage does not strand the specs that run after it.
func restartStub(ctx context.Context) error {
	return listenStub(ctx)
}

func listenStub(ctx context.Context) error {
	addr := strings.TrimPrefix(stubURL, "http://")
	stubServer = &http.Server{Addr: addr, Handler: stubHandler()}
	go func() { _ = stubServer.ListenAndServe() }()
	startStubWatcher()
	return waitStub(ctx)
}

// startStubWatcher records the fixture baseline and starts the watcher that
// emits a row event per new or changed page, plus the broadcaster that fans
// those frames out to the live streams. The baseline is taken now, so files
// seeded before the stub started emit nothing — only a mid-run change does.
//
// The watcher's lifetime is the stub's, not the caller's. BeforeSuite hands
// startStub the node's SpecContext, which Ginkgo cancels as soon as the node
// finishes; deriving from it killed the loop immediately after BeforeSuite and
// no fixture write ever reached the board. Deriving from Background makes the
// stub outlive the node that started it, while stopStub/restartStub still own
// the cancel.
func startStubWatcher() {
	// A Background-derived context never self-cancels, so a restart that
	// overwrote stubCancel without cancelling the old pair would orphan the
	// previous watcher and broadcaster for the rest of the suite.
	if stubCancel != nil {
		stubCancel()
	}
	watcherCtx, cancel := context.WithCancel(context.Background())
	stubCancel = cancel
	baseline := snapshotFixture()
	go runStubWatcher(watcherCtx, baseline)
	go runStubBroadcaster(watcherCtx)
}

// runStubWatcher polls the fixture folders every 200ms and emits a row frame
// for each file that appeared or changed, and a delete frame for each that
// disappeared.
func runStubWatcher(ctx context.Context, baseline map[string]stubFileState) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current := snapshotFixture()
			emitStubChanges(baseline, current)
			baseline = current
		}
	}
}

// runStubBroadcaster copies each frame the watcher publishes to every live
// subscriber. A subscriber whose buffer is full drops the frame, and the card it
// carried then never reaches the page, so a drop is printed.
func runStubBroadcaster(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case frame := <-stubBroadcast:
			stubStreamsMu.Lock()
			for sub := range stubStreams {
				select {
				case sub.frames <- frame:
				default:
					fmt.Fprintln(os.Stderr, "e2e stub: subscriber buffer full, row frame dropped")
				}
			}
			stubStreamsMu.Unlock()
		}
	}
}

// stubFileState is one fixture page's change signal: size plus modification
// time. A page whose either changed is treated as changed.
type stubFileState struct {
	size    int64
	modTime time.Time
}

// snapshotFixture records the size and modtime of every markdown page in the
// three fixture folders, keyed by the vault-relative slash path.
func snapshotFixture() map[string]stubFileState {
	out := map[string]stubFileState{}
	for _, dir := range deferredFixtureDirs {
		entries, err := os.ReadDir(filepath.Join(stubRoot, dir))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}
			info, statErr := entry.Info()
			if statErr != nil {
				continue
			}
			rel := filepath.ToSlash(filepath.Join(dir, entry.Name()))
			out[rel] = stubFileState{size: info.Size(), modTime: info.ModTime()}
		}
	}
	return out
}

// emitStubChanges publishes a present frame for every new or changed file and a
// delete frame for every file that vanished since baseline.
func emitStubChanges(baseline, current map[string]stubFileState) {
	for rel, state := range current {
		if prev, ok := baseline[rel]; ok && prev == state {
			continue
		}
		publishStubRow(rel, false)
	}
	for rel := range baseline {
		if _, ok := current[rel]; ok {
			continue
		}
		publishStubRow(rel, true)
	}
}

// publishStubRow builds a RowChange for rel and hands it to the broadcaster.
// A deleted row carries no item.
func publishStubRow(rel string, deleted bool) {
	dir := filepath.ToSlash(filepath.Dir(rel))
	name := filepath.Base(rel)
	title := strings.TrimSuffix(name, ".md")
	change := vaultapi.RowChange{
		Seq:     stubSeq.Add(1),
		Vault:   "fixture",
		Kind:    deferredFixtureKind[dir],
		ID:      title,
		Path:    rel,
		Deleted: deleted,
	}
	if !deleted {
		item := stubItemFor(dir, name)
		change.Item = json.RawMessage(mustStubJSON(item))
	}
	select {
	case stubBroadcast <- []byte(mustStubJSON(change)):
	default:
		glog.Warningf("stub watcher: broadcaster full, dropped %s", rel)
	}
}

// stubItemFor renders one fixture page as a vault-api list item, the same
// mapping stubList applies.
func stubItemFor(dir, name string) stubItem {
	front := stubFrontmatter(filepath.Join(stubRoot, dir, name))
	title := strings.TrimSuffix(name, ".md")
	_, runningSet := front["running"]
	return stubItem{
		ID:            title,
		Title:         title,
		Path:          filepath.ToSlash(filepath.Join(dir, name)),
		Status:        front["status"],
		Phase:         front["phase"],
		Assignee:      front["assignee"],
		Role:          front["role"],
		Vault:         "fixture",
		DeferDate:     front["defer_date"],
		CompletedDate: front["completed_date"],
		// The board joins claude-wrapper's flagged-state verdicts to a flagged
		// row only. The stub's list item must carry the same flag the real
		// vault-api emits, or the marker specs could not fail.
		Flag:      front["flag"] == "true",
		FlagSetBy: front["flag_set_by"],
		// Running mirrors the page's own `running:` frontmatter value and
		// RunningSet reports whether the key is present at all, so the card's
		// wanted-state and pending-marker specs see the same values vault-api
		// serves.
		Running:    front["running"] == "true",
		RunningSet: runningSet,
	}
}

// stubHandler serves the seeded fixture as the vault-api list and event-stream
// endpoints. It re-reads the fixture vault on every request rather than
// answering a fixed body, so a spec that writes a page into the vault sees it on
// the board: the fixture watcher emits a row frame the stream carries to the
// board's EventStream.
func stubHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		// vault-api rejects any `fields` name that is not on its TaskItem, so the
		// stub validates against the full field list too: a misspelled projection
		// must fail the suite, not silently pass against the reduced stubItem.
		if query, ok := r.URL.Query()["fields"]; ok {
			if len(query) == 0 || query[0] == "" {
				w.WriteHeader(http.StatusBadRequest)
				writeStubJSON(w, `{"error":"invalid_filter"}`)
				return
			}
			for _, name := range strings.Split(query[0], ",") {
				if !stubTaskItemFieldSet[name] {
					w.WriteHeader(http.StatusBadRequest)
					writeStubJSON(w, `{"error":"unknown_field"}`)
					return
				}
			}
		}
		// Honour the status union the filtered poll sends; an absent `status`
		// returns the whole list, so waitStub's unfiltered probe still passes.
		writeStubJSON(w, stubList("25 Tasks", r.URL.Query()["status"]))
	})
	mux.HandleFunc("/api/v1/goals", func(w http.ResponseWriter, _ *http.Request) {
		writeStubJSON(w, stubList("24 Goals", nil))
	})
	mux.HandleFunc("/api/v1/folders", func(w http.ResponseWriter, _ *http.Request) {
		stubFoldersDelayMu.Lock()
		delay := stubFoldersDelay
		stubFoldersDelayMu.Unlock()
		if delay > 0 {
			time.Sleep(delay)
		}
		writeStubJSON(w, `{"vault":"fixture","folders":["25 Tasks","24 Goals","23 Topics"],"themes":[],"objectives":[],"goals":["24 Goals"],"tasks":["25 Tasks"]}`)
	})
	mux.HandleFunc("/api/v1/topics", func(w http.ResponseWriter, _ *http.Request) {
		writeStubJSON(w, stubList("23 Topics", nil))
	})
	mux.HandleFunc("/api/v1/assignees", func(w http.ResponseWriter, _ *http.Request) {
		writeStubJSON(w, stubAssignees())
	})
	// The readiness read the per-vault banner polls every 10 s. The stub serves
	// every vault, so the set is empty and the banner stays hidden.
	mux.HandleFunc("/readiness", func(w http.ResponseWriter, _ *http.Request) {
		writeStubJSON(w, `{"ready":true}`)
	})
	// claude-wrapper's flagged-states endpoint. The status and body are mutable
	// so a spec can simulate the wrapper being down or a family that has not
	// ticked. Both are read under the same guard the setters write under.
	mux.HandleFunc("/api/1.0/flagged-states", func(w http.ResponseWriter, _ *http.Request) {
		stubFlaggedStatesMu.Lock()
		status, body := stubFlaggedStatesStatus, stubFlaggedStatesBody
		stubFlaggedStatesMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
	mux.HandleFunc("/api/1.0/reconcile", stubReconcile)
	// The event-stream routes sit above the /api/v1/pages/ prefix handler so a
	// greedy page pattern cannot swallow them.
	mux.HandleFunc("/api/v1/events/seq", func(w http.ResponseWriter, _ *http.Request) {
		writeStubJSON(w, mustStubJSON(map[string]int64{"seq": stubSeq.Load()}))
	})
	mux.HandleFunc("/api/v1/events", stubEvents)
	// One prefix handler dispatches the page routes. The /backlinks suffix is
	// checked first because a single greedy page pattern would swallow it.
	mux.HandleFunc("/api/v1/pages/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/backlinks") {
			stubBacklinks(w, r)
			return
		}
		stubPage(w, r)
	})
	// The write endpoint the board's queue calls. It answers 200 so a queued
	// write can land. Two 503 knobs sit in front of that: armed refusals answer
	// a plain 503 ({"error":"vault-api unavailable"}), which the queue treats as
	// a refusal and never retries; armed boot-gate failures answer vault-api's
	// boot answer ({"status":"starting"}), which the queue holds and retries
	// until it lands. A 4xx would be definitive too, but the refusal spec
	// asserts on the 503 code, so the plain refusal keeps it.
	mux.HandleFunc("/api/v1/tasks/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			id := strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/")
			if id == "" || strings.Contains(id, "/") {
				w.WriteHeader(http.StatusNotFound)
				writeStubJSON(w, `{"error":"not_found"}`)
				return
			}
			stubDocument(w, "25 Tasks", id)
			return
		}
		if r.Method != http.MethodPatch {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		stubWriteRefusalsMu.Lock()
		refusals := stubWriteRefusals
		if refusals > 0 {
			stubWriteRefusals--
		}
		stubWriteRefusalsMu.Unlock()
		if refusals > 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
			writeStubJSON(w, `{"error":"vault-api unavailable"}`)
			return
		}
		stubWriteFailsMu.Lock()
		remaining := stubWriteFails
		if remaining > 0 {
			stubWriteFails--
		}
		stubWriteFailsMu.Unlock()
		if remaining > 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
			writeStubJSON(w, `{"status":"starting"}`)
			return
		}
		if stubStoresFlags.Load() {
			if err := storeStubFlag(strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/")); err != nil {
				glog.Warningf("stub store flag: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
		writeStubJSON(w, `{"status":"success"}`)
	})
	// The typed entity content endpoints the board's storage and single-row
	// reads call: each serves the parsed frontmatter map and the markdown body
	// vault-api produces, so the board parses no frontmatter itself.
	mux.HandleFunc("/api/v1/goals/", func(w http.ResponseWriter, r *http.Request) {
		id, ok := stubContentID(r.URL.Path, "/api/v1/goals/")
		if r.Method != http.MethodGet || !ok {
			w.WriteHeader(http.StatusNotFound)
			writeStubJSON(w, `{"error":"not_found"}`)
			return
		}
		stubDocument(w, "24 Goals", id)
	})
	mux.HandleFunc("/api/v1/topics/", func(w http.ResponseWriter, r *http.Request) {
		id, ok := stubContentID(r.URL.Path, "/api/v1/topics/")
		if r.Method != http.MethodGet || !ok {
			w.WriteHeader(http.StatusNotFound)
			writeStubJSON(w, `{"error":"not_found"}`)
			return
		}
		stubDocument(w, "23 Topics", id)
	})
	return mux
}

// stubConsumePageReadFailure consumes one armed read failure and reports
// whether this request is the one it answers. Both the page route and the
// typed document routes count as reads: the board's write path reads the
// previous entity through a document read.
func stubConsumePageReadFailure() bool {
	stubPageReadFailsMu.Lock()
	defer stubPageReadFailsMu.Unlock()
	if stubPageReadFails <= 0 {
		return false
	}
	stubPageReadFails--
	stubPageReadFailsConsumed++
	return true
}

// stubContentID extracts the entity id from a .../{id}/content route.
func stubContentID(urlPath, prefix string) (string, bool) {
	rest := strings.TrimPrefix(urlPath, prefix)
	if rest == urlPath || !strings.HasSuffix(rest, "/content") {
		return "", false
	}
	id := strings.TrimSuffix(rest, "/content")
	if id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}

// stubDocument answers a typed entity content read from the fixture vault: the
// page's parsed frontmatter map and the markdown body after it. An unknown id
// answers vault-api's not_found.
func stubDocument(w http.ResponseWriter, dir, id string) {
	if stubConsumePageReadFailure() {
		w.WriteHeader(http.StatusServiceUnavailable)
		writeStubJSON(w, `{"status":"starting"}`)
		return
	}
	entries, err := os.ReadDir(filepath.Join(stubRoot, dir))
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		writeStubJSON(w, `{"error":"not_found"}`)
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".md")
		if name != id && vaultapi.Slugify(name) != id {
			continue
		}
		pagePath := filepath.Join(stubRoot, dir, entry.Name())
		frontmatter := map[string]any{}
		for key, value := range stubFrontmatter(pagePath) {
			frontmatter[key] = value
		}
		writeStubJSON(w, mustStubJSON(map[string]any{
			"id":          id,
			"title":       name,
			"frontmatter": frontmatter,
			"body":        stubBody(pagePath),
		}))
		return
	}
	w.WriteHeader(http.StatusNotFound)
	writeStubJSON(w, `{"error":"not_found"}`)
}

// stubBody returns the markdown after a page's frontmatter block.
func stubBody(pagePath string) string {
	raw, err := os.ReadFile(pagePath)
	if err != nil {
		return ""
	}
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

// stubWriteFailsMu guards stubWriteFails, the number of upcoming write requests
// the stub answers 503. A spec arms it before a write and disarms it after.
var stubWriteFailsMu sync.Mutex

var stubWriteFails int

// armStubWriteFailures makes the next n write requests answer vault-api's boot
// gate — 503 {"status":"starting"} — so the hold specs can exercise the hold
// and re-apply path on demand. The queue holds and retries this answer until it
// lands.
func armStubWriteFailures(n int) {
	stubWriteFailsMu.Lock()
	defer stubWriteFailsMu.Unlock()
	stubWriteFails = n
}

// stubWriteRefusalsMu guards stubWriteRefusals, the number of upcoming write
// requests the stub answers with a plain 503 refusal. A spec arms it before a
// write and disarms it after.
var stubWriteRefusalsMu sync.Mutex

var stubWriteRefusals int

// armStubWriteRefusals makes the next n write requests answer a plain 503
// ({"error":"vault-api unavailable"}) — not vault-api's boot gate — so a spec
// can exercise the refusal path on demand. A non-starting 503 is a refusal: the
// queue does not retry it, so the write fails on its first attempt.
func armStubWriteRefusals(n int) {
	stubWriteRefusalsMu.Lock()
	defer stubWriteRefusalsMu.Unlock()
	stubWriteRefusals = n
}

// stubPageReadFailsMu guards stubPageReadFails, the number of upcoming page-read
// requests the stub answers 503, and stubPageReadFailsConsumed, how many armed
// failures the stub actually served since the last arm call.
var stubPageReadFailsMu sync.Mutex

var stubPageReadFails int

var stubPageReadFailsConsumed int

// armStubPageReadFailures makes the next n page-read requests (GET
// /api/v1/pages/..., not the /backlinks suffix route) answer 503 with vault-api's
// boot answer, so a spec can exercise the read-path starting classification on
// demand. It resets the consumed counter.
func armStubPageReadFailures(n int) {
	stubPageReadFailsMu.Lock()
	defer stubPageReadFailsMu.Unlock()
	stubPageReadFails = n
	stubPageReadFailsConsumed = 0
}

// stubPageReadFailuresConsumed reports how many armed page-read failures the stub
// served since the last armStubPageReadFailures call.
func stubPageReadFailuresConsumed() int {
	stubPageReadFailsMu.Lock()
	defer stubPageReadFailsMu.Unlock()
	return stubPageReadFailsConsumed
}

// stubWikilinkPattern matches a [[target]] or [[target|alias]] wikilink.
var stubWikilinkPattern = regexp.MustCompile(`\[\[([^\]|#]+)(?:[|#][^\]]*)?\]\]`)

// stubEmbedPattern matches a ![[target]] embed that sits on a line of its own.
var stubEmbedPattern = regexp.MustCompile(`(?m)^\s*!\[\[([^\]|#]+)(?:[|#][^\]]*)?\]\]\s*$`)

// stubPage answers GET /api/v1/pages/{path} from the fixture vault, computing
// the link and embed maps the renderer needs.
func stubPage(w http.ResponseWriter, r *http.Request) {
	if stubConsumePageReadFailure() {
		w.WriteHeader(http.StatusServiceUnavailable)
		writeStubJSON(w, `{"status":"starting"}`)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/pages/")
	raw, err := os.ReadFile(filepath.Join(stubRoot, filepath.FromSlash(rel)))
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		writeStubJSON(w, `{"error":"not_found"}`)
		return
	}
	body := string(raw)
	byName := stubPagesByName()
	links := map[string]string{}
	for _, target := range stubMatches(stubWikilinkPattern, body) {
		if targetRel, ok := byName[target]; ok {
			links[target] = targetRel
		}
	}
	embeds := map[string]string{}
	for _, target := range stubMatches(stubEmbedPattern, body) {
		targetRel, ok := byName[target]
		if !ok {
			continue
		}
		if embedded, readErr := os.ReadFile(
			filepath.Join(stubRoot, filepath.FromSlash(targetRel)),
		); readErr == nil {
			embeds[target] = string(embedded)
		}
	}
	writeStubJSON(w, mustStubJSON(map[string]any{
		"vault":   r.URL.Query().Get("vault"),
		"path":    rel,
		"name":    strings.TrimSuffix(path.Base(rel), ".md"),
		"content": body,
		"links":   links,
		"embeds":  embeds,
	}))
}

// stubBacklinks answers GET /api/v1/pages/{path}/backlinks by computing the
// inbound set over every markdown page in the fixture vault. The fixture vault
// is tiny, so a full read per request is correct and cheap here.
func stubBacklinks(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/pages/"), "/backlinks")
	if _, err := os.Stat(filepath.Join(stubRoot, filepath.FromSlash(rel))); err != nil {
		w.WriteHeader(http.StatusNotFound)
		writeStubJSON(w, `{"error":"not_found"}`)
		return
	}
	name := strings.TrimSuffix(path.Base(rel), ".md")
	bodies := map[string]string{}
	for _, pageRel := range stubPagesByName() {
		raw, err := os.ReadFile(filepath.Join(stubRoot, filepath.FromSlash(pageRel)))
		if err != nil {
			continue
		}
		bodies[pageRel] = string(raw)
	}
	rels := markdown.Backlinks(bodies, name)
	backlinks := make([]map[string]string, 0, len(rels))
	for _, backlinkRel := range rels {
		backlinks = append(backlinks, map[string]string{
			"path": backlinkRel,
			"name": strings.TrimSuffix(path.Base(backlinkRel), ".md"),
		})
	}
	writeStubJSON(w, mustStubJSON(map[string]any{
		"vault":     r.URL.Query().Get("vault"),
		"path":      rel,
		"name":      name,
		"backlinks": backlinks,
	}))
}

// stubPagesByName maps every markdown page's bare name to its vault-relative
// path.
func stubPagesByName() map[string]string {
	out := map[string]string{}
	_ = filepath.WalkDir(stubRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, relErr := filepath.Rel(stubRoot, p)
		if relErr != nil {
			return nil
		}
		out[strings.TrimSuffix(d.Name(), ".md")] = filepath.ToSlash(rel)
		return nil
	})
	return out
}

// stubMatches returns the first capture group of every pattern match in body.
func stubMatches(pattern *regexp.Regexp, body string) []string {
	matches := pattern.FindAllStringSubmatch(body, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		out = append(out, match[1])
	}
	return out
}

// mustStubJSON marshals v for a stub response.
func mustStubJSON(v any) string {
	body, err := json.Marshal(v)
	if err != nil {
		glog.Warningf("stub marshal: %v", err)
		return `{}`
	}
	return string(body)
}

// stubTaskItemFields is vault-api's full TaskItem JSON field list, matching
// pkg/model.go in vault-api. The stub's reduced stubItem models only 12 fields,
// so `fields=` validation must use this set to accept the 28-name poll
// projection and the 4-name cleanup projection and reject a misspelled name.
var stubTaskItemFields = []string{
	"id", "title", "path", "status", "phase", "task_type", "stage", "assignee",
	"goals", "cluster", "flag", "vault", "updated_at", "blocked_by",
	"claude_session_id", "claude_session_host", "due_date", "planned_date", "defer_date",
	"completed_date", "priority", "jira", "mode", "role", "open_questions",
	"stopped", "stop_date", "flag_set_by", "flag_set_at", "running", "running_set",
}

var stubTaskItemFieldSet = func() map[string]bool {
	set := make(map[string]bool, len(stubTaskItemFields))
	for _, name := range stubTaskItemFields {
		set[name] = true
	}
	return set
}()

// stubItem is one fixture page rendered as a vault-api list item. Only the
// fields the board reads are filled.
type stubItem struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Path     string `json:"path"`
	Status   string `json:"status"`
	Phase    string `json:"phase,omitempty"`
	Assignee string `json:"assignee,omitempty"`
	// Role mirrors the vault-api's `role` projection. Without it the stub would
	// drop the field and the role-badge specs could not fail.
	Role  string `json:"role,omitempty"`
	Vault string `json:"vault"`
	// DeferDate mirrors the vault-api's `defer_date` projection so a seeded
	// defer reaches the board the same way it does in production. Without it
	// the stub silently dropped the field and the deferred-visibility specs
	// could not fail.
	DeferDate string `json:"defer_date,omitempty"`
	// CompletedDate decides whether a completed row is recent enough to show.
	CompletedDate string `json:"completed_date,omitempty"`
	// Flag mirrors the vault-api's `flag` projection. The board only joins a
	// wrapper verdict to a flagged row, so without it the flagged-state marker
	// specs could not fail.
	Flag bool `json:"flag,omitempty"`
	// FlagSetBy mirrors the vault-api's `flag_set_by` projection, "" when absent:
	// only the operator's own flag makes a card wanted running.
	FlagSetBy string `json:"flag_set_by"`
	// Running and RunningSet mirror the vault-api's `running` and `running_set`
	// projections. No omitempty: both keys are always emitted, so the card can
	// tell an explicit `running: false` from an absent key.
	Running    bool `json:"running"`
	RunningSet bool `json:"running_set"`
}

// stubList renders the pages in the fixture's dir as list items, narrowed to the
// requested statuses when any are given. An empty status list returns every
// page, matching the real endpoint's unfiltered read.
func stubList(dir string, statuses []string) string {
	items := make([]stubItem, 0, 4)
	entries, err := os.ReadDir(filepath.Join(stubRoot, dir))
	if err != nil {
		glog.Warningf("stub list %s: %v", dir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		item := stubItemFor(dir, entry.Name())
		if len(statuses) > 0 && !slices.Contains(statuses, item.Status) {
			continue
		}
		items = append(items, item)
	}
	// Mirror the real envelope, including `warnings` as a NUMBER. The stub used
	// to send only `items`, so a client that declared the field as []string
	// passed the whole suite and then failed every live poll with "cannot
	// unmarshal number into Go struct field taskList.warnings".
	body, err := json.Marshal(map[string]any{
		"items":             items,
		"total":             len(items),
		"warnings":          0,
		"index_age_seconds": 0,
		// vaults is the coverage set. The stub serves only the "fixture" vault;
		// the second configured vault is listed but never indexed, so the board
		// has no source for it — the no-source marker's fixture.
		"vaults": []string{"fixture"},
	})
	if err != nil {
		glog.Warningf("stub list %s marshal: %v", dir, err)
		return `{"items":[]}`
	}
	return string(body)
}

// stubAssignees renders GET /api/v1/assignees from the fixture's `assignee`
// frontmatter. The real endpoint unions the named assignees across the three
// list kinds and reports whether any task is unassigned; the stub does the same
// so the board's dropdown reads a real shape rather than an empty body.
func stubAssignees() string {
	named := map[string]bool{}
	hasUnassigned := false
	for _, dir := range []string{"25 Tasks", "24 Goals", "23 Topics"} {
		entries, err := os.ReadDir(filepath.Join(stubRoot, dir))
		if err != nil {
			glog.Warningf("stub assignees %s: %v", dir, err)
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}
			assignee := stubFrontmatter(filepath.Join(stubRoot, dir, entry.Name()))["assignee"]
			if assignee == "" {
				if dir == "25 Tasks" {
					hasUnassigned = true
				}
				continue
			}
			named[assignee] = true
		}
	}
	names := make([]string, 0, len(named))
	for name := range named {
		names = append(names, name)
	}
	slices.Sort(names)
	body, err := json.Marshal(map[string]any{
		"named":          names,
		"has_unassigned": hasUnassigned,
	})
	if err != nil {
		glog.Warningf("stub assignees marshal: %v", err)
		return `{"named":[],"has_unassigned":false}`
	}
	return string(body)
}

// stubFrontmatter reads a page's top-level frontmatter keys. Values are
// unquoted; nested structures are not needed by the fixture.
func stubFrontmatter(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		glog.Warningf("stub frontmatter %s: %v", path, err)
		return out
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return out
	}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			break
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		out[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), `"`)
	}
	return out
}

// waitStub polls until the stub serves its tasks route.
func waitStub(ctx context.Context) error {
	client := &http.Client{Timeout: time.Second}
	deadline := time.After(10 * time.Second)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.Wrap(ctx, ctx.Err(), "wait stub")
		case <-deadline:
			return errors.Errorf(ctx, "stub did not serve within 10s")
		case <-ticker.C:
			resp, err := client.Get(stubURL + "/api/v1/tasks")
			if err != nil {
				continue
			}
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
	}
}

// writeStubJSON writes a fixed JSON body.
func writeStubJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(body))
}

// stubEvents serves GET /api/v1/events as a Server-Sent Events stream. When the
// stream is blocked it refuses with 503 immediately, which simulates a
// stream-only outage: the list routes keep serving.
func stubEvents(w http.ResponseWriter, r *http.Request) {
	if stubStreamsBlocked.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	// Register before the first flush, so a frame the watcher emits the instant
	// the client sees headers is not dropped.
	sub := &stubSubscriber{frames: make(chan []byte, stubFrameBuffer), done: make(chan struct{})}
	stubStreamsMu.Lock()
	stubStreams[sub] = struct{}{}
	stubStreamsMu.Unlock()
	defer func() {
		stubStreamsMu.Lock()
		delete(stubStreams, sub)
		stubStreamsMu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-sub.done:
			return
		case frame := <-sub.frames:
			if _, err := fmt.Fprintf(
				w, "event: %s\ndata: %s\n\n", vaultapi.RowChangedEvent, frame,
			); err != nil {
				return
			}
			flusher.Flush()
		case <-ping.C:
			if _, err := fmt.Fprintf(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// blockStreams refuses new event streams and closes every live one, while the
// list routes keep serving. The vault-ui EventStream sees its connection close
// and marks the source unavailable.
func blockStreams() {
	stubStreamsBlocked.Store(true)
	stubStreamsMu.Lock()
	defer stubStreamsMu.Unlock()
	for sub := range stubStreams {
		select {
		case <-sub.done:
		default:
			close(sub.done)
		}
	}
}

// unblockStreams lets the event stream serve again, so the EventStream
// reconnects and clears the unavailable flag.
func unblockStreams() {
	stubStreamsBlocked.Store(false)
}

// stopStub closes the stub and stops its watcher, so the board's next stream
// connection fails and the outage state is observable.
func stopStub() {
	if stubCancel != nil {
		stubCancel()
		stubCancel = nil
	}
	if stubServer != nil {
		_ = stubServer.Close()
		stubServer = nil
	}
}

// buildBinary compiles the real binary.
func buildBinary(ctx context.Context, repoRoot, out string) error {
	cmd := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-o", out, ".")
	cmd.Dir = repoRoot
	output, err := cmd.CombinedOutput()
	glog.V(2).Infof("go build -o %s . -> err=%v", out, err)
	if err != nil {
		return errors.Wrapf(ctx, err, "build binary: %s", tail(string(output), 2000))
	}
	return nil
}

// freePort reserves a port by binding it and closing the listener.
func freePort(ctx context.Context) (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, errors.Wrap(ctx, err, "reserve port")
	}
	defer func() { _ = listener.Close() }()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.Errorf(ctx, "unexpected address type %T", listener.Addr())
	}
	return addr.Port, nil
}

// seedFixture writes a throwaway vault holding what the scenarios need: tasks in
// several statuses (one sessionless, one aborted), one goal and one topic.
func seedFixture(ctx context.Context, root string) error {
	for _, dir := range []string{"25 Tasks", "24 Goals", "23 Topics", "50 Knowledge Base"} {
		select {
		case <-ctx.Done():
			return errors.Wrap(ctx, ctx.Err(), "seed fixture")
		default:
		}
		if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
			return errors.Wrapf(ctx, err, "create %s", dir)
		}
	}
	files := map[string]string{
		filepath.Join("25 Tasks", "Sessionless Fixture Task.md"):    taskBody("Sessionless Fixture Task", "in_progress", "execution", ""),
		filepath.Join("25 Tasks", "Running Wanted Fixture Task.md"): runningTaskBody("Running Wanted Fixture Task", true),
		filepath.Join("25 Tasks", "Stopped Wanted Fixture Task.md"): runningTaskBody("Stopped Wanted Fixture Task", false),
		filepath.Join("25 Tasks", "Second Hold Fixture Task.md"):    taskBody("Second Hold Fixture Task", "in_progress", "execution", ""),
		filepath.Join("25 Tasks", "Refusal Fixture Task.md"):        taskBody("Refusal Fixture Task", "in_progress", "execution", ""),
		filepath.Join("25 Tasks", "Human Role Fixture Task.md"):     roleTaskBody("Human Role Fixture Task", "human"),
		filepath.Join("25 Tasks", "Agent Role Fixture Task.md"):     roleTaskBody("Agent Role Fixture Task", "agent"),
		filepath.Join("25 Tasks", "Held Fixture Task.md"):           taskBody("Held Fixture Task", "hold", "todo", ""),
		filepath.Join("25 Tasks", "Aborted Fixture Task.md"):        taskBody("Aborted Fixture Task", "aborted", "todo", ""),
		filepath.Join("25 Tasks", "Card Page Fixture.md"):           cardPageBody(),
		filepath.Join("25 Tasks", "Link Target Fixture.md"):         linkTargetBody(),
		// Flagged-state fixtures: one page per wrapper state, five flagged and
		// one unflagged. The unflagged page is classified by the stub too, which
		// proves the card's flag gate rather than the wrapper's classification.
		filepath.Join("25 Tasks", "Broken Fixture Task.md"):              flaggedTaskBody("Broken Fixture Task", true),
		filepath.Join("25 Tasks", "Waiting Fixture Task.md"):             flaggedTaskBody("Waiting Fixture Task", true),
		filepath.Join("25 Tasks", "Waiting On Operator Fixture Task.md"): flaggedTaskBody("Waiting On Operator Fixture Task", true),
		filepath.Join("25 Tasks", "Running Fixture Task.md"):             flaggedTaskBody("Running Fixture Task", true),
		filepath.Join("25 Tasks", "Excluded Fixture Task.md"):            flaggedTaskBody("Excluded Fixture Task", true),
		filepath.Join("25 Tasks", "Unflagged Fixture Task.md"):           flaggedTaskBody("Unflagged Fixture Task", false),
		filepath.Join("24 Goals", "Cross Folder Fixture.md"):             crossFolderGoalBody(),
		filepath.Join("50 Knowledge Base", "No Frontmatter Fixture.md"):  noFrontmatterBody(),
		filepath.Join("24 Goals", "Fixture Goal.md"):                     pageBody("goal", "Fixture Goal", ""),
		filepath.Join("23 Topics", "Fixture Topic.md"):                   pageBody("topic", "Fixture Topic", ""),
		filepath.Join("23 Topics", "Assigned Fixture Topic.md"):          pageBody("topic", "Assigned Fixture Topic", "e2e"),
	}
	for rel, body := range files {
		select {
		case <-ctx.Done():
			return errors.Wrap(ctx, ctx.Err(), "seed fixture")
		default:
		}
		if err := os.WriteFile(filepath.Join(root, rel), []byte(body), 0o600); err != nil {
			return errors.Wrapf(ctx, err, "write %s", rel)
		}
	}
	// Four deferred pages per folder, dated relative to seed time so the
	// inside-window case does not decay into a past case overnight.
	for _, dir := range deferredFixtureDirs {
		for _, fixture := range deferredFixtures(time.Now().UTC()) {
			rel := filepath.Join(dir, fixture.name+".md")
			body := deferredPageBody(deferredFixtureKind[dir], fixture.name, fixture.deferDate)
			if err := os.WriteFile(filepath.Join(root, rel), []byte(body), 0o600); err != nil {
				return errors.Wrapf(ctx, err, "write %s", rel)
			}
		}
	}
	return nil
}

// deferredFixtureDirs are the folders a deferred fixture set is written to. The
// three views list three different directories, so each needs its own set — a
// topic fixture cannot appear in the Tasks or Goals view.
var deferredFixtureDirs = []string{"25 Tasks", "24 Goals", "23 Topics"}

// deferredFixtureKind maps a fixture folder to the page_type its pages carry.
var deferredFixtureKind = map[string]string{
	"25 Tasks":  "task",
	"24 Goals":  "goal",
	"23 Topics": "topic",
}

// deferredFixture is one seeded page: its name and its defer_date, empty when
// the page carries none.
type deferredFixture struct {
	name      string
	deferDate string
}

// deferredFixtures returns the four cases the visibility rule distinguishes,
// dated relative to seed time: inside the 8 h window, in the past, far beyond
// it, and undated.
func deferredFixtures(now time.Time) []deferredFixture {
	return []deferredFixture{
		{"Defer Fixture Inside Window", now.Add(2 * time.Hour).Format(time.RFC3339)},
		{"Defer Fixture Past", now.Add(-24 * time.Hour).Format(time.RFC3339)},
		{"Defer Fixture Far Future", now.Add(30 * 24 * time.Hour).Format(time.RFC3339)},
		{"Defer Fixture Undated", ""},
	}
}

// deferredPageBody renders a fixture page carrying a defer_date, or none when
// deferDate is empty.
func deferredPageBody(kind, title, deferDate string) string {
	deferLine := ""
	if deferDate != "" {
		deferLine = fmt.Sprintf("\ndefer_date: %s", deferDate)
	}
	return fmt.Sprintf(`---
page_type: %s
status: in_progress%s
created_date: "2026-11-13"
---
Tags: [[%s]]

---

%s, written by the e2e fixture.
`, kind, deferLine, kind, title)
}

// countDeferredFixtures returns how many seeded deferred pages exist under
// root. The positive control asserts 4 per folder while they are seeded, so a
// teardown probe that would pass on a no-op cannot.
func countDeferredFixtures(root string) int {
	count := 0
	for _, dir := range deferredFixtureDirs {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "Defer Fixture") {
				count++
			}
		}
	}
	return count
}

// removeDeferredFixtures deletes the seeded deferred pages and returns how many
// remain. Asserting on this rather than on a post-run shell probe is what makes
// the teardown check able to fail: AfterSuite's os.RemoveAll deletes the whole
// vault, so a probe after the suite exits reads zero on any implementation.
func removeDeferredFixtures(root string) (int, error) {
	for _, dir := range deferredFixtureDirs {
		for _, fixture := range deferredFixtures(time.Now().UTC()) {
			path := filepath.Join(root, dir, fixture.name+".md")
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return 0, errors.Wrapf(context.Background(), err, "remove %s", path)
			}
		}
	}
	return countDeferredFixtures(root), nil
}

// taskBody renders a minimal task page the board can parse.
func taskBody(title, status, phase, assignee string) string {
	return fmt.Sprintf(`---
page_type: task
status: %s
phase: %s
priority: 2
created_date: "2026-11-13"%s
---
Tags: [[Task]]

---

%s, written by the e2e fixture.
`, status, phase, assigneeLine(assignee), title)
}

// runningTaskBody renders an in-progress execution task page carrying an
// explicit `running:` frontmatter line, with no claude_session_id so its
// session_state is none. The running-state specs read both the wanted state
// and the pending marker from it.
func runningTaskBody(title string, running bool) string {
	return fmt.Sprintf(`---
page_type: task
status: in_progress
phase: execution
priority: 2
running: %t
created_date: "2026-11-13"
---
Tags: [[Task]]

---

%s, written by the e2e fixture.
`, running, title)
}

// flaggedTaskBody renders an in-progress execution task page that carries a
// `flag: true` frontmatter line when flag is true. The stub derives the list
// item's flag from that line, and the board joins a wrapper verdict only to a
// flagged row — so the line is what makes a card eligible for a marker.
func flaggedTaskBody(title string, flag bool) string {
	flagLine := ""
	if flag {
		flagLine = "\nflag: true"
	}
	return fmt.Sprintf(`---
page_type: task
status: in_progress
phase: execution
priority: 2
created_date: "2026-11-13"%s
---
Tags: [[Task]]

---

%s, written by the e2e fixture.
`, flagLine, title)
}

// operatorFlaggedTaskBody renders the page vault-api leaves after the operator's
// flag write: the flag, its provenance and `running: true` land together.
func operatorFlaggedTaskBody(title string) string {
	return strings.Replace(flaggedTaskBody(title, true),
		"flag: true\n", "flag: true\nflag_set_by: operator\nrunning: true\n", 1)
}

// roleTaskBody renders a task page that declares an owner role, so the role
// badge and the Human chip have a real page value to read. The absence case is
// the sessionless fixture, which declares no role at all.
func roleTaskBody(title, role string) string {
	return fmt.Sprintf(`---
page_type: task
status: in_progress
phase: execution
priority: 2
created_date: "2026-11-13"
role: %s
---
Tags: [[Task]]

---

%s, written by the e2e fixture.
`, role, title)
}

// cardPageBody renders a task whose page carries a table and a resolvable
// wikilink, so the page-view specs assert rendered HTML and in-app navigation
// instead of a URL match.
func cardPageBody() string {
	return `---
page_type: task
status: in_progress
phase: execution
priority: 2
created_date: "2026-11-13"
---
Tags: [[Task]]

---

## Fixture table

| Col A | Col B |
| --- | --- |
| alpha | beta |

See [[Link Target Fixture]] for more.
`
}

// linkTargetBody renders the wikilink target, carrying a body marker the
// navigation assertion looks for.
func linkTargetBody() string {
	return `---
page_type: task
status: in_progress
phase: execution
priority: 2
created_date: "2026-11-13"
---
Tags: [[Task]]

---

Link target body marker, written by the e2e fixture.
`
}

// crossFolderGoalBody renders a goal that links a page in another folder, so the
// cross-folder resolver and backlink specs have a target.
func crossFolderGoalBody() string {
	return `---
page_type: goal
status: in_progress
created_date: "2026-11-13"
---
Tags: [[Goal]]

---

# Cross Folder Fixture

See [[Card Page Fixture]] for the task.
`
}

// noFrontmatterBody renders a page with no frontmatter block, so the page route
// proves it renders such a page instead of erroring.
func noFrontmatterBody() string {
	return `# No Frontmatter Fixture

This page carries no frontmatter block.
`
}

// assigneeLine renders the assignee frontmatter key, or nothing when unset.
func assigneeLine(assignee string) string {
	if assignee == "" {
		return ""
	}
	return "\nassignee: " + assignee
}

// writeFixtureTask drops a new task into a fixture vault mid-run, which is how
// the "vault change reaches the open board" assertion gets its change.
func writeFixtureTask(ctx context.Context, vaultPath, title string) error {
	body := taskBody(title, "in_progress", "execution", "")
	path := filepath.Join(vaultPath, "25 Tasks", title+".md")
	return errors.Wrapf(ctx, os.WriteFile(path, []byte(body), 0o600), "write %s", title)
}

// pageBody renders a minimal goal or topic page.
func pageBody(kind, title, assignee string) string {
	return fmt.Sprintf(`---
page_type: %s
status: in_progress
created_date: "2026-11-13"%s
---
Tags: [[%s]]

---

%s, written by the e2e fixture.
`, kind, assigneeLine(assignee), kind, title)
}

// writeConfig writes both config files: vault-ui's own, and the vault-cli one
// its loader merges. Missing either half fails the load with a message that
// reads as a harness bug.
//
// Two vaults are configured. "fixture" is the vault the stub vault-api serves;
// "unserved" is listed but never indexed, so the board has no source for it.
// Both need their tasks folder present on disk, because the loader skips a
// vault whose tasks folder is missing, and a vault named only in the vault-ui
// half fails the merge.
func writeConfig(ctx context.Context, homeDir, vaultPath string) error {
	unservedPath := filepath.Join(homeDir, "unserved-vault")
	if err := os.MkdirAll(filepath.Join(unservedPath, "25 Tasks"), 0o750); err != nil {
		return errors.Wrap(ctx, err, "create unserved vault tasks folder")
	}

	vaultCLIDir := filepath.Join(homeDir, ".config", "vault-cli")
	if err := os.MkdirAll(vaultCLIDir, 0o750); err != nil {
		return errors.Wrap(ctx, err, "create vault-cli config dir")
	}
	vaultCLI := fmt.Sprintf(`current_user: e2e
vaults:
  fixture:
    name: fixture
    path: %s
    tasks_dir: 25 Tasks
    goals_dir: 24 Goals
    topics_dir: 23 Topics
  unserved:
    name: unserved
    path: %s
    tasks_dir: 25 Tasks
`, vaultPath, unservedPath)
	if err := os.WriteFile(filepath.Join(vaultCLIDir, "config.yaml"), []byte(vaultCLI), 0o600); err != nil {
		return errors.Wrap(ctx, err, "write vault-cli config")
	}

	vaultUIDir := filepath.Join(homeDir, ".config", "vault-ui")
	if err := os.MkdirAll(vaultUIDir, 0o750); err != nil {
		return errors.Wrap(ctx, err, "create vault-ui config dir")
	}
	if err := os.WriteFile(filepath.Join(vaultUIDir, "config.yaml"), []byte("vaults:\n  fixture:\n  unserved:\n"), 0o600); err != nil {
		return errors.Wrap(ctx, err, "write vault-ui config")
	}
	return nil
}

// startBinary launches the binary on the API port and waits until it serves.
// HOME is set on the child's environment only — never os.Setenv, which would
// repoint Playwright's driver cache out of the real home.
func startBinary(ctx context.Context, port int) error {
	reservedAdminPort, err := freePort(ctx)
	if err != nil {
		return errors.Wrap(ctx, err, "reserve admin port")
	}
	adminPort = reservedAdminPort
	cmd := exec.Command(binaryPath)
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("VAULT_UI_LISTEN=127.0.0.1:%d", port),
		fmt.Sprintf("VAULT_UI_ADMIN_LISTEN=127.0.0.1:%d", adminPort),
		"HOME="+homeDir,
		"VAULT_API_URL="+stubURL,
		// Point both wrapper reads — the flagged-state verdicts and the
		// openable hold reasons — at the stub instead of the operator's live
		// wrapper, so the marker specs drive a hermetic source.
		"CLAUDE_WRAPPER_URL="+stubURL,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return errors.Wrap(ctx, err, "start binary")
	}
	proc = cmd
	glog.V(2).Infof("started binary pid=%d port=%d", cmd.Process.Pid, port)

	baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	if err := waitReady(ctx); err != nil {
		// Stop first, then read: os/exec copies the child's stderr in its own
		// goroutine and only Wait joins it. Reading before the stop races that
		// copy and drops whatever the binary wrote on the way out — which is
		// exactly the output a failed start needs.
		stopBinary()
		procStderr = stderr.String()
		return errors.Wrapf(ctx, err, "wait ready: %s", tail(procStderr, 2000))
	}
	return nil
}

// waitReady polls the admin port's /readiness, then proves the API port serves
// the merged config. Readiness alone only proves the vault-cli half loaded.
func waitReady(ctx context.Context) error {
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.After(30 * time.Second)
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return errors.Wrap(ctx, ctx.Err(), "wait readiness")
		case <-deadline:
			return errors.Errorf(ctx, "readiness did not answer 200 within 30s")
		case <-ticker.C:
			resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/readiness", adminPort))
			if err != nil {
				continue
			}
			status := resp.StatusCode
			_ = resp.Body.Close()
			if status == http.StatusOK {
				glog.V(2).Infof("readiness answered 200")
				return proveAPIConfig(ctx, client)
			}
		}
	}
}

// proveAPIConfig checks the API port serves the merged config.
func proveAPIConfig(ctx context.Context, client *http.Client) error {
	resp, err := client.Get(baseURL + "/api/vaults")
	if err != nil {
		return errors.Wrap(ctx, err, "get /api/vaults")
	}
	defer func() { _ = resp.Body.Close() }()
	glog.V(2).Infof("GET /api/vaults -> %d", resp.StatusCode)
	if resp.StatusCode != http.StatusOK {
		return errors.Errorf(ctx, "/api/vaults returned %d", resp.StatusCode)
	}
	return nil
}

// stopBinary terminates the running binary and waits for it, which is what lets
// the stderr copy finish before the buffer is read.
func stopBinary() {
	if proc == nil || proc.Process == nil {
		return
	}
	_ = proc.Process.Kill()
	_ = proc.Wait()
	proc = nil
}

// There is deliberately no "did the child exit early?" probe here. An unreaped
// child is a zombie, and a zombie still answers Signal(0), so every cheap
// liveness check reports alive; detecting the exit means calling Wait, which
// only one owner may do. A dead binary therefore costs the full 30s timeout —
// and the error carries the captured stderr, which is what actually diagnoses it.

// tail keeps the last n bytes of s, for failure messages.
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
