---
status: completed
spec: [046-show-through-vault-api]
summary: 'Confirmed all container-executable gates pass: make test, make precommit, the structural grep, and the Show tests quoting AC2/AC3/AC4 evidence.'
execution_id: b6a4ddce-4c2a-5250-a700-34855b8a40d4-exec-232-spec-046-show-through-vault-api-suite-green
dark-factory-version: dev
created: "2026-12-24T04:00:00Z"
queued: "2026-12-24T03:49:40Z"
started: "2026-12-24T03:49:43Z"
completed: "2026-12-24T03:52:38Z"
branch: dark-factory/show-through-vault-api
task: b6a4ddce-4c2a-5250-a700-34855b8a40d4
---

# Keep the full suite green

<summary>
- The full Go suite passes with the vault-api read doubles.
- The repo's precommit gate — format, vet, the Go suite, the session-state lint and the frontend checks — passes.
- The structural gate proves no non-test code constructs a vault-cli show operation.
- The browser end-to-end gate is left to the host-side pre-merge step named on the spec's verification ladder; it needs Chromium and is not run in the container.
- No behaviour regressed on the existing suite.
</summary>

<objective>
Confirm the change is green across the container-executable gates — `make test`, `make precommit`, and the structural grep — so the operator can run the host-side pre-merge gate (`make e2e`) and the Post-Deploy installed-build exercise from the spec's operator-executable Verification rung.
</objective>

<context>
Read these before running anything.

- `docs/release-process.md` — establishes `make e2e` as the pre-merge gate that runs outside both `precommit` and CI and needs a real browser.
- `docs/dod.md` — the definition of done (coverage and verification expectations).
- `Makefile` — `test` runs `dist`, the ownership grep guard and `go test -race ./...`; `precommit` runs `format vet test lint-session-state test-frontend`.
- `pkg/vaultapiread/` and `pkg/factory/opset_reads_test.go` — the new tests this suite exercises.
- The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in the container. Prefix Go and make commands with `GOFLAGS=-buildvcs=false` to avoid a VCS-stamping error; pass `ROOTDIR=/workspace` on every `make` call; the ownership grep guard skips itself when git metadata is unavailable.
- The spec's Verification section separates container-executable commands from operator-executable ones. This prompt covers only the container-executable gates; the host-side `make e2e`, the installed-build upgrade check and the three curl probes are on the operator-executable rung and are not run here.
</context>

<requirements>
1. Run `ROOTDIR=/workspace GOFLAGS=-buildvcs=false make test` — must exit 0. This runs the Go suite with `-race`, including the `pkg/vaultapiread` doubles and `pkg/factory`'s `TestOpSetReadsUseClient`.
2. Run `ROOTDIR=/workspace GOFLAGS=-buildvcs=false make precommit` — must exit 0. This runs `format`, `vet`, the Go suite, the session-state lint and the frontend checks. If one target fails, fix that target and re-run it; re-run the full `make precommit` once every target passes.
3. Run `test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"` — must exit 0 with no output (AC1).
4. Run `GOFLAGS=-buildvcs=false go test ./pkg/... -run Show -v` — must exit 0 and its output must quote the five task-field values (AC2), the goal/topic field maps including `claude_session_started` (AC3) and both request counts (AC4a).
5. Report the exit status of each gate honestly. A failing gate is a failed prompt — do not mask an unrelated pre-existing failure by editing unrelated code.
6. Before finishing, re-run `<verification>` and confirm it passes; walk AC1, AC2, AC3, AC4, AC5, AC6 and the container-executable part of AC7 against the change.
</requirements>

<constraints>
- Do NOT change code to make a gate pass unless the failure is a real defect in this change; report a pre-existing, unrelated failure rather than masking it.
- A non-zero exit from `make test` or `make precommit` means the prompt failed; report the real exit code, never self-report success.
- Do NOT run `make e2e` in the container: it installs Chromium and is the host-side pre-merge gate (`docs/release-process.md`), not a container step.
- Do NOT run the host-side installed-build checks or probes from the container.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry; this change is already recorded in `CHANGELOG.md` (released `v0.153.0`, typed-endpoint refactor in `v0.162.0`).
</constraints>

<verification>
Run `ROOTDIR=/workspace GOFLAGS=-buildvcs=false make test` — must exit 0.
Run `ROOTDIR=/workspace GOFLAGS=-buildvcs=false make precommit` — must exit 0.
Run `test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"` — must exit 0 with no output.
Run `GOFLAGS=-buildvcs=false go test ./pkg/... -run Show -v` — must exit 0 and quote the five task fields, the entity field maps and both request counts.
</verification>

<!--
Open question for the reviewer: the spec's Suggested Decomposition lists a fifth row,
"Release and exercise the installed build" (AC8, Post-Deploy Rung-2). That row is entirely
operator/host-only (`make e2e`, `brew upgrade --cask vault-ui`, `vault-ui --version`, the three
`curl` probes) and cannot run in the YOLO container. Per dark-factory convention, operator-only
verification stays on the spec's operator-executable Verification rung and is verified by the
operator, not by a container prompt, so no fifth prompt is emitted. If a written operator
checklist is wanted, it belongs on the spec's operator rung, not a prompt.
-->
