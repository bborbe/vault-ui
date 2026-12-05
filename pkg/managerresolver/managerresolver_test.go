// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package managerresolver_test

import (
	"context"
	"os"
	"path/filepath"

	"github.com/bborbe/vault-cli/mocks"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/managerresolver"
)

// writeResolverScript writes an executable resolver script that always answers
// the given manager name and returns its path.
func writeResolverScript(manager string) string {
	dir := GinkgoT().TempDir()
	path := filepath.Join(dir, "manager-for.sh")
	script := "#!/bin/sh\necho '{\"manager\":\"" + manager + "\"}'\n"
	Expect(os.WriteFile(path, []byte(script), 0o700)).To(Succeed())
	return path
}

// emptyHome points HOME at an empty directory, so the resolver's default
// script lookup finds nothing and its failure is deterministic.
func emptyHome() {
	home := GinkgoT().TempDir()
	original, had := os.LookupEnv("HOME")
	Expect(os.Setenv("HOME", home)).To(Succeed())
	DeferCleanup(func() {
		if had {
			_ = os.Setenv("HOME", original)
		} else {
			_ = os.Unsetenv("HOME")
		}
	})
}

var _ = Describe("Provider.For", func() {
	var ctx context.Context
	var loader *mocks.Loader

	BeforeEach(func() {
		ctx = context.Background()
		loader = &mocks.Loader{}
	})

	It("returns nil when the gate is off", func() {
		loader.RequireManagerOnApproveReturns(false, nil)

		Expect(managerresolver.New(loader).For(ctx)).To(BeNil())
	})

	It("returns a non-nil resolver when the gate is on", func() {
		loader.RequireManagerOnApproveReturns(true, nil)
		loader.ManagerResolverScriptReturns(writeResolverScript("Goal Manager"), nil)

		Expect(managerresolver.New(loader).For(ctx)).NotTo(BeNil())
	})

	It("leaves the gate off when RequireManagerOnApprove errors", func() {
		loader.RequireManagerOnApproveReturns(false, os.ErrPermission)

		Expect(managerresolver.New(loader).For(ctx)).To(BeNil())
	})

	It("falls back to the default script lookup when ManagerResolverScript errors", func() {
		emptyHome()
		loader.RequireManagerOnApproveReturns(true, nil)
		loader.ManagerResolverScriptReturns("", os.ErrPermission)

		resolver := managerresolver.New(loader).For(ctx)
		Expect(resolver).NotTo(BeNil())

		// An empty script path is resolved lazily; with no default script
		// installed the lookup fails, proving the empty path reached the
		// default lookup rather than a configured one.
		_, _, err := resolver.LiveManagerForGoal(ctx, "GoalOne", GinkgoT().TempDir())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("manager resolver script not found"))
	})

	It("passes the configured script path through to the resolver", func() {
		loader.RequireManagerOnApproveReturns(true, nil)
		loader.ManagerResolverScriptReturns(writeResolverScript("Goal Manager"), nil)

		name, found, err := managerresolver.New(loader).
			For(ctx).LiveManagerForGoal(ctx, "GoalOne", GinkgoT().TempDir())

		Expect(err).NotTo(HaveOccurred())
		Expect(found).To(BeTrue())
		Expect(name).To(Equal("Goal Manager"))
	})
})
