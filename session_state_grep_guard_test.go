// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
)

// This file is the precommit guard for the removed session-state surfaces. It
// fails the build when any removed session-state logic or removed path returns
// to the tree. The guard walks the working tree itself and never shells out to
// git, so it works when dark-factory's hideGit masks .git.
//
// Keep every pattern literal and removed path in this file: the scan excludes
// only this file, and it scans *_test.go files too.
const (
	ssgGuardFile = "session_state_grep_guard_test.go"
	ssgPattern   = `ClassifySessionState|ClassifyParams|session-heartbeat|` +
		`/api/1\.0/stop|StartSession\(|/take-over|takeOverSession|stopSession|` +
		`runSession|cleanup\.NewSweep|sessionsnapshot\.NewSnapshot|` +
		`NewWrapperLiveIDs|sessionstate\.NewState`
)

var ssgRemovedPaths = []string{
	"pkg/session/classify.go",
	"pkg/session/evidence.go",
	"pkg/session/live.go",
	"pkg/sessionsnapshot",
	"pkg/cleanup",
	"pkg/heartbeat",
	"pkg/sessionstate",
	"pkg/stop",
	"pkg/terminate",
	"pkg/handler/api_stop.go",
}

var ssgPatternRe = regexp.MustCompile(ssgPattern)

// ssgExcluded reports whether the repo-relative path is skipped by the scan:
// dependency and build-output trees, plus the guard file itself.
func ssgExcluded(rel string) bool {
	rel = filepath.ToSlash(rel)
	if filepath.Base(rel) == ssgGuardFile {
		return true
	}
	if rel == "frontend/dist" || strings.HasPrefix(rel, "frontend/dist/") {
		return true
	}
	for _, segment := range strings.Split(rel, "/") {
		if segment == "vendor" || segment == "node_modules" {
			return true
		}
	}
	return false
}

func ssgLineOf(content string, offset int) int {
	return strings.Count(content[:offset], "\n") + 1
}

// ssgScan walks root and returns one violation string per removed-surface
// match and per removed path that still exists. Matches are formatted
// "path:line: text"; existing removed paths are formatted "path: removed path
// still exists".
func ssgScan(root string) ([]string, error) {
	violations := make([]string, 0)
	for _, rel := range ssgRemovedPaths {
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if err == nil {
			violations = append(violations, fmt.Sprintf("%s: removed path still exists", rel))
			continue
		}
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("stat %s: %w", rel, err)
		}
	}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if rel != "." && ssgExcluded(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || ssgExcluded(rel) {
			return nil
		}
		switch strings.ToLower(filepath.Ext(rel)) {
		case ".go", ".ts", ".tsx":
		default:
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := string(raw)
		for _, loc := range ssgPatternRe.FindAllStringIndex(content, -1) {
			line := ssgLineOf(content, loc[0])
			violations = append(violations, fmt.Sprintf("%s:%d: %s",
				rel, line, strings.TrimSpace(ssgPatternRe.FindString(content[loc[0]:loc[1]]))))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return violations, nil
}

func ssgWrite(root, rel, content string) {
	path := filepath.Join(root, filepath.FromSlash(rel))
	gomega.Expect(os.MkdirAll(filepath.Dir(path), 0o755)).To(gomega.Succeed())
	gomega.Expect(os.WriteFile(path, []byte(content), 0o644)).To(gomega.Succeed())
}

func ssgTempDir() string {
	return ginkgo.GinkgoT().TempDir()
}

var _ = ginkgo.Describe("session-state grep guard", func() {
	ginkgo.It("passes on the clean tree", func() {
		root, err := os.Getwd()
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		violations, err := ssgScan(root)
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		gomega.Expect(violations).To(gomega.BeEmpty(), strings.Join(violations, "\n"))
	})

	ginkgo.DescribeTable("fails on a planted pattern match",
		func(literal string) {
			root := ssgTempDir()
			ssgWrite(root, "planted.go", "var x = \""+literal+"\"\n")
			violations, err := ssgScan(root)
			gomega.Expect(err).NotTo(gomega.HaveOccurred())
			gomega.Expect(violations).To(gomega.ContainElement(
				gomega.ContainSubstring("planted.go:1:")))
		},
		ginkgo.Entry("ClassifySessionState", "ClassifySessionState"),
		ginkgo.Entry("ClassifyParams", "ClassifyParams"),
		ginkgo.Entry("session-heartbeat", "session-heartbeat"),
		ginkgo.Entry("/api/1.0/stop", "/api/1.0/stop"),
		ginkgo.Entry("StartSession(", "StartSession("),
		ginkgo.Entry("/take-over", "/take-over"),
		ginkgo.Entry("takeOverSession", "takeOverSession"),
		ginkgo.Entry("stopSession", "stopSession"),
		ginkgo.Entry("runSession", "runSession"),
		ginkgo.Entry("cleanup.NewSweep", "cleanup.NewSweep"),
		ginkgo.Entry("sessionsnapshot.NewSnapshot", "sessionsnapshot.NewSnapshot"),
		ginkgo.Entry("NewWrapperLiveIDs", "NewWrapperLiveIDs"),
		ginkgo.Entry("sessionstate.NewState", "sessionstate.NewState"),
	)

	ginkgo.DescribeTable("fails when a removed path exists",
		func(rel string, isDir bool) {
			root := ssgTempDir()
			if isDir {
				gomega.Expect(os.MkdirAll(
					filepath.Join(root, filepath.FromSlash(rel)), 0o755)).To(gomega.Succeed())
			} else {
				ssgWrite(root, rel, "package pkg\n")
			}
			violations, err := ssgScan(root)
			gomega.Expect(err).NotTo(gomega.HaveOccurred())
			gomega.Expect(violations).To(gomega.ContainElement(
				gomega.ContainSubstring(rel)))
		},
		ginkgo.Entry("pkg/session/classify.go", "pkg/session/classify.go", false),
		ginkgo.Entry("pkg/session/evidence.go", "pkg/session/evidence.go", false),
		ginkgo.Entry("pkg/session/live.go", "pkg/session/live.go", false),
		ginkgo.Entry("pkg/sessionsnapshot", "pkg/sessionsnapshot", true),
		ginkgo.Entry("pkg/cleanup", "pkg/cleanup", true),
		ginkgo.Entry("pkg/heartbeat", "pkg/heartbeat", true),
		ginkgo.Entry("pkg/sessionstate", "pkg/sessionstate", true),
		ginkgo.Entry("pkg/stop", "pkg/stop", true),
		ginkgo.Entry("pkg/terminate", "pkg/terminate", true),
		ginkgo.Entry("pkg/handler/api_stop.go", "pkg/handler/api_stop.go", false),
	)

	ginkgo.DescribeTable("scans every source extension",
		func(rel string) {
			root := ssgTempDir()
			ssgWrite(root, rel, "var x = \"ClassifySessionState\"\n")
			violations, err := ssgScan(root)
			gomega.Expect(err).NotTo(gomega.HaveOccurred())
			gomega.Expect(violations).To(gomega.ContainElement(
				gomega.ContainSubstring(rel + ":1:")))
		},
		ginkgo.Entry(".go", "planted.go"),
		ginkgo.Entry(".ts", "planted.ts"),
		ginkgo.Entry(".tsx", "planted.tsx"),
	)

	ginkgo.DescribeTable("ignores excluded prefixes",
		func(rel string) {
			root := ssgTempDir()
			ssgWrite(root, rel, "var x = \"ClassifySessionState\"\n")
			violations, err := ssgScan(root)
			gomega.Expect(err).NotTo(gomega.HaveOccurred())
			gomega.Expect(violations).To(gomega.BeEmpty(), strings.Join(violations, "\n"))
		},
		ginkgo.Entry("vendor/", "vendor/lib/x.go"),
		ginkgo.Entry("node_modules/", "node_modules/pkg/x.ts"),
		ginkgo.Entry("frontend/dist/", "frontend/dist/x.tsx"),
	)
})
