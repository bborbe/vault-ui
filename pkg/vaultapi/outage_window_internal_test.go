// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"time"

	libtime "github.com/bborbe/time"
	libtimetest "github.com/bborbe/time/test"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Source outage under 30 seconds", func() {
	var (
		ctx    context.Context
		clock  libtime.CurrentDateTime
		source *Source
	)

	advance := func(d time.Duration) {
		clock.SetNow(libtime.DateTime(clock.Now().Time().Add(d)))
	}

	BeforeEach(func() {
		ctx = context.Background()
		clock = libtime.NewCurrentDateTime()
		clock.SetNow(libtimetest.ParseDateTime("2026-12-23T18:21:00Z"))
		source = NewSource(&fakeClient{}, clock)
		Expect(source.Refresh(ctx)).To(Succeed())
	})

	It("never reports unavailable for a failed load that recovers", func() {
		source.client = &failingClient{}
		for range 3 {
			Expect(source.Refresh(ctx)).To(HaveOccurred())
			Expect(source.Unavailable()).To(BeFalse())
			advance(9 * time.Second)
			Expect(source.Unavailable()).To(BeFalse())
		}
		source.client = &fakeClient{}
		Expect(source.Refresh(ctx)).To(Succeed())
		advance(time.Minute)
		Expect(source.Unavailable()).To(BeFalse())
	})

	It("never reports unavailable for a dropped stream that reopens", func() {
		source.setStreamDown(true)
		Expect(source.Unavailable()).To(BeFalse())
		advance(29 * time.Second)
		Expect(source.Unavailable()).To(BeFalse())
		source.setStreamDown(false)
		advance(time.Minute)
		Expect(source.Unavailable()).To(BeFalse())
	})
})

var _ = Describe("Source outage banner levels", func() {
	var (
		ctx    context.Context
		clock  libtime.CurrentDateTime
		source *Source
	)

	advance := func(d time.Duration) {
		clock.SetNow(libtime.DateTime(clock.Now().Time().Add(d)))
	}

	BeforeEach(func() {
		ctx = context.Background()
		clock = libtime.NewCurrentDateTime()
		clock.SetNow(libtimetest.ParseDateTime("2026-12-23T18:21:00Z"))
		source = NewSource(&fakeClient{}, clock)
	})

	It("keeps a failed load out of the red banner for five minutes but degrades it from 10s", func() {
		Expect(source.Refresh(ctx)).To(Succeed())
		source.client = &failingClient{}
		Expect(source.Refresh(ctx)).To(HaveOccurred())
		Expect(source.Unavailable()).To(BeFalse())
		Expect(source.Degraded()).To(BeFalse())

		advance(9 * time.Second)
		Expect(source.Degraded()).To(BeFalse())
		advance(time.Second)
		Expect(source.Degraded()).To(BeTrue())
		Expect(source.Unavailable()).To(BeFalse())

		advance(5 * time.Minute)
		Expect(source.Degraded()).To(BeTrue())
		Expect(source.Unavailable()).To(BeFalse())

		source.client = &fakeClient{}
		Expect(source.Refresh(ctx)).To(Succeed())
		Expect(source.Unavailable()).To(BeFalse())
		Expect(source.Degraded()).To(BeFalse())
	})

	It("reports a dropped stream at 10s amber and at 35s red, clearing on reopen", func() {
		Expect(source.Refresh(ctx)).To(Succeed())
		source.setStreamDown(true)
		Expect(source.Unavailable()).To(BeFalse())
		Expect(source.Degraded()).To(BeFalse())

		advance(9 * time.Second)
		Expect(source.Degraded()).To(BeFalse())
		Expect(source.Unavailable()).To(BeFalse())

		advance(time.Second)
		Expect(source.Degraded()).To(BeTrue())
		Expect(source.Unavailable()).To(BeFalse())

		advance(24 * time.Second)
		Expect(source.Degraded()).To(BeTrue())
		Expect(source.Unavailable()).To(BeFalse())

		advance(time.Second)
		Expect(source.Unavailable()).To(BeTrue())
		Expect(source.Degraded()).To(BeFalse())

		source.setStreamDown(false)
		Expect(source.Unavailable()).To(BeFalse())
		Expect(source.Degraded()).To(BeFalse())
	})

	It("counts a stream drop followed by a failed load as one outage for amber", func() {
		Expect(source.Refresh(ctx)).To(Succeed())
		source.setStreamDown(true)
		advance(6 * time.Second)
		source.client = &failingClient{}
		Expect(source.Refresh(ctx)).To(HaveOccurred())

		advance(3 * time.Second)
		Expect(source.Degraded()).To(BeFalse())
		advance(time.Second)
		Expect(source.Degraded()).To(BeTrue())
		Expect(source.Unavailable()).To(BeFalse())

		// The stream reopens while the load still fails: amber, never red.
		source.setStreamDown(false)
		advance(30 * time.Second)
		Expect(source.Degraded()).To(BeTrue())
		Expect(source.Unavailable()).To(BeFalse())
	})

	It("restarts both windows after a recovery", func() {
		Expect(source.Refresh(ctx)).To(Succeed())
		source.client = &failingClient{}
		Expect(source.Refresh(ctx)).To(HaveOccurred())
		advance(10 * time.Second)
		Expect(source.Degraded()).To(BeTrue())

		source.client = &fakeClient{}
		Expect(source.Refresh(ctx)).To(Succeed())
		Expect(source.Degraded()).To(BeFalse())

		advance(100 * time.Second)
		source.setStreamDown(true)
		advance(9 * time.Second)
		Expect(source.Degraded()).To(BeFalse())
		Expect(source.Unavailable()).To(BeFalse())
		advance(time.Second)
		Expect(source.Degraded()).To(BeTrue())
		Expect(source.Unavailable()).To(BeFalse())
		advance(24 * time.Second)
		Expect(source.Unavailable()).To(BeFalse())
		advance(time.Second)
		Expect(source.Unavailable()).To(BeTrue())
	})

	It("reports a source that never completed a load red at once and not degraded", func() {
		source.client = &failingClient{}
		Expect(source.Refresh(ctx)).To(HaveOccurred())
		Expect(source.Unavailable()).To(BeTrue())
		Expect(source.Degraded()).To(BeFalse())
		advance(time.Minute)
		Expect(source.Unavailable()).To(BeTrue())
		Expect(source.Degraded()).To(BeFalse())
	})

	It("reports a booting vault-api red and starting at once and not degraded", func() {
		Expect(source.Refresh(ctx)).To(Succeed())
		source.client = &startingClient{}
		Expect(source.Refresh(ctx)).To(HaveOccurred())
		Expect(source.Unavailable()).To(BeTrue())
		Expect(source.Starting()).To(BeTrue())
		Expect(source.Degraded()).To(BeFalse())
		advance(time.Minute)
		Expect(source.Unavailable()).To(BeTrue())
		Expect(source.Degraded()).To(BeFalse())
	})

	It("wakes the open boards once per level change and once on recovery", func() {
		Expect(source.Refresh(ctx)).To(Succeed())
		var published []string
		stream := NewEventStream(source, func(name string, _ []byte) {
			published = append(published, name)
		}, Config{})

		source.setStreamDown(true)
		state := stream.announceOutage(outageState{})
		advance(9 * time.Second)
		state = stream.announceOutage(state)
		Expect(published).To(BeEmpty())

		advance(time.Second)
		state = stream.announceOutage(state)
		advance(time.Second)
		state = stream.announceOutage(state)
		Expect(published).To(Equal([]string{"board"}))

		advance(24 * time.Second)
		state = stream.announceOutage(state)
		advance(time.Second)
		state = stream.announceOutage(state)
		advance(time.Second)
		state = stream.announceOutage(state)
		Expect(published).To(Equal([]string{"board", "board"}))

		source.setStreamDown(false)
		state = stream.announceOutage(state)
		stream.announceOutage(state)
		Expect(published).To(Equal([]string{"board", "board", "board"}))
	})

	It("keeps counting an outage while the stream reopens and closes at once", func() {
		Expect(source.Refresh(ctx)).To(Succeed())
		source.setStreamDown(true)
		for range 9 {
			advance(time.Second)
			source.setStreamDown(false)
			source.setStreamDown(true)
		}
		Expect(source.Degraded()).To(BeFalse())
		advance(time.Second)
		Expect(source.Degraded()).To(BeTrue())
		for range 5 {
			advance(5 * time.Second)
			source.setStreamDown(false)
			source.setStreamDown(true)
		}
		Expect(source.Unavailable()).To(BeTrue())
	})

	It("starts a new outage once a reopened stream has held", func() {
		Expect(source.Refresh(ctx)).To(Succeed())
		source.setStreamDown(true)
		advance(29 * time.Second)
		source.setStreamDown(false)
		advance(5 * time.Second)
		source.setStreamDown(true)
		advance(9 * time.Second)
		Expect(source.Degraded()).To(BeFalse())
		Expect(source.Unavailable()).To(BeFalse())
	})
})
