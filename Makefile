# Development targets

include tools.env

# github.com/bborbe/vault-markdown is public and fetches anonymously, but
# proxy.golang.org and sum.golang.org still serve cached "not found" results
# for it from when the repo was private. Fetch this one path straight from
# GitHub and skip the checksum database for it, so every `go` target here works
# on a clean machine. Remove once
# `curl -sI https://proxy.golang.org/github.com/bborbe/vault-markdown/@v/v0.1.0.info`
# returns 200.
export GOPRIVATE ?= github.com/bborbe/vault-markdown

FRONTEND_DIR ?= frontend

# VERSION is what `vault-ui --version` reports. Only a clean checkout sitting
# exactly on a tag counts as a release build: `--exact-match` returns nothing on
# a commit past the tag, and the clean check rules out a dirty tree, so every
# working-tree build reports "devel". An unstamped `git archive` extraction has
# no .git and falls back to devel too, which is why the documented upgrade flow
# passes the tag explicitly. An explicit `VERSION=` on the make command line (or
# in the environment) overrides the derivation on purpose, so the archive flow
# can pass a known tag.
VERSION ?= $(shell \
	tag=$$(git describe --tags --exact-match 2>/dev/null); \
	if [ -n "$$tag" ] && [ -z "$$(git status --porcelain)" ]; then echo "$$tag"; else echo devel; fi)

.PHONY: frontend
frontend:
	cd $(FRONTEND_DIR) && npm ci && npm run build

# types first: tsc imports ./types, which tygo generates.
.PHONY: types
types:
	go run github.com/gzuidhof/tygo@$(TYGO_VERSION) generate

# assets.go embeds frontend/dist without `all:`, so the Go toolchain refuses to
# compile a checkout with no frontend build. Every Go target that compiles the
# module therefore depends on this: it builds the frontend only when
# frontend/dist/index.html is absent, so the fast path stays fast.
.PHONY: dist
dist:
	@test -f $(FRONTEND_DIR)/dist/index.html || $(MAKE) frontend

.PHONY: test-frontend
test-frontend:
	cd $(FRONTEND_DIR) && npm ci && npm test

# The fleet's Go scanners do not see the npm dependency tree, so it gets its own
# gate. Fails on a high or critical advisory.
.PHONY: check-frontend
check-frontend:
	cd $(FRONTEND_DIR) && npm ci && npm audit --audit-level=high

.PHONY: build
build: types frontend
	mkdir -p $(HOME)/Documents/workspaces/go/bin
	go build -buildvcs=false -ldflags "-X main.version=$(VERSION)" -o $(HOME)/Documents/workspaces/go/bin/vault-ui .

.PHONY: format
format:
	go fmt ./...

.PHONY: vet
vet: dist
	go vet ./...

.PHONY: test
test: dist
	go test -race ./...

.PHONY: precommit
precommit: format vet test test-frontend

.PHONY: run
run: build
	VAULT_UI_LISTEN=127.0.0.1:8000 $(HOME)/Documents/workspaces/go/bin/vault-ui

# The release runs on this Mac, not in CI: the Darwin binary is signed with the
# login-keychain identity before GoReleaser archives it, and this repo is public,
# so the signing key is never a GitHub secret. `release` attaches the signed
# assets to the Release the watcher already published and pushes the cask to
# bborbe/homebrew-tap; `release-check` builds and signs every target without
# publishing, and refuses before any build when the identity is absent.
.PHONY: release
release:
	./scripts/release.sh

.PHONY: release-check
release-check:
	./scripts/release.sh --snapshot

PLAYWRIGHT_GO_MODULE  := github.com/mxschmitt/playwright-go
PLAYWRIGHT_GO_VERSION := v0.6201.1

# The board scenarios, in a real browser. Deliberately NOT part of precommit.
# The suite binds its own API and admin ports (VAULT_UI_LISTEN and
# VAULT_UI_ADMIN_LISTEN), so it runs alongside the live board and never stops it.
.PHONY: e2e
# frontend first: the suite drives the binary, which serves the embedded
# frontend/dist, so a stale build would test the previous bundle.
e2e: frontend
	go run $(PLAYWRIGHT_GO_MODULE)/cmd/playwright@$(PLAYWRIGHT_GO_VERSION) install chromium
	go test -mod=mod -tags e2e -count=1 -timeout 15m ./e2e/
