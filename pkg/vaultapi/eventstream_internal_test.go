// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// publishedEvent is one typed event the stream forwarded.
type publishedEvent struct {
	name string
	data []byte
}

// streamServer serves the cursor, the SSE stream and the list endpoints the
// resync's Refresh reads. Each /events request takes the next scripted body and
// then holds the connection open until the client cancels it.
type streamServer struct {
	server *httptest.Server

	mu           sync.Mutex
	seq          int64
	scripts      []string
	since        []int64
	requests     int
	taskRequests int
	// paths records every request path in arrival order, so a spec can assert
	// the startup sequence.
	paths []string
	// closeAfter makes the first N /events requests return after writing their
	// script, so a spec can exercise the reconnect path.
	closeAfter int
	// taskFailures makes the next N /api/v1/tasks requests fail, so a spec can
	// exercise a failing initial load.
	taskFailures int
	// seqStatus overrides the cursor endpoint's status when non-zero.
	seqStatus int
	// tasksStatus overrides the tasks endpoint's status when non-zero.
	tasksStatus int
	// hangHeaders makes an /events request never answer its headers, the way
	// a frozen process accepts the connection and sends nothing back.
	hangHeaders bool
	// keepalive makes an /events request write an SSE comment every interval,
	// the way vault-api's 15 s keepalive does.
	keepalive time.Duration
	// tasksDelay delays every /api/v1/tasks answer, so a spec can make a
	// resync's full load take longer than the stream's idle limit.
	tasksDelay time.Duration
}

func newStreamServer(seq int64, scripts ...string) *streamServer {
	s := &streamServer{seq: seq, scripts: scripts}
	s.server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

func (s *streamServer) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.paths = append(s.paths, r.URL.Path)
	s.mu.Unlock()
	switch r.URL.Path {
	case eventsSeqPath:
		s.mu.Lock()
		seq := s.seq
		status := s.seqStatus
		s.mu.Unlock()
		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"seq":%d}`, seq)
	case eventsPath:
		s.mu.Lock()
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		s.since = append(s.since, since)
		index := s.requests
		s.requests++
		script := ""
		if index < len(s.scripts) {
			script = s.scripts[index]
		}
		closeAfter := s.closeAfter
		hangHeaders := s.hangHeaders
		keepalive := s.keepalive
		s.mu.Unlock()
		if hangHeaders {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if script != "" {
			_, _ = io.WriteString(w, script)
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		if index < closeAfter {
			return
		}
		if keepalive > 0 {
			ticker := time.NewTicker(keepalive)
			defer ticker.Stop()
			for {
				select {
				case <-r.Context().Done():
					return
				case <-ticker.C:
					_, _ = io.WriteString(w, ": keepalive\n\n")
					if flusher, ok := w.(http.Flusher); ok {
						flusher.Flush()
					}
				}
			}
		}
		<-r.Context().Done()
	case "/api/v1/tasks":
		s.mu.Lock()
		s.taskRequests++
		status := s.tasksStatus
		fail := s.taskFailures > 0
		if fail {
			s.taskFailures--
		}
		delay := s.tasksDelay
		s.mu.Unlock()
		if delay > 0 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(delay):
			}
		}
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	case "/api/v1/goals", "/api/v1/topics":
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	case "/readiness":
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ready":true}`)
	default:
		http.NotFound(w, r)
	}
}

func (s *streamServer) recordedSince() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int64(nil), s.since...)
}

// failTasks makes the next n /api/v1/tasks requests fail. A spec calls it while
// the fixture is running, so it takes the lock to avoid racing the handler.
func (s *streamServer) failTasks(n int) {
	s.mu.Lock()
	s.taskFailures = n
	s.mu.Unlock()
}

func (s *streamServer) tasksRead() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taskRequests
}

func (s *streamServer) requestPaths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.paths...)
}

// streamFixture drives one EventStream against a streamServer.
type streamFixture struct {
	server    *streamServer
	source    *Source
	published chan publishedEvent
	cancel    context.CancelFunc
	done      chan struct{}
}

func newStreamFixture(srv *streamServer) *streamFixture {
	return newStreamFixtureIdle(srv, 0)
}

// newStreamFixtureIdle is newStreamFixture with a short stream idle limit, so a
// spec can exercise the silence watchdog without waiting 45 s.
func newStreamFixtureIdle(srv *streamServer, idle time.Duration) *streamFixture {
	f := &streamFixture{
		server:    srv,
		source:    NewSource(New(Config{BaseURL: srv.server.URL}), testClock()),
		published: make(chan publishedEvent, 32),
	}
	stream := NewEventStream(f.source, func(name string, data []byte) {
		f.published <- publishedEvent{name: name, data: append([]byte(nil), data...)}
	}, Config{BaseURL: srv.server.URL})
	if idle > 0 {
		stream.idleLimit = idle
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	f.done = make(chan struct{})
	go func() {
		defer close(f.done)
		_ = stream.Run(ctx)
	}()
	return f
}

func (f *streamFixture) stop() {
	f.cancel()
	<-f.done
	f.server.server.Close()
}

func sseFrame(name, data string) string {
	return "event: " + name + "\ndata: " + data + "\n\n"
}

// receiveEvent returns the next non-board event. The initial load publishes one
// board wake-up before the stream opens, so a row-expecting spec skips it.
func receiveEvent(ch <-chan publishedEvent) publishedEvent {
	var event publishedEvent
	Eventually(func() bool {
		select {
		case event = <-ch:
			return event.name != "board"
		default:
			return false
		}
	}, 2*time.Second).Should(BeTrue())
	return event
}

// receiveBoard returns the next board wake-up (the initial load's or a resync's).
func receiveBoard(ch <-chan publishedEvent) publishedEvent {
	var event publishedEvent
	Eventually(func() bool {
		select {
		case event = <-ch:
			return event.name == "board"
		default:
			return false
		}
	}, 2*time.Second).Should(BeTrue())
	return event
}

var _ = Describe("EventStream", func() {
	It("opens the stream at the sequence it read", func() {
		srv := newStreamServer(7)
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		Eventually(srv.recordedSince, 2*time.Second).Should(Equal([]int64{7}))
	})

	It("applies a present row and forwards the original bytes", func() {
		data := `{"seq":1,"vault":"personal","kind":"task","id":"T1",` +
			`"deleted":false,"item":{"id":"T1","title":"T1","vault":"personal","status":"todo"}}`
		srv := newStreamServer(0, sseFrame(RowChangedEvent, data))
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		event := receiveEvent(fixture.published)
		Expect(event.name).To(Equal(RowChangedEvent))
		Expect(string(event.data)).To(Equal(data))
		Expect(fixture.source.Tasks("Personal")).To(HaveLen(1))
	})

	It("applies a deleted row, removes it and forwards it", func() {
		present := `{"seq":1,"vault":"personal","kind":"task","id":"T1",` +
			`"item":{"id":"T1","title":"T1","vault":"personal","status":"todo"}}`
		deleted := `{"seq":2,"vault":"personal","kind":"task","id":"T1","deleted":true}`
		srv := newStreamServer(0, sseFrame(RowChangedEvent, present)+sseFrame("", deleted))
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		Expect(receiveEvent(fixture.published).name).To(Equal(RowChangedEvent))
		Expect(receiveEvent(fixture.published).name).To(Equal(RowChangedEvent))
		Expect(fixture.source.Tasks("Personal")).To(BeEmpty())
	})

	It("drops a frame at or below the last applied sequence", func() {
		first := `{"seq":1,"vault":"personal","kind":"task","id":"T1",` +
			`"item":{"id":"T1","title":"T1","vault":"personal","status":"todo"}}`
		second := `{"seq":2,"vault":"personal","kind":"task","id":"T2",` +
			`"item":{"id":"T2","title":"T2","vault":"personal","status":"todo"}}`
		script := sseFrame(RowChangedEvent, first) +
			sseFrame(RowChangedEvent, first) +
			sseFrame(RowChangedEvent, second)
		srv := newStreamServer(0, script)
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		Expect(string(receiveEvent(fixture.published).data)).To(Equal(first))
		Expect(string(receiveEvent(fixture.published).data)).To(Equal(second))
		Consistently(fixture.published, 150*time.Millisecond).ShouldNot(Receive())
	})

	It("resyncs on a sequence gap and wakes the board", func() {
		gap := `{"seq":5,"vault":"personal","kind":"task","id":"T1",` +
			`"item":{"id":"T1","title":"T1","vault":"personal","status":"todo"}}`
		srv := newStreamServer(0, sseFrame(RowChangedEvent, gap))
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		event := receiveBoard(fixture.published)
		Expect(event.name).To(Equal("board"))
		Expect(srv.tasksRead()).To(BeNumerically(">=", 2))
	})

	It("resyncs from a resync frame and resumes at its sequence", func() {
		resync := sseFrame("resync", `{"seq":9}`)
		next := `{"seq":10,"vault":"personal","kind":"task","id":"T1",` +
			`"item":{"id":"T1","title":"T1","vault":"personal","status":"todo"}}`
		srv := newStreamServer(0, resync+sseFrame(RowChangedEvent, next))
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		Expect(receiveBoard(fixture.published).name).To(Equal("board"))
		event := receiveEvent(fixture.published)
		Expect(event.name).To(Equal(RowChangedEvent))
		Expect(string(event.data)).To(Equal(next))
		Expect(srv.tasksRead()).To(BeNumerically(">=", 2))
	})

	It("reconnects from the last applied sequence after a drop", func() {
		data := `{"seq":1,"vault":"personal","kind":"task","id":"T1",` +
			`"item":{"id":"T1","title":"T1","vault":"personal","status":"todo"}}`
		srv := newStreamServer(0, sseFrame(RowChangedEvent, data))
		srv.closeAfter = 1
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		Expect(receiveEvent(fixture.published).name).To(Equal(RowChangedEvent))
		Eventually(srv.recordedSince, 4*time.Second).Should(Equal([]int64{0, 1}))
	})

	It("falls back to sequence zero when the cursor read fails", func() {
		srv := newStreamServer(5)
		srv.seqStatus = http.StatusInternalServerError
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		Eventually(srv.recordedSince, 2*time.Second).Should(Equal([]int64{0}))
	})

	It("resyncs on an oversized frame instead of skipping rows", func() {
		oversized := "data: " + strings.Repeat("x", scannerBufferSize+1) + "\n\n"
		srv := newStreamServer(0, oversized)
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		// The scanner rejects the frame; a resync reloads the rows it carried and
		// wakes the board, rather than advancing the cursor past them.
		event := receiveBoard(fixture.published)
		Expect(event.name).To(Equal("board"))
		Expect(srv.tasksRead()).To(BeNumerically(">=", 2))
	})

	It("keeps the cursor when a resync refresh fails", func() {
		srv := newStreamServer(0)
		srv.tasksStatus = http.StatusInternalServerError
		defer srv.server.Close()
		source := NewSource(New(Config{BaseURL: srv.server.URL}), testClock())
		stream := NewEventStream(source, func(string, []byte) {}, Config{BaseURL: srv.server.URL})
		stream.lastSeq = 4

		// The resync's Refresh fails, so the cursor must not jump to 9: a later
		// reconnect replays from 4.
		stream.resync(context.Background(), "test", []byte(`{"seq":9}`))
		Expect(stream.lastSeq).To(Equal(int64(4)))
	})

	It("reads the resync cursor before the load so a change between them is not skipped", func() {
		var mu sync.Mutex
		seq := int64(5)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case eventsSeqPath:
				mu.Lock()
				current := seq
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"seq":%d}`, current)
			case "/api/v1/tasks":
				// A change published between the cursor read and the load.
				mu.Lock()
				seq++
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"items":[]}`)
			case "/api/v1/goals", "/api/v1/topics":
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"items":[]}`)
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()
		var published []publishedEvent
		source := NewSource(New(Config{BaseURL: srv.URL}), testClock())
		stream := NewEventStream(source, func(name string, data []byte) {
			published = append(published, publishedEvent{name: name, data: append([]byte(nil), data...)})
		}, Config{BaseURL: srv.URL})
		stream.lastSeq = 4

		Expect(stream.resync(context.Background(), "test", nil)).To(Succeed())
		Expect(stream.lastSeq).To(Equal(int64(5)))

		// The row published at seq 6 after the cursor read is applied, not dropped
		// as a duplicate.
		row := RowChange{
			Seq: 6, Vault: "personal", Kind: KindTask, ID: "T1",
			Item: json.RawMessage(
				`{"id":"T1","title":"T1","vault":"personal","status":"todo"}`,
			),
		}
		raw, err := json.Marshal(row)
		Expect(err).NotTo(HaveOccurred())
		Expect(stream.applyFrame(context.Background(), row, raw)).To(Succeed())
		forwarded := false
		for _, event := range published {
			if event.name == RowChangedEvent {
				forwarded = true
			}
		}
		Expect(forwarded).To(BeTrue(), "the row after the cursor read is forwarded, not dropped")
		Expect(source.Tasks("Personal")).To(HaveLen(1))
	})

	It("sends the gateway secret on both the seq and the stream request", func() {
		var seqSecret, streamSecret string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/events/seq") {
				seqSecret = r.Header.Get(GatewaySecretHeader)
				_, _ = w.Write([]byte(`{"seq":1}`))
				return
			}
			streamSecret = r.Header.Get(GatewaySecretHeader)
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()
		stream := NewEventStream(
			nil, func(string, []byte) {}, Config{BaseURL: srv.URL, GatewaySecret: "shared-secret"},
		)

		// Without the header vault-api answers 401 on both calls and the stream
		// drops every reconnect, which the board renders as "unavailable".
		_, err := stream.fetchSeq(context.Background())
		Expect(err).NotTo(HaveOccurred())
		_, _ = stream.stream(context.Background())
		Expect(seqSecret).To(Equal("shared-secret"))
		Expect(streamSecret).To(Equal("shared-secret"))
	})

	It("refuses a cross-host redirect", func() {
		stream := NewEventStream(nil, func(string, []byte) {}, Config{BaseURL: "http://a.example"})
		other := httptest.NewRequest(http.MethodGet, "http://b.example/x", nil)
		Expect(stream.http.CheckRedirect(other, nil)).To(HaveOccurred())
		same := httptest.NewRequest(http.MethodGet, "http://a.example/x", nil)
		Expect(stream.http.CheckRedirect(same, nil)).To(Succeed())
	})

	It("logs and drops a malformed frame", func() {
		valid := `{"seq":1,"vault":"personal","kind":"task","id":"T1",` +
			`"item":{"id":"T1","title":"T1","vault":"personal","status":"todo"}}`
		script := sseFrame(RowChangedEvent, `{bad`) + sseFrame(RowChangedEvent, valid)
		srv := newStreamServer(0, script)
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		event := receiveEvent(fixture.published)
		Expect(string(event.data)).To(Equal(valid))
		Consistently(fixture.published, 150*time.Millisecond).ShouldNot(Receive())
	})

	It("reads the cursor, runs one full load, then opens the stream", func() {
		srv := newStreamServer(7)
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		// seq, two task queries, goals, topics, then the stream — plus the
		// readiness read the board's per-vault banner needs. The readiness loop
		// repeats, so the sequence is asserted by position, not by a total.
		Eventually(srv.requestPaths, 2*time.Second).Should(ContainElement("/readiness"))
		paths := srv.requestPaths()
		Expect(paths[0]).To(Equal(eventsSeqPath))
		taskIdx := indexOfPath(paths, "/api/v1/tasks")
		eventsIdx := indexOfPath(paths, eventsPath)
		Expect(taskIdx).To(BeNumerically(">", 0))
		Expect(eventsIdx).To(BeNumerically(">", taskIdx))
		Expect(srv.recordedSince()).To(Equal([]int64{7}))
	})

	It("retries a failed initial load and does not clear availability over it", func() {
		srv := newStreamServer(0)
		srv.taskFailures = 1
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		// The first load fails; the banner must not clear before a load succeeds.
		Eventually(fixture.source.Unavailable, 500*time.Millisecond).Should(BeTrue())
		Consistently(fixture.source.Unavailable, 300*time.Millisecond).Should(BeTrue())

		// The retry succeeds and only then does the stream open.
		Eventually(srv.recordedSince, 4*time.Second).Should(Equal([]int64{0}))
		Expect(srv.tasksRead()).To(BeNumerically(">=", 3))
		Eventually(fixture.source.Unavailable, 2*time.Second).Should(BeFalse())
	})

	It("wakes the open boards while the initial load keeps failing", func() {
		srv := newStreamServer(0)
		srv.taskFailures = 2
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		// The stream opens only after a load succeeded, so a wake-up before that
		// can only come from the banner watch.
		var event publishedEvent
		Eventually(fixture.published, 3*time.Second).Should(Receive(&event))
		Expect(event.name).To(Equal("board"))
		Expect(srv.recordedSince()).To(BeEmpty())
	})

	// This fails on the code before the retry loop: with the stream held open,
	// nothing re-runs the load, so the unavailable flag never clears.
	It("clears a failed load while the stream stays connected", func() {
		frame := `{"seq":1,"vault":"personal","kind":"task","id":"T1",` +
			`"item":{"id":"T1","title":"T1","vault":"personal","status":"todo"}}`
		srv := newStreamServer(0, sseFrame(RowChangedEvent, frame))
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		// Wait for the initial load to succeed and the stream to open; the stream
		// then holds the connection open (no drop).
		Eventually(srv.recordedSince, 2*time.Second).Should(HaveLen(1))
		Expect(fixture.source.loadFailed()).To(BeFalse())

		// Fail one full load directly. The stream is still connected, so only
		// the retry loop can clear the flag.
		srv.failTasks(1)
		Expect(fixture.source.Refresh(context.Background())).To(HaveOccurred())
		Expect(fixture.source.loadFailed()).To(BeTrue())

		Eventually(fixture.source.loadFailed, 4*time.Second).Should(BeFalse())

		// The flag cleared without the stream dropping: no second open.
		Expect(srv.recordedSince()).To(HaveLen(1))
	})

	It("records an outage while the stream is down and clears it on reopen", func() {
		srv := newStreamServer(0)
		srv.closeAfter = 1
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		Eventually(fixture.source.inOutage, 2*time.Second).Should(BeTrue())
		Eventually(fixture.source.inOutage, 4*time.Second).Should(BeFalse())
	})

	It("makes no task request while the stream is idle", func() {
		srv := newStreamServer(0)
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		Eventually(srv.recordedSince, 2*time.Second).Should(HaveLen(1))
		// The single initial load issues exactly two task queries; a periodic
		// poll would add more within the hold window.
		Consistently(srv.tasksRead, 12*time.Second).Should(Equal(2))
	})

	It("drops a connection that delivers nothing after the headers and names the silence", func() {
		srv := newStreamServer(0)
		fixture := newStreamFixtureIdle(srv, 150*time.Millisecond)
		defer fixture.stop()

		// The server answers 200 and then sends no line at all: the watchdog
		// ends the connection and the loop reconnects from the same cursor.
		Eventually(srv.recordedSince, 4*time.Second).Should(HaveLen(2))
		Eventually(fixture.source.inOutage, 2*time.Second).Should(BeTrue())

		direct := newStreamServer(0)
		defer direct.server.Close()
		source := NewSource(New(Config{BaseURL: direct.server.URL}), testClock())
		stream := NewEventStream(source, func(string, []byte) {}, Config{BaseURL: direct.server.URL})
		stream.idleLimit = 150 * time.Millisecond
		_, err := stream.stream(context.Background())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("silent"))
	})

	It("drops a connection that never sends the response headers", func() {
		srv := newStreamServer(0)
		srv.hangHeaders = true
		fixture := newStreamFixtureIdle(srv, 150*time.Millisecond)
		defer fixture.stop()

		// A frozen process accepts the connection and never answers: the header
		// wait is bounded by the same idle limit.
		Eventually(srv.recordedSince, 4*time.Second).Should(HaveLen(2))
		Eventually(fixture.source.inOutage, 2*time.Second).Should(BeTrue())

		direct := newStreamServer(0)
		direct.hangHeaders = true
		defer direct.server.Close()
		source := NewSource(New(Config{BaseURL: direct.server.URL}), testClock())
		stream := NewEventStream(source, func(string, []byte) {}, Config{BaseURL: direct.server.URL})
		stream.idleLimit = 150 * time.Millisecond
		_, err := stream.stream(context.Background())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("silent"))
	})

	It("keeps a connection alive on comments well past the idle limit", func() {
		srv := newStreamServer(0)
		// A keepalive every 100 ms against a 600 ms limit leaves room for a
		// loaded host to delay a tick without tripping the watchdog.
		srv.keepalive = 100 * time.Millisecond
		fixture := newStreamFixtureIdle(srv, 600*time.Millisecond)
		defer fixture.stop()

		Eventually(srv.recordedSince, 4*time.Second).Should(HaveLen(1))
		Consistently(srv.recordedSince, 1200*time.Millisecond).Should(HaveLen(1))
		Expect(fixture.source.inOutage()).To(BeFalse())
	})

	It("does not count a slow resync load as silence", func() {
		srv := newStreamServer(0, sseFrame("resync", `{"seq":9}`))
		srv.tasksDelay = 400 * time.Millisecond
		// vault-api's keepalives keep arriving while the resync's load runs.
		srv.keepalive = 100 * time.Millisecond
		fixture := newStreamFixtureIdle(srv, 600*time.Millisecond)
		defer fixture.stop()

		// The resync's full load takes ~800 ms, past the idle limit. The
		// watchdog is paused while the frame is applied, so the stream stays.
		Eventually(srv.recordedSince, 4*time.Second).Should(HaveLen(1))
		Eventually(srv.tasksRead, 6*time.Second).Should(BeNumerically(">=", 4))
		Consistently(srv.recordedSince, 1200*time.Millisecond).Should(HaveLen(1))
		Expect(fixture.source.inOutage()).To(BeFalse())
	})
})

// indexOfPath returns the first index of path in paths, or -1.
func indexOfPath(paths []string, path string) int {
	for i, p := range paths {
		if p == path {
			return i
		}
	}
	return -1
}
