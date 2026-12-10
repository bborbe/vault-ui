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

			result := activity.ComputeActivityDate(ctx, modified.Ptr(), sessionID, "", "")

			Expect(result).NotTo(BeNil())
			Expect(result.Equal(modified)).To(BeTrue())
		})

		It("returns nil when neither signal is present", func() {
			Expect(activity.ComputeActivityDate(ctx, nil, "", "", "")).To(BeNil())
		})

		It("accepts a non-UTC modified date and normalises it to UTC", func() {
			modified := libtime.DateTime(baseTime.In(time.FixedZone("UTC+2", 2*60*60)))

			result := activity.ComputeActivityDate(ctx, modified.Ptr(), "", "", "")

			Expect(result).NotTo(BeNil())
			Expect(result.Time().Location()).To(Equal(time.UTC))
			Expect(result.Equal(modified)).To(BeTrue())
		})
	})

	Describe("ComputeActivityDateWith", func() {
		probeReturning := func(value *libtime.DateTime) activity.TranscriptMtimeGetter {
			return func(_ context.Context, _, _, _ string) *libtime.DateTime { return value }
		}

		It("uses the injected probe", func() {
			probed := libtime.DateTime(baseTime.Add(-time.Minute)).UTC()
			modified := libtime.DateTime(baseTime.Add(-2 * time.Hour)).UTC()

			result := activity.ComputeActivityDateWith(
				ctx, probeReturning(probed.Ptr()), modified.Ptr(), sessionID, "", "",
			)

			Expect(result).NotTo(BeNil())
			Expect(result.Equal(probed)).To(BeTrue())
		})

		It("returns the newer of the task mtime and the probed mtime", func() {
			probed := libtime.DateTime(baseTime.Add(-2 * time.Hour)).UTC()
			modified := libtime.DateTime(baseTime.Add(-time.Minute)).UTC()

			result := activity.ComputeActivityDateWith(
				ctx, probeReturning(probed.Ptr()), modified.Ptr(), sessionID, "", "",
			)

			Expect(result).NotTo(BeNil())
			Expect(result.Equal(modified)).To(BeTrue())
		})

		It("treats a nil probe as no transcript signal", func() {
			modified := libtime.DateTime(baseTime.Add(-4 * time.Hour)).UTC()

			result := activity.ComputeActivityDateWith(
				ctx, nil, modified.Ptr(), sessionID, "", "",
			)

			Expect(result).NotTo(BeNil())
			Expect(result.Equal(modified)).To(BeTrue())
		})

		It("returns nil when a nil probe and no file mtime leave no signal", func() {
			Expect(activity.ComputeActivityDateWith(ctx, nil, nil, sessionID, "", "")).To(BeNil())
		})
	})

	Describe("NewWrapperProbe", func() {
		// probeFor serves one canned response and returns a probe wired to it.
		// The request counter lets a spec prove that an empty session id never
		// reaches the wrapper.
		probeFor := func(
			status int,
			body string,
		) (activity.TranscriptMtimeGetter, *int) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests++
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(body))
			}))
			DeferCleanup(server.Close)
			return activity.NewWrapperProbe(wrapperapi.NewClient(server.URL, server.Client())), &requests
		}

		It("returns the instant carried by transcript_mtime", func() {
			probe, _ := probeFor(http.StatusOK, `{
				"session_id": "`+sessionID+`",
				"transcript_mtime": "2026-12-09T23:31:05+01:00",
				"registry_location": null,
				"last_activity": null
			}`)

			result := probe(ctx, sessionID, "", "")

			Expect(result).NotTo(BeNil())
			expected, err := time.Parse(time.RFC3339, "2026-12-09T23:31:05+01:00")
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Equal(libtime.DateTime(expected).UTC())).To(BeTrue())
		})

		It("returns nil for a null transcript_mtime", func() {
			probe, _ := probeFor(http.StatusOK, `{
				"session_id": "`+sessionID+`",
				"transcript_mtime": null,
				"registry_location": null,
				"last_activity": null
			}`)

			Expect(probe(ctx, sessionID, "", "")).To(BeNil())
		})

		It("returns nil for an unknown session without treating it as a failure", func() {
			probe, _ := probeFor(http.StatusNotFound,
				`{"error":{"code":"Not Found","message":"session \"x\" not found"}}`)

			Expect(probe(ctx, sessionID, "", "")).To(BeNil())
		})

		It("returns nil for an unparseable transcript_mtime", func() {
			probe, _ := probeFor(http.StatusOK, `{
				"session_id": "`+sessionID+`",
				"transcript_mtime": "not-a-timestamp",
				"registry_location": null,
				"last_activity": null
			}`)

			Expect(probe(ctx, sessionID, "", "")).To(BeNil())
		})

		It("returns nil when the wrapper fails, so the board keeps rendering", func() {
			probe, _ := probeFor(http.StatusInternalServerError, `{"error":{"code":"Internal"}}`)

			Expect(probe(ctx, sessionID, "", "")).To(BeNil())
		})

		It("makes no request for an empty session id", func() {
			probe, requests := probeFor(http.StatusOK, `{}`)

			Expect(probe(ctx, "", "", "")).To(BeNil())
			Expect(*requests).To(Equal(0))
		})
	})
})
