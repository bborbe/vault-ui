// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"bufio"
	"context"
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bborbe/errors"
	"github.com/bborbe/run"
	"github.com/golang/glog"
)

// RowChange is one vault-api row event: the SSE data frame.
type RowChange struct {
	Seq     int64           `json:"seq"`
	Vault   string          `json:"vault"`
	Kind    string          `json:"kind"`
	ID      string          `json:"id"`
	Path    string          `json:"path"`
	Deleted bool            `json:"deleted"`
	Item    json.RawMessage `json:"item"`
}

// RowChangedEvent is the SSE event name a forwarded row carries.
const RowChangedEvent = "row_changed"

const (
	// resyncEvent is the frame name vault-api sends when the stream's buffer no
	// longer reaches the requested `since`.
	resyncEvent = "resync"
	// eventsSeqPath is the cursor endpoint.
	eventsSeqPath = "/api/v1/events/seq"
	// eventsPath is the row stream endpoint.
	eventsPath = "/api/v1/events"
	// seqTimeout bounds the cursor read; the stream itself is unbounded and is
	// cancelled through its context.
	seqTimeout = 5 * time.Second
	// scannerBufferSize is the maximum SSE line the scanner accepts. An item can
	// be large, so the default 64 KiB is not enough.
	scannerBufferSize = 1 << 20
	// initialBackoff is the first reconnect delay; it doubles to maxBackoff.
	initialBackoff = time.Second
	maxBackoff     = 30 * time.Second
	// readinessInterval is how often the board re-reads vault-api's readiness, so
	// a vault whose index stopped building is named on the board and cleared
	// again when it recovers. It is independent of the row stream: a denied scan
	// pushes no row, so nothing else would ever surface it.
	readinessInterval = 10 * time.Second
	// outageCheckInterval is how often the banner state is compared with the
	// last one announced. The check reads two in-memory flags and a clock.
	outageCheckInterval = time.Second
	// streamIdleLimit is how long a connection may deliver no line at all
	// before it is treated as dropped. vault-api writes a `: keepalive` comment
	// every 15 s; a frozen process holds the TCP connection open and sends
	// nothing, so without this the board would wait forever with a stale cache.
	// It covers the wait for the response headers too, because a frozen process
	// accepts the connection and never answers.
	streamIdleLimit = 45 * time.Second
)

// EventPublisher publishes one typed SSE event by name.
type EventPublisher func(name string, data []byte)

// EventStream subscribes to vault-api's /api/v1/events stream and applies each
// row to the source cache, forwarding it as a typed event. It resumes every
// reconnect from the last applied sequence, so a dropped stream never loses a
// row it had already applied.
type EventStream struct {
	source        *Source
	publish       EventPublisher
	baseURL       string
	http          *http.Client
	gatewaySecret string
	lastSeq       int64
	// idleLimit is the silence bound on one connection. It is a field so tests
	// can use a short limit; zero means streamIdleLimit.
	idleLimit time.Duration
}

// NewEventStream returns an EventStream reading from cfg.BaseURL. Its HTTP
// client carries the same cross-host redirect policy as New, but no Timeout:
// the stream is long-lived, so cancellation is the context, not a deadline.
func NewEventStream(source *Source, publish EventPublisher, cfg Config) *EventStream {
	base, parseErr := url.Parse(cfg.BaseURL)
	return &EventStream{
		source:        source,
		publish:       publish,
		baseURL:       cfg.BaseURL,
		gatewaySecret: cfg.GatewaySecret,
		idleLimit:     streamIdleLimit,
		http: &http.Client{
			CheckRedirect: func(req *http.Request, _ []*http.Request) error {
				if parseErr != nil || base == nil || req.URL.Host != base.Host {
					return stderrors.New("refusing cross-host redirect to " + req.URL.String())
				}
				return nil
			},
		},
	}
}

// Run reads the sequence cursor, runs one full load, opens the stream, and
// applies/forwards frames until ctx is done. The startup order is load-bearing:
// a change before the cursor read is in the full load, and a change after it is
// replayed by the stream, so no change falls in a gap. A dropped stream
// reconnects from the last applied sequence with a bounded backoff.
//
// The banner watch runs from the start, next to the initial load: a board that
// stays open across a vault-ui restart must learn that the load keeps failing.
func (e *EventStream) Run(ctx context.Context) error {
	return run.CancelOnFirstFinish(ctx, e.sync, e.watchOutage)
}

// sync loads the cache and then keeps it current until ctx is done.
func (e *EventStream) sync(ctx context.Context) error {
	if seq, err := e.fetchSeq(ctx); err != nil {
		glog.Warningf("vault-api events: read sequence cursor: %v", err)
	} else {
		e.lastSeq = seq
	}

	// Initial full load before the stream opens. A failed load must not leave the
	// cache empty with the stream applying only deltas to it, so retry with the
	// same backoff a dropped stream uses and open the stream only after success.
	backoff := initialBackoff
	for {
		if ctx.Err() != nil {
			return nil
		}
		if err := e.source.Refresh(ctx); err == nil {
			break
		} else {
			glog.Warningf("vault-api events: initial load: %v", err)
		}
		if !sleepContext(ctx, backoff) {
			return nil
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}

	// The initial load replaces the poll. A board opened before it finished, or a
	// browser reconnecting across a deploy, has an empty view until a row is
	// pushed; the wake-up makes it read the now-loaded cache. The removed
	// SetOnChange wiring used to cover exactly this window.
	e.publish("board", []byte("{}"))

	// Retry a failed full load while the stream stays connected. Without this,
	// only a stream drop re-runs the load, so a transient failure (a timed-out
	// resync load, say) leaves the banner up until the stream reconnects.
	// The readiness loop runs alongside both so a vault whose index stopped
	// building is named without waiting for a row event.
	return run.CancelOnFirstFinish(ctx, e.reconnectLoop, e.retryFailedLoad, e.watchReadiness)
}

// reconnectLoop reopens the event stream from the last applied sequence with a
// bounded backoff until ctx is done.
func (e *EventStream) reconnectLoop(ctx context.Context) error {
	backoff := initialBackoff
	for {
		if ctx.Err() != nil {
			return nil
		}
		// Retry a failed full load before reopening: a resync whose Refresh failed
		// leaves the cache stale and unavailable, and nothing else retries it.
		if e.source.inOutage() {
			if err := e.source.Refresh(ctx); err != nil {
				glog.Warningf("vault-api events: retry load: %v", err)
			}
		}
		connected, err := e.stream(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if connected {
			// A connection that opened and delivered frames resets the delay, so a
			// later drop reconnects quickly instead of inheriting a long backoff.
			backoff = initialBackoff
		}
		glog.Warningf("vault-api events: stream dropped: %v", err)
		e.source.setStreamDown(true)
		if !sleepContext(ctx, backoff) {
			return nil
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

// retryFailedLoad re-runs a full load while the event stream stays connected
// and the last load failed, so the unavailable banner clears once vault-api
// recovers. It runs for ctx's lifetime and backs off from initialBackoff to
// maxBackoff, the same delays a dropped stream uses. A healthy board makes no
// extra requests: it only calls Refresh when loadFailed() is true.
func (e *EventStream) retryFailedLoad(ctx context.Context) error {
	backoff := initialBackoff
	for {
		if !sleepContext(ctx, backoff) {
			return nil
		}
		if !e.source.loadFailed() {
			// Reset so the first check after a new failure fires within
			// initialBackoff rather than inheriting a grown delay.
			backoff = initialBackoff
			continue
		}
		if err := e.source.Refresh(ctx); err != nil {
			glog.Warningf("vault-api events: retry failed load: %v", err)
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
			continue
		}
		backoff = initialBackoff
		// Same untyped wake-up the initial load publishes, so open browsers
		// re-read the now-loaded cache.
		e.publish("board", []byte("{}"))
	}
}

// watchReadiness re-reads vault-api's readiness on a fixed interval for ctx's
// lifetime. A change in the set of attached vaults with no built index wakes the
// open boards, so the "cannot read this vault" banner appears and clears without
// waiting for a row event — a denied scan pushes no row. It reads once before
// the first tick, so a board started while a vault is already down shows the
// banner immediately.
func (e *EventStream) watchReadiness(ctx context.Context) error {
	ticker := time.NewTicker(readinessInterval)
	defer ticker.Stop()
	// lastFailure suppresses the repeat: a vault-api outage already logs its
	// stream reconnects, and the same readiness error every 10 s would bury them.
	// A repeat logs nothing at all — a V(2) heartbeat is on by default here and
	// would itself become the 10 s noise this guard exists to prevent.
	var lastFailure string
	for {
		changed, err := e.source.RefreshReadiness(ctx)
		if err != nil {
			if err.Error() != lastFailure {
				glog.Warningf("vault-api readiness: %v", err)
				lastFailure = err.Error()
			}
		} else {
			lastFailure = ""
			if changed {
				e.publish("board", []byte("{}"))
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// watchOutage wakes the open boards when the banner state changes. The browser
// reads the state only when it loads the board, and the outage window expires
// without any event, so without this an open board would never show the banner.
func (e *EventStream) watchOutage(ctx context.Context) error {
	ticker := time.NewTicker(outageCheckInterval)
	defer ticker.Stop()
	var announced outageState
	for {
		announced = e.announceOutage(announced)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// outageState is the banner state a board renders.
type outageState struct {
	unavailable bool
	degraded    bool
	starting    bool
}

// announceOutage publishes a board wake-up when the banner state differs from
// the one last announced, and returns the current state.
func (e *EventStream) announceOutage(announced outageState) outageState {
	current := e.source.bannerState()
	if current != announced {
		e.publish("board", []byte("{}"))
	}
	return current
}

// authorize attaches the gateway secret to a request. The stream builds its own
// requests rather than going through client, so it repeats the step — without it
// vault-api answers 401 and the stream drops every reconnect.
func (e *EventStream) authorize(req *http.Request) {
	if e.gatewaySecret != "" {
		req.Header.Set(GatewaySecretHeader, e.gatewaySecret)
	}
}

// fetchSeq reads GET /api/v1/events/seq under a short timeout.
func (e *EventStream) fetchSeq(ctx context.Context) (int64, error) {
	seqCtx, cancel := context.WithTimeout(ctx, seqTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(seqCtx, http.MethodGet, e.baseURL+eventsSeqPath, nil)
	if err != nil {
		return 0, errors.Wrapf(ctx, err, "build seq request")
	}
	e.authorize(req)
	resp, err := e.http.Do(req)
	if err != nil {
		return 0, errors.Wrapf(ctx, err, "read seq")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 0, errors.Errorf(ctx, "read seq: status %d", resp.StatusCode)
	}
	var body struct {
		Seq int64 `json:"seq"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, errors.Wrapf(ctx, err, "decode seq")
	}
	return body.Seq, nil
}

// stream opens one connection from the last applied sequence and reads it until
// it ends, fails, or stays silent past idleLimit.
func (e *EventStream) stream(ctx context.Context) (bool, error) {
	limit := e.idleLimit
	if limit <= 0 {
		limit = streamIdleLimit
	}
	// The connection gets its own context so the idle watchdog can cancel a
	// frozen stream without touching the parent: a frozen vault-api holds the
	// TCP connection open and never writes, so silence is the only signal.
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var silent atomic.Bool
	var timerMu sync.Mutex
	var timer *time.Timer
	stopTimer := func() {
		timerMu.Lock()
		defer timerMu.Unlock()
		if timer != nil {
			timer.Stop()
		}
	}
	armTimer := func() {
		timerMu.Lock()
		defer timerMu.Unlock()
		if timer == nil {
			timer = time.AfterFunc(limit, func() {
				silent.Store(true)
				cancel()
			})
			return
		}
		timer.Reset(limit)
	}
	defer stopTimer()
	// Armed before the request: a frozen process accepts the connection and
	// never answers, so the wait for the response headers is silence too.
	armTimer()

	query := url.Values{"since": {strconv.FormatInt(e.lastSeq, 10)}}
	req, err := http.NewRequestWithContext(
		streamCtx, http.MethodGet, e.baseURL+eventsPath+"?"+query.Encode(), nil,
	)
	if err != nil {
		return false, errors.Wrapf(ctx, err, "build events request")
	}
	e.authorize(req)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := e.http.Do(req)
	if err != nil {
		if silent.Load() && ctx.Err() == nil {
			return false, errors.Errorf(
				ctx, "events stream: silent for %s waiting for response headers", limit,
			)
		}
		return false, errors.Wrapf(ctx, err, "open events stream")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false, errors.Errorf(ctx, "events stream: status %d", resp.StatusCode)
	}
	// The stream is live again: clear the disconnected banner. A failed load's
	// flag is tracked separately and is not cleared here.
	e.source.setStreamDown(false)
	frames, err := e.readStream(ctx, resp.Body, armTimer, stopTimer)
	if silent.Load() && ctx.Err() == nil {
		// The watchdog ended the connection: name the silence as the reason so
		// the reconnect log says why the stream dropped.
		return frames > 0, errors.Errorf(
			ctx, "events stream: silent for %s (no line received)", limit,
		)
	}
	// A 200 that closes without a frame is not a healthy connection: the backoff
	// must keep growing until a frame actually arrives.
	return frames > 0, err
}

// readStream parses SSE frames and dispatches each complete one. A blank line
// closes the accumulated frame; comment lines and unknown fields are ignored.
// Every line resets the idle watchdog through arm; dispatching a frame stops it
// through pause and re-arms it after, so a slow resync load is not silence.
func (e *EventStream) readStream(
	ctx context.Context,
	body io.Reader,
	arm func(),
	pause func(),
) (int, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), scannerBufferSize)

	var (
		eventName string
		data      strings.Builder
		hasData   bool
		frames    int
	)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return frames, nil
		}
		arm()
		line := scanner.Text()
		if line == "" {
			if eventName != "" || hasData {
				pause()
				err := e.dispatch(ctx, eventName, []byte(data.String()))
				arm()
				if err != nil {
					return frames, err
				}
				frames++
			}
			eventName = ""
			data.Reset()
			hasData = false
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			eventName = value
		case "data":
			if hasData {
				data.WriteByte('\n')
			}
			data.WriteString(value)
			hasData = true
		}
	}
	if err := scanner.Err(); err != nil {
		if stderrors.Is(err, bufio.ErrTooLong) {
			// One oversized frame must not wedge the stream. A resync reloads the
			// rows this frame carried and advances the cursor only if the reload
			// succeeds, so nothing is skipped silently.
			glog.Warningf("vault-api events: oversized frame, resyncing")
			if err := e.resync(ctx, "oversized frame", nil); err != nil {
				return frames, err
			}
			return frames, errors.Errorf(ctx, "oversized frame skipped")
		}
		return frames, errors.Wrapf(ctx, err, "read events stream")
	}
	return frames, io.EOF
}

// dispatch routes one complete frame. A `resync` frame reloads the cache; any
// other frame with data is a row frame, whatever its event name (the server
// may send `row_changed` or leave the name empty).
func (e *EventStream) dispatch(ctx context.Context, name string, data []byte) error {
	if name == resyncEvent {
		return e.resync(ctx, "resync frame", data)
	}
	if len(data) == 0 {
		return nil
	}
	var change RowChange
	if err := json.Unmarshal(data, &change); err != nil {
		glog.Warningf("vault-api events: malformed frame: %v", err)
		return nil
	}
	return e.applyFrame(ctx, change, data)
}

// applyFrame applies one row change, then forwards the original frame bytes.
// A sequence at or below the cursor is a duplicate; a gap forces a resync.
func (e *EventStream) applyFrame(ctx context.Context, change RowChange, raw []byte) error {
	if change.Seq <= e.lastSeq {
		return nil
	}
	if change.Seq > e.lastSeq+1 {
		glog.Warningf("vault-api events: sequence gap at %d (last %d)", change.Seq, e.lastSeq)
		return e.resync(ctx, "gap", nil)
	}
	if err := e.source.ApplyRowChange(ctx, change); err != nil {
		glog.Warningf("vault-api events: apply seq %d: %v", change.Seq, err)
		return nil
	}
	e.lastSeq = change.Seq
	e.publish(RowChangedEvent, raw)
	return nil
}

// resync reloads the whole cache and wakes the board. The cursor comes from the
// frame's `{seq}` when it carries one, else from a fresh cursor read.
func (e *EventStream) resync(ctx context.Context, reason string, data []byte) error {
	var payload struct {
		Seq int64 `json:"seq"`
	}
	hasSeq := false
	if len(data) > 0 {
		// Only a positive seq is a cursor. A `{}` or a body with seq 0 is not:
		// treating it as one would rewind the cursor to 0 and replay the buffer.
		if err := json.Unmarshal(data, &payload); err == nil && payload.Seq > 0 {
			hasSeq = true
		}
	}
	if hasSeq {
		glog.Warningf("vault-api events: resync (reason=%s) at seq %d", reason, payload.Seq)
	} else {
		glog.Warningf("vault-api events: resync (reason=%s) at seq %d", reason, e.lastSeq)
	}
	// Read the cursor before the load, not after: a change published between the
	// load and a later cursor read would be at or below the cursor and dropped as
	// a duplicate. A change after the cursor read is replayed by the stream.
	var seq int64
	if !hasSeq {
		read, err := e.fetchSeq(ctx)
		if err != nil {
			glog.Warningf("vault-api events: resync seq: %v", err)
			return err
		}
		seq = read
	}
	if err := e.source.Refresh(ctx); err != nil {
		// Do not advance the cursor: the rows this resync was to reconcile are not
		// loaded, so the next reconnect must replay from the old cursor. Return the
		// error so the connection closes and reconnects with backoff; otherwise
		// every later frame on this connection re-triggers the same full poll.
		glog.Warningf(
			"vault-api events: resync refresh failed, keeping cursor %d: %v",
			e.lastSeq,
			err,
		)
		return errors.Wrapf(ctx, err, "resync refresh")
	}
	e.publish("board", []byte("{}"))
	if hasSeq {
		e.lastSeq = payload.Seq
		return nil
	}
	e.lastSeq = seq
	return nil
}

// sleepContext waits for d or until ctx is done, reporting whether the wait
// completed.
func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
