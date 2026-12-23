---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-24T00:00:00Z"
---

# Keep the full suite green

<summary>
- The full Go suite passes with the vault-api read doubles.
- The repo's precommit gate (format, vet, test, ownership and session-state guards, frontend checks) passes.
- The structural gate proves no non-test code constructs a vault-cli show operation.
- The browser end-to-end gate is named as the operator's host-side pre-merge step, not run in the container.
- No behaviour regressed on the existing suite.
</summary>

<objective>
Confirm the change is green across the container-executable gates: `make test`, `make precommit`, and the AC1 structural grep. This is the final gate before the operator runs the host-side `make e2e` and installed-build exercise (the spec's operator-executable Verification rung).
</objective>

<context>
Read these before running anything.

- `docs/release-process.md` — establishes `make e2e` as the pre-merge gate that runs outside both `precommit` and CI.
- `docs/dod.md` — the definition of done (coverage and verification expectations).
- `pkg/vaultapiread/` — the read package whose tests this suite exercises.
- `pkg/factory/opset_reads_test.go` — the op-set read test (`TestOpSetReadsUseClient`).
- `pkg/mutations/read_not_found_internal_test.go` — the not-found mapping test (`TestShowEntityMapsClientNotFound`).
- `Makefile` — `test` runs `dist`, `test-ownership-guard` and `go test -race ./...`; `precommit` runs `format vet test lint-session-state test-frontend`. The ownership guard skips itself when `.git` is masked by `hideGit`, so `make test` works in this container.
- The change is recorded in `CHANGELOG.md` under the released `v0.153.0` section, so the tree may already be green; if a gate already passes, record its result rather than forcing a change.
- The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix `go`/`make` commands with `GOFLAGS=-buildvcs=false` (the commands below already do).
</context>

<requirements>
1. Run `GOFLAGS=-buildvcs=false make test`. It must exit 0. This runs the Go suite (including the `pkg/vaultapiread` doubles, the factory op-set read test and the not-found mapping test) with `-race`.
2. Run `GOFLAGS=-buildvcs=false make precommit`. It must exit 0. This runs format, vet, the Go suite, the ownership and session-state grep guards and the frontend checks. If a single target fails, fix that target and re-run only the failing target; re-run the full `make precommit` only once all individual targets pass.
3. Run `test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"` and confirm it exits 0 with no output (AC1).
4. Do NOT run `make e2e` here: it needs Chromium and a free port, and it is the operator's host-side pre-merge gate (`docs/release-process.md`), not a container step. Note in the completion report that the operator must run `make e2e` and quote its summary line in the PR body (AC7).
5. Before finishing, re-run `<verification>` and confirm every command passes.
</requirements>

<constraints>
- Do NOT change any code to make a gate pass unless the failure is a real defect in the change; a gate that fails for an unrelated, pre-existing reason must be reported, not masked.
- A non-zero exit from `make test` or `make precommit` means the prompt failed — report `"status":"failed"` with the real exit code, never self-report success.
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry: this change is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `GOFLAGS=-buildvcs=false make test` — must exit 0.
Run `GOFLAGS=-buildvcs=false make precommit` — must exit 0.
Run `test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"` — must exit 0 with no output.
</verification>

<!--
Open question for the reviewer: the spec's Suggested Decomposition lists a fifth row,
"Release and exercise the installed build" (AC8, Post-Deploy Rung-2). That row is entirely
operator/host-only (`make e2e`, `brew upgrade --cask vault-ui`, `vault-ui --version`, three
`curl` probes) and cannot run in the YOLO container. Per dark-factory convention
(spec-writing.md § "Verification: container-executable vs operator-executable"), operator-only
verification stays on the spec's operator-executable Verification rung and is verified by the
operator, NOT by a container prompt. No fifth prompt is emitted. If a written operator checklist
is wanted, it belongs on the spec's operator rung, not a prompt.

Open question 2: the tree already carries this change (released v0.153.0, later refactored to
vault-api's typed document endpoint), so prompts 1-3 are verify-first: they confirm the code
against the spec's contracts and implement only missing pieces. The one known gap is the topic
leg of `TestShowEntityMapsClientNotFound` (prompt 2, requirement 6).
-->
