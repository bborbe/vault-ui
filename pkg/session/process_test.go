// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package session_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/session"
)

// Real observed `ps` rows (truncated for brevity, flag order preserved): a
// headless launch (--session-id), an interactive resume (--resume <uuid>), a
// resume by name (no uuid), and a bare session (no session flag at all).
const psHeadless = "64387 claude --settings {\"theme\":\"custom:work-green\"} --model x --print " +
	"-n BRO-21903 Check Builds -p /vault-cli:work-on-task " +
	"\"/path/BRO-21903 Check Builds.md\" --non-interactive --output-format json " +
	"--session-id 0bc9bb57-7034-49b5-b73c-70fe0682e953\n"

const psResume = "40794 claude --settings {\"theme\":\"custom:private-blue\"} --model x " +
	"--add-dir /tmp --resume cbe578a1-3338-4c7c-8fb6-f07cb34eda8d\n"

const psResumeByName = "76493 claude --settings {\"theme\":\"custom:private-blue\"} --model x " +
	"--add-dir /tmp --resume boss\n"

const psNoFlag = "18880 claude --settings {\"theme\":\"custom:private-blue\"} --model x --add-dir /tmp\n"

// A `cc-*` launcher row captured live: `-n <name>` is the LAST argument, after
// `--resume <uuid>` — the shape whose name previously never matched because no
// flag followed it.
const psLauncherNameLast = "claude --settings {\"theme\":\"custom:work-green\"} --model x --add-dir /tmp " +
	"--resume ebd4c030-c912-47ef-96f2-5bd4da80d206 -n Check Failed Builds Watcher\n"

var _ = Describe("Process parsing", func() {
	Describe("ParseLiveProcesses", func() {
		It("maps session id to pid for claude matches", func() {
			ps := " 12345 claude --settings {} --model claude-opus-5[1m] --resume " +
				"7cbde4f8-239c-4f3d-92d7-1e550b0afa88 /vault-cli:work-on-task foo\n" +
				" 67890 claude --settings {} --model deepseek-v4-flash-max[1m] --resume " +
				"c20647e6-ef96-47b8-866b-220f8dca685d\n" +
				" 23478 bash cc-personal --resume a55b44d0-cc04-4740-a5d9-df0a3e462cf4\n" +
				" 28430 claude --settings {} --print -p 'no resume here'\n"

			Expect(session.ParseLiveProcesses(ps)).To(Equal(map[string]int{
				"7cbde4f8-239c-4f3d-92d7-1e550b0afa88": 12345,
				"c20647e6-ef96-47b8-866b-220f8dca685d": 67890,
			}))
		})

		It("finds a headless --session-id row", func() {
			Expect(session.ParseLiveProcesses(psHeadless + psResume)).To(Equal(map[string]int{
				"0bc9bb57-7034-49b5-b73c-70fe0682e953": 64387,
				"cbe578a1-3338-4c7c-8fb6-f07cb34eda8d": 40794,
			}))
		})

		It("skips a non-numeric pid prefix instead of failing", func() {
			ps := "claude --settings {} --model claude-opus-5[1m] --resume " +
				"7cbde4f8-239c-4f3d-92d7-1e550b0afa88\n"

			Expect(session.ParseLiveProcesses(ps)).To(BeEmpty())
		})
	})

	Describe("ParseLaunchProcesses and ParseLaunchNames", func() {
		It("counts only --session-id rows as launches", func() {
			ps := " 43177 bash cc-personal --resume 78912169-01b2-4601-a45d-c9ae0d258efb\n" +
				" 43205 claude --settings {} --print -n Some Task -p /vault-cli:work-on-task " +
				"--session-id a978980b-d1f7-4d1d-a970-1f9118916374\n"

			Expect(session.ParseLaunchProcesses(ps)).To(Equal(map[string]int{
				"a978980b-d1f7-4d1d-a970-1f9118916374": 43205,
			}))
			Expect(session.ParseLaunchNames(ps)).To(Equal(map[string]string{
				"Some Task": "a978980b-d1f7-4d1d-a970-1f9118916374",
			}))
		})
	})

	Describe("NewPSScanner", func() {
		It("runs ps and returns its output", func() {
			output, err := session.NewPSScanner("-axww", "-o", "args=")(context.Background())

			Expect(err).NotTo(HaveOccurred())
			Expect(output).NotTo(BeEmpty())
		})

		It("wraps a ps failure as an error", func() {
			_, err := session.NewPSScanner("--definitely-not-a-ps-flag")(context.Background())

			Expect(err).To(HaveOccurred())
		})
	})
})
