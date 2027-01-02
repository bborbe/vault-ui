// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"reflect"
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("pollTaskFields", func() {
	It("names exactly the expected 28 fields, comma-joined with no spaces", func() {
		expected := []string{
			"id", "title", "path", "status", "phase", "assignee", "goals", "flag",
			"vault", "updated_at", "blocked_by", "claude_session_id", "claude_session_host", "due_date",
			"planned_date", "defer_date", "completed_date", "priority", "jira",
			"mode", "role", "open_questions", "stopped", "stop_date",
			"flag_set_by", "flag_set_at", "running", "running_set",
		}
		Expect(expected).To(HaveLen(28))
		Expect(strings.Contains(pollTaskFields, " ")).To(BeFalse())
		fields := strings.Split(pollTaskFields, ",")
		Expect(fields).To(ConsistOf(expected))
		Expect(fields).NotTo(ContainElement("task_type"))
		Expect(fields).NotTo(ContainElement("stage"))
		Expect(fields).NotTo(ContainElement("cluster"))
	})

	It("equals Task's JSON tag set minus exactly task_type, stage and cluster", func() {
		taskType := reflect.TypeOf(Task{})
		tags := make([]string, 0, taskType.NumField())
		for i := 0; i < taskType.NumField(); i++ {
			tag := taskType.Field(i).Tag.Get("json")
			name, _, _ := strings.Cut(tag, ",")
			if name == "" || name == "-" {
				continue
			}
			tags = append(tags, name)
		}

		excluded := []string{"task_type", "stage", "cluster"}
		included := make([]string, 0, len(tags))
		actualExcluded := make([]string, 0, len(excluded))
		for _, tag := range tags {
			if slices.Contains(excluded, tag) {
				actualExcluded = append(actualExcluded, tag)
				continue
			}
			included = append(included, tag)
		}
		Expect(actualExcluded).To(ConsistOf(excluded))
		Expect(strings.Split(pollTaskFields, ",")).To(ConsistOf(included))
	})
})
