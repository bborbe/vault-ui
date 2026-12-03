// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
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
	// closeAfter makes the first N /events requests return after writing their
	// script, so a spec can exercise the reconnect path.
	closeAfter int
	// seqStatus overrides the cursor endpoint's status when non-zero.
	seqStatus int
	// tasksStatus overrides the tasks endpoint's status when non-zero.
	tasksStatus int
}

func newStreamServer(seq int64, scripts ...string) *streamServer {
	s := &streamServer{seq: seq, scripts: scripts}
	s.server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

func (s *streamServer) handle(w http.ResponseWriter, r *http.Request) {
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
		s.mu.Unlock()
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
		<-r.Context().Done()
	case "/api/v1/tasks":
		s.mu.Lock()
		s.taskRequests++
		status := s.tasksStatus
		s.mu.Unlock()
		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	case "/api/v1/goals", "/api/v1/topics":
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	default:
		http.NotFound(w, r)
	}
}

func (s *streamServer) recordedSince() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int64(nil), s.since...)
}

func (s *streamServer) tasksRead() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taskRequests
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
	f := &streamFixture{
		server:    srv,
		source:    NewSource(New(Config{BaseURL: srv.server.URL}), testClock()),
		published: make(chan publishedEvent, 32),
	}
	stream := NewEventStream(f.source, func(name string, data []byte) {
		f.published <- publishedEvent{name: name, data: append([]byte(nil), data...)}
	}, Config{BaseURL: srv.server.URL})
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

func receiveEvent(ch <-chan publishedEvent) publishedEvent {
	var event publishedEvent
	Eventually(ch, 2*time.Second).Should(Receive(&event))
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

		event := receiveEvent(fixture.published)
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

		Expect(receiveEvent(fixture.published).name).To(Equal("board"))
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
		event := receiveEvent(fixture.published)
		Expect(event.name).To(Equal("board"))
		Expect(srv.tasksRead()).To(BeNumerically(">=", 2))
	})

	It("keeps the cursor when a resync refresh fails", func() {
		resync := sseFrame("resync", `{"seq":9}`)
		srv := newStreamServer(0, resync)
		srv.closeAfter = 1
		srv.tasksStatus = http.StatusInternalServerError
		fixture := newStreamFixture(srv)
		defer fixture.stop()

		// The resync's Refresh fails, so the cursor must not jump to 9: the stream
		// reconnects from the old cursor (0) and publishes no board wake-up.
		Eventually(srv.recordedSince, 4*time.Second).Should(Equal([]int64{0, 0}))
		Consistently(fixture.published, 150*time.Millisecond).ShouldNot(Receive())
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
})
