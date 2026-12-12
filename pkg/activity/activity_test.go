// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package activity_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/activity"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

const sessionID = "e0930886-0843-4ca9-adfa-58819443c032"

// baseTime is the fixed clock the activity tests run against; every modified
// date is derived from it, so the suite has no wall-clock dependency.
var baseTime = time.Date(2026, time.October, 4, 12, 0, 0, 0, time.UTC)

var _ = Describe("Activity", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	Describe("ComputeActivityDate", func() {
		It("returns the file mtime when no transcript signal is available", func() {
			modified := libtime.DateTime(baseTime.Add(-30 * time.Minute)).UTC()

			result := activity.ComputeActivityDate(ctx, modified.Ptr(), sessionID)

			Expect(result).NotTo(BeNil())
			Expect(result.Equal(modified)).To(BeTrue())
		})

		It("returns nil when neither signal is present", func() {
			Expect(activity.ComputeActivityDate(ctx, nil, "")).To(BeNil())
		})

		It("accepts a non-UTC modified date and normalises it to UTC", func() {
			modified := libtime.DateTime(baseTime.In(time.FixedZone("UTC+2", 2*60*60)))

			result := activity.ComputeActivityDate(ctx, modified.Ptr(), "")

			Expect(result).NotTo(BeNil())
			Expect(result.Time().Location()).To(Equal(time.UTC))
			Expect(result.Equal(modified)).To(BeTrue())
		})
	})

	Describe("ComputeActivityDateWith", func() {
		probeReturning := func(value *libtime.DateTime) activity.TranscriptMtimeGetter {
			return func(_ context.Context, _ string) *libtime.DateTime { return value }
		}

		It("uses the injected probe", func() {
			probed := libtime.DateTime(baseTime.Add(-time.Minute)).UTC()
			modified := libtime.DateTime(baseTime.Add(-2 * time.Hour)).UTC()

			result := activity.ComputeActivityDateWith(
				ctx, probeReturning(probed.Ptr()), modified.Ptr(), sessionID,
			)

			Expect(result).NotTo(BeNil())
			Expect(result.Equal(probed)).To(BeTrue())
		})

		It("returns the newer of the task mtime and the probed mtime", func() {
			probed := libtime.DateTime(baseTime.Add(-2 * time.Hour)).UTC()
			modified := libtime.DateTime(baseTime.Add(-time.Minute)).UTC()

			result := activity.ComputeActivityDateWith(
				ctx, probeReturning(probed.Ptr()), modified.Ptr(), sessionID,
			)

			Expect(result).NotTo(BeNil())
			Expect(result.Equal(modified)).To(BeTrue())
		})

		It("treats a nil probe as no transcript signal", func() {
			modified := libtime.DateTime(baseTime.Add(-4 * time.Hour)).UTC()

			result := activity.ComputeActivityDateWith(
				ctx, nil, modified.Ptr(), sessionID,
			)

			Expect(result).NotTo(BeNil())
			Expect(result.Equal(modified)).To(BeTrue())
		})

		It("returns nil when a nil probe and no file mtime leave no signal", func() {
			Expect(activity.ComputeActivityDateWith(ctx, nil, nil, sessionID)).To(BeNil())
		})
	})

	Describe("NewWrapperBatchProbe", func() {
		// batchFor serves one canned response and returns a batch probe wired to
		// it. The counter proves an empty id list never reaches the wrapper and
		// that many ids cost one request.
		batchFor := func(
			status int,
			body string,
		) (activity.BatchGetter, *int) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests++
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(body))
			}))
			DeferCleanup(server.Close)
			return activity.NewWrapperBatchProbe(
				wrapperapi.NewClient(server.URL, server.Client()),
			), &requests
		}

		It("returns the instant carried by last_activity", func() {
			batch, _ := batchFor(http.StatusOK, `{"activities":[{
				"session_id": "`+sessionID+`",
				"last_activity": "2026-12-12T20:40:23Z"
			}]}`)

			values := batch(ctx, []string{sessionID})

			Expect(values).To(HaveKey(sessionID))
			expected, err := time.Parse(time.RFC3339, "2026-12-12T20:40:23Z")
			Expect(err).NotTo(HaveOccurred())
			Expect(values[sessionID].Equal(libtime.DateTime(expected).UTC())).To(BeTrue())
		})

		It("answers many ids in one request", func() {
			batch, requests := batchFor(http.StatusOK, `{"activities":[
				{"session_id":"a","last_activity":"2026-12-12T20:40:23Z"},
				{"session_id":"b","last_activity":"2026-12-12T20:35:42Z"}
			]}`)

			values := batch(ctx, []string{"a", "b"})

			Expect(values).To(HaveLen(2))
			Expect(*requests).To(Equal(1))
		})

		It("omits a null last_activity", func() {
			batch, _ := batchFor(http.StatusOK, `{"activities":[
				{"session_id":"a","last_activity":null}
			]}`)

			Expect(batch(ctx, []string{"a"})).NotTo(HaveKey("a"))
		})

		It("omits an unparseable last_activity", func() {
			batch, _ := batchFor(http.StatusOK, `{"activities":[
				{"session_id":"a","last_activity":"not-a-timestamp"}
			]}`)

			Expect(batch(ctx, []string{"a"})).NotTo(HaveKey("a"))
		})

		It("returns nothing when the wrapper fails, so the board keeps rendering", func() {
			batch, _ := batchFor(http.StatusInternalServerError, `{"error":{"code":"Internal"}}`)

			Expect(batch(ctx, []string{"a", "b"})).To(BeEmpty())
		})

		It("makes no request for an empty id list", func() {
			batch, requests := batchFor(http.StatusOK, `{}`)

			Expect(batch(ctx, nil)).To(BeEmpty())
			Expect(*requests).To(Equal(0))
		})
	})

	Describe("LazyGetter", func() {
		It("asks for exactly the one id it was given", func() {
			var asked []string
			getter := activity.LazyGetter(
				func(_ context.Context, ids []string) map[string]*libtime.DateTime {
					asked = ids
					return map[string]*libtime.DateTime{}
				},
			)

			Expect(getter(ctx, "a")).To(BeNil())
			Expect(asked).To(Equal([]string{"a"}))
		})

		It("returns nil for an empty session id without asking", func() {
			called := false
			getter := activity.LazyGetter(
				func(_ context.Context, _ []string) map[string]*libtime.DateTime {
					called = true
					return nil
				},
			)

			Expect(getter(ctx, "")).To(BeNil())
			Expect(called).To(BeFalse())
		})
	})
})
