# Vault UI

[![CI](https://github.com/bborbe/vault-ui/actions/workflows/ci.yml/badge.svg)](https://github.com/bborbe/vault-ui/actions/workflows/ci.yml)
[![Ask DeepWiki](https://deepwiki.com/badge.svg)](https://deepwiki.com/bborbe/vault-ui)

A Kanban board for tasks, goals and topics in an Obsidian vault. It shows who is working on what and starts a Claude Code session for a task with one click.

## Where this fits in the bigger picture

vault-ui is the **human operator's view** into the bborbe task / agent system. It is a single Go binary that serves a React page and talks to two local services:

- [vault-api](https://github.com/bborbe/vault-api) supplies the tasks, goals and topics and pushes changes to the board as they happen.
- `claude-wrapper`, from [claude-supervisor](https://github.com/bborbe/claude-supervisor), starts Claude Code sessions and reports which ones are running.

It also uses [vault-cli](https://github.com/bborbe/vault-cli)'s vault list and task operations. It does not talk to Kafka or Kubernetes. Tasks can be written by hand or created by the task pipeline, where [agent-task-controller](https://github.com/bborbe/agent-task-controller) writes them into the vault.

vault-ui was called `task-orchestrator` before.

## Features

- Kanban board UI showing Obsidian tasks
- Clickable Obsidian links to open tasks in vault
- Start Claude Code sessions in project directories
- Session handoff via session ID
- Dark theme interface
- Execution-mode pill on every card whose page declares `mode:`

## Prerequisites

- A running [vault-api](https://github.com/bborbe/vault-api) for your vaults, by default at `http://127.0.0.1:9091`
- A running `claude-wrapper` for the session features, by default at `http://localhost:18090`
- [Claude CLI](https://docs.anthropic.com/en/docs/claude-code) (`claude` command)
- `vault-cli >= 0.156.0` on `PATH` (the flag toggle passes `--by operator`; older versions reject it with `unknown flag: --by`)
- An Obsidian vault with tasks in frontmatter format
- To build from source: the Go version in `go.mod`, and Node.js for the frontend

## Installation

```bash
brew install --cask bborbe/tap/vault-ui
```

The cask installs the released Go binary, generates `~/.config/vault-ui/config.yaml`
from `vault-cli config list` when it is absent, and registers the launchd agent
that serves `http://127.0.0.1:8000`. Upgrade with `brew upgrade --cask vault-ui`.

Building from source is for development; see `docs/launchd-service.md`.

## Usage

The cask starts the board for you. Open http://127.0.0.1:8000.

To build and run it from a checkout instead:

```bash
make run
```

## Goals view

The board has a top-of-board toggle that switches between the **Tasks** view (default) and the **Goals** view. Both views share the same status columns and live-update plumbing.

- Click the toggle to switch views — the URL is updated to `?view=tasks` or `?view=goals` and the new view's data is fetched.
- Deep-link to a specific view: open `http://127.0.0.1:8000/?view=goals` to land directly in the Goals view (no flash through the Tasks view).
- Goal cards are read-only — they link back to the goal file in Obsidian. To edit a goal, click the title (or the "Open in Obsidian →" link) and edit in the vault.
- Vault, status, and live-session filters apply to all three views — Tasks, Goals and Topics; the assignee filter applies to Tasks and Goals only.

Toggle sits above the columns:

```
[ Tasks | Goals ]  [Vault ▾]  [Status ▾]  [Assignee ▾]  [Upcoming: 8h ▾]
```

The active view is encoded in the URL as `?view=tasks` or `?view=goals` and survives reload.

## API

The HTTP API is served under `/api`. The task, goal, and topic endpoint groups
are documented below; a topic detail endpoint serves the vault hierarchy.

### `GET /api/tasks`

Lists tasks from one or more vaults.

| Parameter | Required | Description |
|---|---|---|
| `vault` | no | Vault name; repeatable, or comma-separated. Omit for every configured vault. |
| `status` | no | Comma-separated statuses to keep (e.g. `in_progress,todo`). Defaults to every status except `aborted`. |
| `phase` | no | Comma-separated phases to keep (e.g. `planning,execution`). A task with no phase counts as `todo`. |
| `assignee` | no | Comma-separated assignee names to keep. An empty value matches unassigned tasks. |
| `goal` | no | Comma-separated goal names; keeps tasks declaring any of them. |
| `upcoming_hours` | no | Width of the "upcoming" window for deferred tasks, 0–168 hours (default 8). A task deferred inside it is marked `upcoming`; one deferred beyond it is marked `deferred` rather than hidden. |
| `session_live` | no | `true` keeps only tasks whose `session_state` is `live` — a Claude session claude-wrapper reports running right now. Default `false`. |

Each task carries `session_state`, `session_type`, `jump_pane` and `detachable`
(dtach holds the live session, so its tab can be closed without ending it), read
verbatim from claude-wrapper's batch row-state endpoint
(`POST /api/1.0/row-states`). The
board keeps the last answer in a cache refreshed off the request path; a row
with no cached answer yet carries `null` session fields, never a vault-ui
literal. `session_state` is one of `no session`, `starting`, `live`, `closing`
or `unknown` as the wrapper answered it. `session_state_stale` is `true` when
the last refresh failed and the previous answer was kept, `false` when fresh,
and `null` when the cache has no answer for the row.

Each task also carries `open_questions`: the items of its `Open Questions`
section in section order, each `{index, text}`. A task with no such section
carries `[]`, never `null`. Answered items are **included**, not filtered out —
the section is the source of truth for what the task is waiting on, and the UI
is better placed to decide what an already-answered item means; only the item's
answer is withheld, so `text` is the question alone. `open_questions` is always
present.

Each task also carries `jira`: the task page's own `jira:` frontmatter value,
verbatim and unparsed (a bare key or a full browse URL), or `null` when the page
carries none. The card uses it for its Jira badge, so a task carrying
`jira: BRO-22339` under a title naming a different ticket badges its own. It is
always present.

Each task also carries `running`: the task page's own `running:` frontmatter
value — what the page says should run — always present (no `omitempty`), and
`false` when the page carries no `running` key. `running_set` reports whether
the page carries a `running` key at all, so a reader can tell an explicit
`running: false` from an absent field. Both are always present.

### `GET /api/goals`

Lists goals from one or more vaults.

| Parameter | Required | Description |
|---|---|---|
| `vault` | no | Vault name; repeatable, or comma-separated. Omit for every configured vault. |
| `status` | no | Comma-separated statuses to keep. Omit to keep every status. |
| `assignee` | no | Comma-separated assignee names to keep. An empty value matches unassigned goals. |
| `upcoming_hours` | no | Width of the "upcoming" window for deferred goals, 0–168 hours (default 8). A goal deferred inside it is marked `upcoming`; one deferred beyond it is marked `deferred` rather than hidden. |
| `session_live` | no | `true` keeps only goals whose `session_state` is `live` — a Claude session claude-wrapper reports running right now. Default `false`. |

Each goal carries `session_state`, `session_type`, `jump_pane`,
`detachable` and `session_state_stale`, read from the same cached claude-wrapper batch answer as
tasks: `no session`, `starting`, `live`, `closing` or `unknown` verbatim, `null`
when the cache has no answer yet, and `session_state_stale` `true` while the
last answer is stale.

Each goal also carries `running`: the goal page's own `running:` frontmatter
value — what the page says should run — always present (no `omitempty`), and
`false` when the page carries no `running` key. `running_set` reports whether
the page carries a `running` key at all, so a reader can tell an explicit
`running: false` from an absent field. Both are always present.

### `PATCH /api/tasks/{id}/phase`

Moves a task to `phase` and mirrors its `status`. The body carries `phase`
(required), `reason` and `gate_successor` (both optional, used by the closing
phases), and `answers` (optional). The write is queued, so the route answers
**202** before the vault file is touched.

The `todo` → `planning` move is the operator's approval: a successful approval
records `approved_by` and `approved_at`. No manager gate runs, and no manager is
recorded.

`answers` is an optional array of `{index, answer}` pairs recording the
operator's answers to the task's `Open Questions` section, where `index` is the
1-based position of the item in that section. It is only meaningful on the
`todo` → `planning` move, which is the operator's approval: the answers are
written **before** the approval, so a failure leaves the task at `todo` with its
answers recorded — recoverable by dragging the card again, because an answer
replaces the previous one rather than adding a second — instead of approved with
its questions unanswered. A request carrying answers for any other move is
refused with HTTP 400 rather than silently discarding them, and an answer the
one-line format cannot carry — a non-positive or repeated index, an empty
answer, or one containing a line break, the ` → **` delimiter or `**` — is
refused with HTTP 422 before the request is accepted.

`answers` is a **request-only field**: it is accepted on the way in and never
echoed back.

### `PATCH /api/goals/{id}/phase` and `PATCH /api/topics/{id}/phase`

The same route shape, one per kind, so a goal or topic card drags between phase
columns exactly as a task card does. The body carries `phase` (required); `reason`
and `gate_successor` are accepted and ignored, as they are on the task route.

The `todo` → `planning` move is the operator's approval here too: it runs
`vault-cli`'s goal or topic approve operation — recording `approved_by` and
`approved_at` in the same write — instead of setting the phase by hand. Neither
kind carries open questions, so `answers` is refused with HTTP 400 rather than
silently discarded.

### `GET /api/topics`

Lists a vault's topics.

| Parameter | Required | Description |
|---|---|---|
| `vault` | no | Vault name; repeatable, or comma-separated. Omit for every configured vault. |
| `session_live` | no | `true` keeps only topics whose `session_state` is `live` — a Claude session claude-wrapper reports running right now. Default `false`. |

Every topic is returned, completed ones included — the endpoint always passes
`--all` to `vault-cli topic list`, whose bare form filters to `in_progress`.
Each topic carries the status read from that topic's own file, and a vault with
no topics folder contributes an empty list rather than an error.

Each topic also carries `session_state`, `session_type`, `jump_pane`,
`detachable` and `session_state_stale`, read from the same cached claude-wrapper batch answer as
tasks: `no session`, `starting`, `live`, `closing` or `unknown` verbatim, `null`
when the cache has no answer yet, and `session_state_stale` `true` while the
last answer is stale.

Each topic also carries `running`: the topic page's own `running:` frontmatter
value — what the page says should run — always present (no `omitempty`), and
`false` when the page carries no `running` key. `running_set` reports whether
the page carries a `running` key at all, so a reader can tell an explicit
`running: false` from an absent field. Both are always present.

```json
[
  {
    "id": "Manager Layer",
    "title": "Manager Layer",
    "status": "in_progress",
    "phase": "execution",
    "session_state": "no session",
    "session_state_stale": false,
    "flag": false,
    "vault": "personal",
    "obsidian_url": "obsidian://open?vault=personal&file=23%20Topics/Manager%20Layer.md",
    "assignee": null,
    "priority": null,
    "activity_date": null,
    "jira": null,
    "blockers": [],
    "blocked": false
  }
]
```

### `GET /api/{tasks,goals,topics}/{id}/running`

Reads one row's page state directly from the vault-api source, independent of
the list rebuild, the task-list body cache and the row-state cache.

| Parameter | Required | Description |
|---|---|---|
| `vault` | **yes** | Vault name. A missing value answers 422; an unknown vault or a missing row answers 404. |

The response carries `{"running": bool, "running_set": bool, "mode": string}`:
the page's own `running:` value and whether the key is present, plus the page's
`mode:` value (`""` when the row carries none).

### `GET /api/topics/{topic_id}`

Returns one topic plus the work it tracks.

| Parameter | Required | Description |
|---|---|---|
| `vault` | **yes** | Vault name. A topic name is a filename inside a per-vault `23 Topics/` folder, so it is not unique across vaults and cannot be inferred from the id. |

The response carries the topic's own fields plus three lists classifying the
entries of the page's `## Goals` section — which holds the topic's whole tracked
set, not just goals. An entry is the leading `[[wikilink]]` of a top-level `- `
bullet (alias stripped); a bullet with no leading wikilink contributes nothing.
Each entry is resolved against the vault's goals and tasks: a name found among
goals lands in `goals`, among tasks in `tasks`, and an unknown name in
`unresolved`. A topic with no tracked work returns empty lists.

```json
{
  "id": "Manager Layer",
  "title": "Manager Layer",
  "status": "in_progress",
  "vault": "personal",
  "obsidian_url": "obsidian://open?vault=personal&file=23%20Topics/Manager%20Layer.md",
  "goals": ["Manager Layer Rollout"],
  "tasks": ["Wire the topic endpoint"],
  "unresolved": ["Renamed Task"]
}
```

An unknown `vault` and a topic id that `vault-cli topic show` cannot resolve
both return HTTP 404.

### `GET /api/pages/{vault}/{path}`

Returns `{"title", "body", "obsidian_url", "backlinks", "hold"}` for a
vault-relative markdown page: the page name without its `.md` suffix, the
rendered body HTML, the `obsidian://` hand-off, the pages that link to it, and
claude-wrapper's hold badge when one applies. Tables become `<table>`, callouts
keep their title, `![[embed]]`s are inlined and `[[wikilinks]]` resolve to the
page route. The body is the `vault-markdown` renderer's trusted output; every
other value is escaped. An unknown vault, a missing page or a path that escapes
the vault returns `404`, never `500`. `GET` only.

### `GET /v/{vault}/page/{path}`

Serves the SPA shell (`index.html`), so the React client router renders the page
from `GET /api/pages/{vault}/{path}`. The route serves `GET` only — every other
verb returns `405`.

### `POST /api/{tasks,goals,topics}/{id}/attach` and `/detach`

Open or close the terminal tab of the session the page records; the session keeps
running. Requires `vault`. `204` on success, `409` with claude-wrapper's reason
when it declined and changed nothing, `502` when it failed. See
[docs/pane-resolution.md](docs/pane-resolution.md).

### `GET /open`

Obsidian compatibility redirect. It answers the same `vault` and `file` query
parameters as `obsidian://open` with a `302` to the page route when the file
exists, and a `404` when it does not. `file` is URL-decoded, so a path with a
space and a slash (`24%20Goals%2FSome%20Goal.md`) redirects to
`/v/<vault>/page/24%20Goals/Some%20Goal.md`. `GET` only; every other verb
returns `405`.

## Group columns by phase or status

The kanban header has a `groupBy` selector that switches the columns between two dimensions:

- **Phase** (default for Tasks view): TODO / PLANNING / EXECUTION / AI_REVIEW / HUMAN_REVIEW / DONE — the task-phase workflow.
- **Status**: IN_PROGRESS / NEXT / BACKLOG / COMPLETED / HOLD / ABORTED — the canonical status taxonomy.

The active value is encoded in the URL as `?groupBy=phase` or `?groupBy=status` and survives reload. The default depends on the view: `?view=tasks` opens with `groupBy=phase`; `?view=goals` opens with `groupBy=status`. Unknown values (e.g. `?groupBy=bogus`) fall back to the kind default and the URL is rewritten to the resolved value.

Under `?view=goals&groupBy=phase`, goals without a `phase` field land in a single `—` column.

## Development

```bash
make format      # Format code
make vet         # Vet code
make test        # Run tests
make precommit   # Run all checks
make build       # Build the Go binary
make run         # Build and run
make e2e         # Run the board scenarios in a real browser (needs Chromium and a free :9090)
```

## Configuration

Copy the example config to the XDG config directory (preferred):
```bash
mkdir -p ~/.config/vault-ui
cp config.yaml.example ~/.config/vault-ui/config.yaml
```

vault-ui looks for config in this order:
1. `~/.config/vault-ui/config.yaml` (preferred)
2. `./config.yaml` in the repo root (legacy fallback — still supported for existing installs)

**Environment variables:**

| Variable | Description | Default |
|---|---|---|
| `VAULT_API_URL` | vault-api base URL | `http://127.0.0.1:9091` |
| `GATEWAY_SECRET` | Shared secret sent to vault-api | empty |
| `CLAUDE_WRAPPER_URL` | claude-wrapper base URL | `http://localhost:18090` |
| `VAULT_UI_LISTEN` | Address the board listens on; set it to `127.0.0.1:8000` to keep the board local | `:8000` |

**Top-level fields:**
- `vault_cli_path` - Path to the vault-cli binary (default: `vault-cli`)
- `max_concurrent_sessions` - Cap on simultaneous Start-button launches in flight — cards showing "Starting…" (default: `20`); excess Starts are refused with HTTP 429. Open sessions do not count toward the cap

`host` and `port` are still accepted but have no effect; use `VAULT_UI_LISTEN`.

**Per-vault field** (under `vaults:`):
- `vault_name` - Vault name for `obsidian://` URLs, when it differs from the default

Everything else about a vault comes from vault-cli's own config (`~/.config/vault-cli/config.yaml`): its path, its task, goal and topic folders, and `claude_script`, the script that runs Claude sessions (default: `claude`). A script whose name does not start with `cc-` runs the bare `claude` binary through claude-wrapper.

**The `vaults:` block is optional.** An absent or empty block serves every
vault-cli vault that has a tasks folder, so vault-ui needs no second copy of
vault-cli's vault list to keep in sync. A vault-cli vault with no `tasks_dir`,
or whose tasks folder is missing on disk, is skipped with a warning naming the
vault rather than stopping startup.

vault-cli's optional per-vault `topics_dir` (e.g. `"23 Topics"`) is picked up as
`topics_folder`. It is **not** part of that skip gate — most vaults have none,
and a vault without one still serves its tasks and goals, contributing an empty
topic list to `GET /api/topics`.

An explicit non-empty `vaults:` block still filters — a vault-cli vault not
named there stays off the board — and still overrides `vault_name` for the
vaults it names.

## Task Format

A task is a Markdown file in the vault's task folder with a `status` in its frontmatter:
```yaml
---
status: in_progress  # or next, backlog, completed, hold, aborted
phase: planning      # optional; a task without a phase counts as todo
assignee: alice      # optional; a person or an agent
---
```

## License

BSD-2-Clause license. See [LICENSE](LICENSE) file for details.
