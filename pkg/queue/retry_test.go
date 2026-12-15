// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package queue_test

import (
	"context"
	stderrors "errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bborbe/errors"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/queue"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// attemptCounter records how many times a write's Apply ran and lets each call
// decide its own error, so one spec can express "fails twice, then succeeds".
type attemptCounter struct {
	mu    sync.Mutex
	calls int
}

func (c *attemptCounter) next() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return c.calls
}

func (c *attemptCounter) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

var _ = Describe("Retry", func() {
	// The backoff is 1 s then 2 s, so a spec that lets both waits run takes a
	// little over 3 s. These specs use a short-lived context and a bounded
	// Eventually rather than pinning wall-clock, so a slow machine does not
	// turn a passing retry into a flaky failure.
	const settle = 8 * time.Second

	var (
		ctx    context.Context
		cancel context.CancelFunc
	)

	BeforeEach(func() {
		ctx, cancel = context.WithCancel(context.Background())
	})

	AfterEach(func() {
		cancel()
	})

	It("applies a transient failure again and succeeds on the retry", func() {
		subject := queue.NewQueue()
		go func() { _ = subject.Consume(ctx) }()

		counter := &attemptCounter{}
		Expect(subject.Enqueue(ctx, queue.Write{
			Vault:     "private-personal",
			ItemID:    "retry-succeeds",
			Retryable: queue.IsTransient,
			Apply: func(context.Context) error {
				if counter.next() == 1 {
					return errors.Wrap(context.Background(), context.DeadlineExceeded, "apply")
				}
				return nil
			},
		})).To(Succeed())

		Eventually(counter.count, settle, 50*time.Millisecond).Should(Equal(2))
	})

	It("gives up after the third attempt", func() {
		subject := queue.NewQueue()
		go func() { _ = subject.Consume(ctx) }()

		counter := &attemptCounter{}
		Expect(subject.Enqueue(ctx, queue.Write{
			Vault:     "private-personal",
			ItemID:    "retry-exhausted",
			Retryable: queue.IsTransient,
			Apply: func(context.Context) error {
				_ = counter.next()
				return errors.Wrap(context.Background(), context.DeadlineExceeded, "apply")
			},
		})).To(Succeed())

		Eventually(counter.count, settle, 50*time.Millisecond).Should(Equal(3))
		Consistently(counter.count, 500*time.Millisecond, 50*time.Millisecond).Should(Equal(3))
	})

	It("never retries a refusal", func() {
		subject := queue.NewQueue()
		go func() { _ = subject.Consume(ctx) }()

		counter := &attemptCounter{}
		Expect(subject.Enqueue(ctx, queue.Write{
			Vault:     "private-personal",
			ItemID:    "refused",
			Retryable: queue.IsTransient,
			Apply: func(context.Context) error {
				_ = counter.next()
				return stderrors.New("vault-api write refused: status 409 approval_required")
			},
		})).To(Succeed())

		Eventually(counter.count, settle, 50*time.Millisecond).Should(Equal(1))
		Consistently(counter.count, 500*time.Millisecond, 50*time.Millisecond).Should(Equal(1))
	})

	It("never retries when no predicate is set", func() {
		subject := queue.NewQueue()
		go func() { _ = subject.Consume(ctx) }()

		counter := &attemptCounter{}
		Expect(subject.Enqueue(ctx, queue.Write{
			Vault:  "private-personal",
			ItemID: "no-predicate",
			Apply: func(context.Context) error {
				_ = counter.next()
				return errors.Wrap(context.Background(), context.DeadlineExceeded, "apply")
			},
		})).To(Succeed())

		Eventually(counter.count, settle, 50*time.Millisecond).Should(Equal(1))
		Consistently(counter.count, 500*time.Millisecond, 50*time.Millisecond).Should(Equal(1))
	})
})

var _ = Describe("IsTransient", func() {
	It("accepts a wrapped deadline", func() {
		Expect(queue.IsTransient(
			errors.Wrap(context.Background(), context.DeadlineExceeded, "apply"),
		)).To(BeTrue())
	})

	It("accepts a flattened client timeout, which carries text only", func() {
		Expect(queue.IsTransient(stderrors.New(
			`write task: Patch "http://127.0.0.1:9091/x": context deadline exceeded ` +
				`(Client.Timeout exceeded while awaiting headers)`,
		))).To(BeTrue())
	})

	It("rejects a refusal", func() {
		Expect(queue.IsTransient(stderrors.New(
			`vault-api write refused: status 409 {"error":"approval_required"}`,
		))).To(BeFalse())
	})

	It("accepts the boot gate", func() {
		Expect(queue.IsTransient(
			vaultapi.WriteError{Code: 503, Starting: true},
		)).To(BeTrue())
	})

	It("accepts the boot gate on the read path, wrapped", func() {
		Expect(queue.IsTransient(
			vaultapi.StatusError{Code: 503, Starting: true},
		)).To(BeTrue())
		Expect(queue.IsTransient(
			errors.Wrapf(
				context.Background(),
				vaultapi.StatusError{Code: 503, Starting: true},
				"find task",
			),
		)).To(BeTrue())
	})

	It("rejects a read-path 503 that is not the boot gate", func() {
		Expect(queue.IsTransient(vaultapi.StatusError{Code: 503})).To(BeFalse())
	})

	It("rejects a 503 that is not the boot gate", func() {
		Expect(queue.IsTransient(vaultapi.WriteError{Code: 503})).To(BeFalse())
	})

	It("rejects a 409 refusal carrying a body", func() {
		Expect(queue.IsTransient(
			vaultapi.WriteError{Code: 409, Body: "approval_required"},
		)).To(BeFalse())
	})

	It("rejects nil", func() {
		Expect(queue.IsTransient(nil)).To(BeFalse())
	})
})

var _ = Describe("Starting hold", func() {
	const settle = 15 * time.Second

	var (
		ctx    context.Context
		cancel context.CancelFunc
	)

	BeforeEach(func() {
		ctx, cancel = context.WithCancel(context.Background())
		DeferCleanup(cancel)
	})

	It("holds a booting write until Ready reports ready, then applies it", func() {
		subject := queue.NewQueue()
		go func() { _ = subject.Consume(ctx) }()

		applies := &attemptCounter{}
		readyCalls := &attemptCounter{}
		var failed atomic.Int32
		Expect(subject.Enqueue(ctx, queue.Write{
			Vault:     "alpha",
			ItemID:    "held",
			Retryable: queue.IsTransient,
			Ready: func(context.Context) (bool, error) {
				return readyCalls.next() > 1, nil
			},
			Apply: func(context.Context) error {
				if applies.next() <= 2 {
					return vaultapi.WriteError{Code: 503, Starting: true}
				}
				return nil
			},
			Failed: func(context.Context, error) { failed.Add(1) },
		})).To(Succeed())

		Eventually(applies.count, settle, 50*time.Millisecond).Should(Equal(3))
		Consistently(failed.Load, 300*time.Millisecond, 50*time.Millisecond).Should(BeZero())
		Expect(readyCalls.count()).To(BeNumerically(">=", 2))
	})

	It("holds a wrapped read-path boot answer until Ready reports ready", func() {
		subject := queue.NewQueue()
		go func() { _ = subject.Consume(ctx) }()

		applies := &attemptCounter{}
		readyCalls := &attemptCounter{}
		var failed atomic.Int32
		Expect(subject.Enqueue(ctx, queue.Write{
			Vault:     "alpha",
			ItemID:    "held-read-path",
			Retryable: queue.IsTransient,
			Ready: func(context.Context) (bool, error) {
				return readyCalls.next() > 1, nil
			},
			Apply: func(ctx context.Context) error {
				if applies.next() == 1 {
					return errors.Wrapf(
						ctx,
						vaultapi.StatusError{Code: 503, Starting: true},
						"apply task write: find task",
					)
				}
				return nil
			},
			Failed: func(context.Context, error) { failed.Add(1) },
		})).To(Succeed())

		Eventually(applies.count, settle, 50*time.Millisecond).Should(Equal(2))
		Consistently(failed.Load, 300*time.Millisecond, 50*time.Millisecond).Should(BeZero())
		Expect(readyCalls.count()).To(BeNumerically(">=", 2))
	})

	It("does not hold without a Ready hook and exhausts the three attempts", func() {
		subject := queue.NewQueue()
		go func() { _ = subject.Consume(ctx) }()

		applies := &attemptCounter{}
		var failed atomic.Int32
		Expect(subject.Enqueue(ctx, queue.Write{
			Vault:     "alpha",
			ItemID:    "no-ready",
			Retryable: queue.IsTransient,
			Apply: func(context.Context) error {
				_ = applies.next()
				return vaultapi.WriteError{Code: 503, Starting: true}
			},
			Failed: func(context.Context, error) { failed.Add(1) },
		})).To(Succeed())

		Eventually(applies.count, settle, 50*time.Millisecond).Should(Equal(3))
		Consistently(applies.count, 500*time.Millisecond, 50*time.Millisecond).Should(Equal(3))
		Expect(failed.Load()).To(Equal(int32(1)))
	})

	It("never calls Ready for an ordinary refusal", func() {
		subject := queue.NewQueue()
		go func() { _ = subject.Consume(ctx) }()

		readyCalls := &attemptCounter{}
		var failed atomic.Int32
		Expect(subject.Enqueue(ctx, queue.Write{
			Vault:     "alpha",
			ItemID:    "refused",
			Retryable: queue.IsTransient,
			Ready: func(context.Context) (bool, error) {
				readyCalls.next()
				return true, nil
			},
			Apply: func(context.Context) error {
				return vaultapi.WriteError{Code: 409}
			},
			Failed: func(context.Context, error) { failed.Add(1) },
		})).To(Succeed())

		Eventually(failed.Load, settle, 50*time.Millisecond).Should(Equal(int32(1)))
		Consistently(failed.Load, 300*time.Millisecond, 50*time.Millisecond).Should(Equal(int32(1)))
		Expect(readyCalls.count()).To(Equal(0))
	})

	It("reports a boot timeout through Failed once", func() {
		subject := queue.NewQueue()
		go func() { _ = subject.Consume(ctx) }()

		var failed atomic.Int32
		Expect(subject.Enqueue(ctx, queue.Write{
			Vault:     "alpha",
			ItemID:    "timeout",
			Retryable: queue.IsTransient,
			Apply: func(ctx context.Context) error {
				return errors.Wrap(ctx, queue.ErrStartingTimeout, "apply task write")
			},
			Failed: func(context.Context, error) { failed.Add(1) },
		})).To(Succeed())

		Eventually(failed.Load, settle, 50*time.Millisecond).Should(Equal(int32(1)))
		Consistently(failed.Load, 500*time.Millisecond, 50*time.Millisecond).Should(Equal(int32(1)))
	})
})
