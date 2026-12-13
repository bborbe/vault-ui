---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-13T18:12:09Z"
---

<summary>
- The change is released and installed on the operator's host.
- The installed binary is confirmed to be the new tag before any probe runs.
- The task resume-command route answers 200 for a task carrying a session.
- The topic and goal jump routes answer one of the expected statuses for a row carrying a session.
- A nonexistent name answers 404 on the same routes.
- This prompt is operator-executable on the host; it is not run inside the YOLO container.
</summary>

<objective>
Release the change, install the new build, and exercise the three single-row read routes against the installed binary to prove AC8 (Post-Deploy, Rung-2). This prompt runs on the operator's host, where Homebrew and a live vault-api are available — not in the container.
</objective>

<context>
Read these before running anything.

- `docs/release-process.md` — the release and pre-merge procedure (`make e2e`, the release tag, the upgrade flow).
- `docs/launchd-service.md` § Upgrade flow — the installed binary path and the `make build` caveat. The installed binary is shared with the `com.github.bborbe.vault-ui` launchd service.
- The change is recorded in `CHANGELOG.md` under the released `v0.153.0` section; this prompt verifies the installed build that carries it.
- The routes under test (`pkg/handler/router.go`): `GET /api/tasks/{task_id}/resume-command`, `POST /api/topics/{topic_id}/jump`, `POST /api/goals/{goal_id}/jump`. These are the routes whose reads now go through vault-api.
</context>

<requirements>
1. HOST/OPERATOR STEP — run `make e2e` first (the pre-merge browser gate from `docs/release-process.md`) and confirm it exits 0. This step is not run in the container.

2. HOST/OPERATOR STEP — establish the deploy check and target:
   - `deploy_check:` `$(brew --prefix)/bin/vault-ui --version`
   - `deploy_target:` `$(git describe --tags --abbrev=0 origin/master)`

3. HOST/OPERATOR STEP — upgrade and confirm the installed build is the new tag before any probe:
   ```bash
   brew upgrade --cask vault-ui
   go version -m "$(brew --prefix)/bin/vault-ui" | grep 'mod github.com/bborbe/vault-ui'
   "$(brew --prefix)/bin/vault-ui" --version
   ```
   The reported module version and `--version` must equal `deploy_target`. Stop if they do not.

4. HOST/OPERATOR STEP — probe the three routes (AC8). Use a task whose page carries a session, a topic and a goal whose frontmatter carries `claude_session_id`, and a nonexistent name, all in `private-personal`:
   - task resume-command returns **200**:
     `curl -s -o /dev/null -w '%{http_code}' 'localhost:8000/api/tasks/<task>/resume-command?vault=private-personal'`
   - topic and goal jump return one of `{200, 409, 502}` (409 is `no pane resolves for this session`; 502 is `jump server unreachable`):
     `curl -s -o /dev/null -w '%{http_code}' -X POST 'localhost:8000/api/topics/<topic>/jump?vault=private-personal'`
     `curl -s -o /dev/null -w '%{http_code}' -X POST 'localhost:8000/api/goals/<goal>/jump?vault=private-personal'`
   - a nonexistent name returns **404** on the same routes.

5. Record the installed version, the four probe results, and the `make e2e` summary line so they can be quoted in the PR body.
</requirements>

<constraints>
- This prompt is operator-executable on the host; it is not run in the YOLO container (no Homebrew, no live vault-api, no browser).
- Do not change any code; this prompt only releases and verifies the installed build.
- Do not add a `## Unreleased` CHANGELOG entry: this change is already recorded under the released `v0.153.0` section.
- If `deploy_check` does not equal `deploy_target`, stop and report the mismatch rather than probing an unverified build.
</constraints>

<verification>
Operator runs on the host (not in the container):
- `make e2e` — exits 0.
- `"$(brew --prefix)/bin/vault-ui" --version` — equals `deploy_target`.
- task resume-command probe — prints `200`.
- topic jump probe — prints one of `200`, `409`, `502`.
- goal jump probe — prints one of `200`, `409`, `502`.
- nonexistent-name probe — prints `404`.
</verification>
