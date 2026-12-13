// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package queue_test

import (
	"context"
	stderrors "errors"
	"sync"
	"time"

	"github.com/bborbe/errors"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/queue"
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

	It("rejects nil", func() {
		Expect(queue.IsTransient(nil)).To(BeFalse())
	})
})
