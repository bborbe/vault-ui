---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-13T18:12:09Z"
---

<summary>
- The full Go suite passes with the new vault-api read doubles.
- The repo's precommit gate (format, vet, test, frontend checks) passes.
- The structural gate proves no non-test code constructs a vault-cli show operation.
- The browser end-to-end gate is named as the operator's pre-merge host step, not run in the container.
- No behaviour regressed on the existing suite.
</summary>

<objective>
Confirm the change is green across the container-executable gates: `make test`, `make precommit`, and the AC1 structural grep. Record that `make e2e` is the repo's host-side pre-merge gate and is run by the operator, not in this container.
</objective>

<context>
Read these before running anything.

- `docs/release-process.md` — establishes `make e2e` as the pre-merge gate that runs outside both `precommit` and CI.
- `docs/dod.md` — the definition of done (coverage and verification expectations).
- `pkg/vaultapiread/` — the read package whose tests this suite exercises.
- The change is recorded in `CHANGELOG.md` under the released `v0.153.0` section, so the tree may already be green; if a gate already passes, record its result rather than forcing a change.
</context>

<requirements>
1. Run `make test`. It must exit 0. This runs the Go suite, including the new `pkg/vaultapiread` doubles and the factory op-set read test.
2. Run `make precommit`. It must exit 0. This runs format, vet, the Go suite and the frontend checks. If a single target fails, fix that target and re-run only the failing target; re-run the full `make precommit` only once all individual targets pass.
3. Run `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'` and confirm it prints 0 lines (AC1).
4. Do NOT run `make e2e` in the container. It is the repo's pre-merge browser gate (`docs/release-process.md`) and requires a host browser and dev server; it is the operator's host step. State this explicitly in your completion report so the operator knows to run it and quote its summary line in the PR body.
</requirements>

<constraints>
- Do NOT change any code to make a gate pass unless the failure is a real defect in the change; a gate that fails for an unrelated, pre-existing reason must be reported, not masked.
- A non-zero exit from `make test` or `make precommit` means the prompt failed — report `"status":"failed"` with the real exit code, never self-report success.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry: this change is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `make test` — must exit 0.
Run `make precommit` — must exit 0.
Run `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — must print 0 lines.
</verification>
