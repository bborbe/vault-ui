// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package queue holds vault-ui's pending frontmatter writes in memory, one FIFO
// per vault.
//
// Each vault's writes are applied one at a time, in submission order, by that
// vault's own consumer goroutine; a vault with nothing pending runs no
// background work at all, and a write to one vault is never held up by another
// vault's backlog. Enqueue never waits for the write to be applied, so the
// request that asked for it can answer at once.
//
// Nothing is persisted: a crash loses every write that had not been applied
// yet, and the vault keeps its last written state. On shutdown the consumers
// stop applying and drop what is left, logging the count per vault.
//
// The seam is deliberately three operations wide — Enqueue, Consume, Done — and
// is to be replaced by libqueue when that library lands. Shutdown has no
// timeout: Consume blocks until every in-flight Apply has returned, even one
// that ignores its cancelled context, and the service manager escalates to
// SIGKILL if a write never comes back.
package queue

import (
	"context"
	stderrors "errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/bborbe/errors"
	"github.com/bborbe/run"
	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// Write is one queued vault write.
type Write struct {
	// Vault is the configured vault name. It keys the FIFO the write joins;
	// writes to different vaults never wait on each other.
	Vault string
	// ItemID names the task or goal the write targets. It is used for logs only.
	ItemID string
	// Apply performs the write and its post-write side-effects. The vault's
	// consumer calls it with the consumer context passed to Consume — never
	// with the context passed to Enqueue.
	Apply run.Func
	// Retryable decides whether a failed Apply may be attempted again. A nil
	// predicate means never retry, which is the safe default for a caller that
	// has not thought about idempotence.
	Retryable func(error) bool
	// Ready reports whether vault-api is ready to apply the write. When an
	// Apply fails with vault-api's boot gate, the queue polls Ready until it
	// reports true (bounded by writeHoldMax), then re-applies once. A nil value
	// disables the hold, which is the safe default for a caller that has not
	// wired one.
	Ready func(ctx context.Context) (bool, error)
	// Failed runs once, after the last attempt has failed. It is where the
	// caller reports the refusal: a write that is retried must not announce a
	// failure for an attempt a retry superseded, so the per-attempt path stays
	// silent and only this reports. It takes the consumer context so the
	// caller publishes under it instead of inventing a background one.
	Failed func(ctx context.Context, err error)
}

const (
	// writeAttempts is the total number of applies one write gets, the first
	// attempt included.
	writeAttempts = 3
	// writeBackoffBase is multiplied by the attempt number, so the waits are
	// 1 s and 2 s — long enough for a momentarily slow vault-api to recover.
	// A held boot answer waits under writeHoldMax instead and does not spend
	// these attempts.
	writeBackoffBase = time.Second
	// writeHoldInterval is how often a held write polls vault-api's readiness.
	writeHoldInterval = 2 * time.Second
	// writeHoldMax bounds how long one write is held waiting for vault-api's
	// cold start to finish. The duration is unmeasured — vault task
	// 5E7B367C-9BD9-4194-BE04-D34C4ECF4871 asserts ~8 minutes with no logged
	// start→ready read and pins a 12-minute stub window for its verification —
	// so the bound sits above both deliberately. A held write blocks that
	// vault's entire FIFO for its duration, so a shorter bound would fail the
	// very boot it exists to survive.
	writeHoldMax = 15 * time.Minute
)

// IsTransient reports whether a failed apply is worth another attempt: the
// vault was not reached, its answer never arrived, or it answered with its boot
// gate (a 503 {"status":"starting"}) that a later attempt can pass. A refusal
// is not transient — vault-api answered, and repeating the same request cannot
// change its decision — so an HTTP refusal is never retried.
func IsTransient(err error) bool {
	if err == nil {
		return false
	}
	if isStarting(err) {
		return true
	}
	if stderrors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if stderrors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	// The mutations layer flattens some errors into an HTTPError that carries
	// the text alone, so the chain no longer holds the transport error. Both
	// markers below are written by net/http and cannot appear in a vault-api
	// refusal, which is what makes the text check safe rather than a guess.
	text := err.Error()
	return strings.Contains(text, "context deadline exceeded") ||
		strings.Contains(text, "Client.Timeout exceeded")
}

// ErrClosed is returned (wrapped) by Enqueue once Consume has returned.
var ErrClosed = stderrors.New("write queue closed")

// ErrStartingTimeout is returned (wrapped) by a held write when vault-api did
// not report ready before writeHoldMax elapsed. It is distinct from a context
// cancellation: a shutdown must never be reported as a boot timeout.
var ErrStartingTimeout = stderrors.New("vault-api did not become ready")

// isStarting reports whether err is vault-api's boot gate rather than a
// refusal, so a write can be held instead of failed. The gate can arrive on
// either path: the write's own answer carries WriteError.Starting, while the
// read a mutation performs first (find task) carries StatusError.Starting.
func isStarting(err error) bool {
	if vaultapi.IsStarting(err) {
		return true
	}
	var writeErr vaultapi.WriteError
	return stderrors.As(err, &writeErr) && writeErr.Starting
}

//counterfeiter:generate -o ./mocks/queue-queue.go --fake-name Queue . Queue

// Queue is vault-ui's in-tree producer/consumer seam for vault writes.
type Queue interface {
	// Enqueue appends write to its vault's FIFO and returns without waiting
	// for it to be applied. The queue is unbounded: an accepted write is never
	// dropped while Consume runs.
	Enqueue(ctx context.Context, write Write) error
	// Consume applies queued writes until ctx is cancelled: one consumer
	// goroutine per vault with pending writes, each applying its vault's writes
	// one at a time in submission order. It returns nil after ctx is cancelled
	// and every in-flight Apply has returned.
	Consume(ctx context.Context) error
	// Done returns a channel that is closed once the vault has no pending and
	// no in-flight write. For an idle or unknown vault it returns an
	// already-closed channel.
	Done(vault string) <-chan struct{}
}

// closedChan is the already-closed channel Done hands out for a vault that has
// no pending and no in-flight write. It is created once and never closed again.
var closedChan = func() chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}()

// vaultQueue is one vault's pending writes and consumer state.
type vaultQueue struct {
	// pending is the unbounded FIFO of writes not yet applied.
	pending []Write
	// running reports that a consumer goroutine is active for this vault.
	running bool
	// done is created when the vault goes from idle to busy and closed when it
	// becomes idle again.
	done chan struct{}
}

type queue struct {
	mu     sync.Mutex
	vaults map[string]*vaultQueue
	// consumerCtx is the context Consume was called with; nil until it starts.
	consumerCtx context.Context
	closed      bool
	wg          sync.WaitGroup
}

// NewQueue returns an empty Queue. Writes enqueued before Consume starts are
// held and applied once it does.
func NewQueue() Queue {
	return &queue{
		vaults: map[string]*vaultQueue{},
	}
}

// Enqueue appends write to its vault's FIFO and returns without waiting for it
// to be applied. It rejects a write with an empty vault or a nil Apply, and
// once Consume has returned it rejects every write with a wrapped ErrClosed.
func (q *queue) Enqueue(ctx context.Context, write Write) error {
	if write.Vault == "" {
		return errors.Errorf(ctx, "enqueue write: empty vault")
	}
	if write.Apply == nil {
		return errors.Errorf(ctx, "enqueue write for vault %s: nil Apply", write.Vault)
	}

	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return errors.Wrapf(ctx, ErrClosed, "enqueue write for vault %s", write.Vault)
	}
	vault := q.vaultLocked(write.Vault)
	if len(vault.pending) == 0 && !vault.running {
		vault.done = make(chan struct{})
	}
	vault.pending = append(vault.pending, write)
	depth := len(vault.pending)
	consumerCtx := q.consumerCtx
	if consumerCtx != nil && !vault.running {
		vault.running = true
		q.wg.Add(1)
		// Deliberate exception to go-concurrency/no-raw-go-func: consumers are
		// spawned per vault on demand, and none of the run strategies express a
		// spawn that is unbounded and never blocks the caller.
		go q.drain(consumerCtx, write.Vault)
	}
	q.mu.Unlock()

	glog.V(2).Infof("write queue vault=%s item=%s depth=%d", write.Vault, write.ItemID, depth)
	return nil
}

// Consume applies queued writes until ctx is cancelled. It returns nil after
// ctx is cancelled and every in-flight Apply has returned.
func (q *queue) Consume(ctx context.Context) error {
	q.mu.Lock()
	if q.consumerCtx != nil {
		q.mu.Unlock()
		return errors.New(ctx, "write queue already consuming")
	}
	q.consumerCtx = ctx
	for name, vault := range q.vaults {
		if len(vault.pending) > 0 && !vault.running {
			vault.running = true
			q.wg.Add(1)
			go q.drain(ctx, name)
		}
	}
	q.mu.Unlock()

	<-ctx.Done()

	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.wg.Wait()
	return nil
}

// Done returns a channel that is closed once the vault has no pending and no
// in-flight write. For an idle or unknown vault it returns an already-closed
// channel.
func (q *queue) Done(vault string) <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	entry, ok := q.vaults[vault]
	if !ok || entry.done == nil || (len(entry.pending) == 0 && !entry.running) {
		return closedChan
	}
	return entry.done
}

// drain is one vault's consumer. It applies that vault's writes one at a time
// in submission order until the consumer context is cancelled or the FIFO runs
// empty, then releases the vault so a later write can start a fresh consumer.
func (q *queue) drain(ctx context.Context, vault string) {
	defer q.wg.Done()
	for {
		q.mu.Lock()
		entry := q.vaults[vault]
		if entry == nil {
			q.mu.Unlock()
			return
		}
		if ctx.Err() != nil {
			dropped := len(entry.pending)
			entry.pending = nil
			entry.running = false
			close(entry.done)
			q.mu.Unlock()
			if dropped > 0 {
				glog.Warningf(
					"write queue vault=%s dropped %d unapplied writes on shutdown",
					vault,
					dropped,
				)
			}
			return
		}
		if len(entry.pending) == 0 {
			entry.running = false
			close(entry.done)
			q.mu.Unlock()
			return
		}
		write := entry.pending[0]
		entry.pending[0] = Write{}
		entry.pending = entry.pending[1:]
		q.mu.Unlock()

		q.applyOne(ctx, vault, write)
	}
}

// applyOne applies one write. A panic or an error is logged and swallowed: the
// consumer must survive both so the writes behind it still run.
//
// A transient failure is retried writeAttempts times with a growing backoff,
// because the alternative — the behaviour this replaced — was to drop the
// operator's write after a single 5 s overshoot while the request had already
// been answered 202. A refusal is never retried: the answer would be identical.
// The one failure that is neither is vault-api's boot gate: a write that meets
// it waits for vault-api to report ready (bounded by writeHoldMax) instead of
// spending its attempts on a service that cannot answer yet.
func (q *queue) applyOne(ctx context.Context, vault string, write Write) {
	defer func() {
		if recovered := recover(); recovered != nil {
			glog.Errorf("write queue vault=%s item=%s panicked: %v", vault, write.ItemID, recovered)
		}
	}()
	err := write.Apply(ctx)
	if err != nil && isStarting(err) && write.Ready != nil {
		glog.V(2).Infof(
			"write queue vault=%s item=%s waiting for vault-api to become ready",
			vault, write.ItemID,
		)
		if holdErr := holdUntilReady(ctx, write.Ready, writeHoldMax); holdErr != nil {
			err = holdErr
		} else {
			err = write.Apply(ctx)
		}
	}
	for attempt := 1; shouldRetry(write, err, attempt) && ctx.Err() == nil; attempt++ {
		glog.Warningf(
			"write queue vault=%s item=%s retrying (attempt %d of %d): %v",
			vault, write.ItemID, attempt, writeAttempts, err,
		)
		if !sleepCtx(ctx, time.Duration(attempt)*writeBackoffBase) {
			break
		}
		err = write.Apply(ctx)
	}
	if err != nil {
		glog.Warningf("write queue vault=%s item=%s failed: %v", vault, write.ItemID, err)
		if write.Failed != nil {
			write.Failed(ctx, err)
		}
	}
}

// shouldRetry reports whether another attempt is allowed after attempt failed.
func shouldRetry(write Write, err error, attempt int) bool {
	if err == nil || write.Retryable == nil || attempt >= writeAttempts {
		return false
	}
	return write.Retryable(err)
}

// holdUntilReady polls ready until it reports true, returning nil, or until
// max elapses, returning a wrapped ErrStartingTimeout. Each poll sleep is
// clamped to the time left, so a short bound expires promptly instead of
// overshooting by a whole interval. A non-nil error from ready means "not ready
// yet" — vault-api's readiness read may itself fail while it boots — so it is
// ignored and polling continues until the bound; this helper never fails fast
// on a poll error. A cancelled ctx returns the wrapped ctx.Err(), never
// ErrStartingTimeout, so a shutdown is not reported as a boot timeout.
func holdUntilReady(
	ctx context.Context,
	ready func(context.Context) (bool, error),
	max time.Duration,
) error {
	deadline := time.Now().Add(max)
	for {
		select {
		case <-ctx.Done():
			return errors.Wrap(ctx, ctx.Err(), "hold write until vault-api ready")
		default:
		}
		ok, err := ready(ctx)
		if err == nil && ok {
			return nil
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return errors.Wrap(ctx, ErrStartingTimeout, "hold write until vault-api ready")
		}
		wait := writeHoldInterval
		if wait > remaining {
			wait = remaining
		}
		if !sleepCtx(ctx, wait) {
			return errors.Wrap(ctx, ctx.Err(), "hold write until vault-api ready")
		}
	}
}

// sleepCtx waits d and reports false when ctx was cancelled first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// vaultLocked returns the vault's entry, creating it when missing. The caller
// must hold the mutex.
func (q *queue) vaultLocked(vault string) *vaultQueue {
	entry, ok := q.vaults[vault]
	if !ok {
		entry = &vaultQueue{}
		q.vaults[vault] = entry
	}
	return entry
}
