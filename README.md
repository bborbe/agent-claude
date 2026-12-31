# Agent Claude

**Reference implementation / copy-paste template** for Claude-based agents. Not a production agent itself — use this as the starting point when building a new domain-specific agent.

Generic, domain-agnostic Claude Code runner. Receives a task from the agent pipeline, spawns `claude --print` with configurable tools and instructions, and returns a structured JSON result.

New agents are created by swapping instructions (agent `.claude/CLAUDE.md`) and `ALLOWED_TOOLS` — no Go code changes needed.

## How It Works

1. Agent pipeline ([[task/controller]] → Kafka → [[task/executor]]) spawns a K8s Job with the `agent-claude` image.
2. The Job receives `TASK_CONTENT`, `TASK_ID`, `BRANCH`, `ALLOWED_TOOLS`, `MODEL`, etc. via env vars.
3. `main.go` assembles the prompt via `lib/claude` (embedded `workflow.md` + `output-format.md` + task content).
4. Runs `claude --print --output-format stream-json` with the allowed tools.
5. Parses the JSON result and publishes to Kafka via `lib/delivery.KafkaResultDeliverer` (when `TASK_ID` set), or falls back to `NoopResultDeliverer` for local runs.

### Service mode

With `AGENT_TYPE=service` the binary takes a second shape: instead of running one task and
exiting, it serves readiness, metrics, prompt intake, the permission endpoint, the A2A Agent Card
at `/.well-known/agent-card.json` and the A2A JSON-RPC endpoint at `/a2a` on `LISTEN` (default
`:9090`), holding one conversation per session id while that session stays in use. A session that
goes `interactive.DefaultSessionIdleTimeout` (15 minutes) without serving a turn has its
conversation closed and dropped, and its next turn rebuilds it from scratch — so a caller returning
after a long pause gets a working session that has started over rather than the previous
conversation, and the container's memory stays bounded instead of growing with every distinct
session id it has ever served. Idle eviction alone bounds accumulation, not concurrency: a session
that keeps serving turns is never idle, so the service also holds at most
`interactive.DefaultMaxSessions` (8) conversations at once, closing and dropping the least recently
used one to make room. A caller returning after its conversation was dropped that way still gets a
working session — one that has started over — rather than an error, and the container's memory is
bounded by how many sessions are held at once, not only by how long they accumulate. The HTTP
surface comes entirely from the shared `github.com/bborbe/agent/interactive` library — this repo
adds no routing of its own. The executor stamps `AGENT_TYPE=service` from the Config's `spec.type`;
a service agent needs neither `TASK_CONTENT` nor `TASK_ID`, and `PROVIDER_BASE_URL` is dialled for
the readiness check.
`A2A_PUBLIC_URL` supplies the externally reachable address the Agent Card advertises — it is
configuration, never derived from `LISTEN`, so the card cannot advertise the listen address.
`A2A_AGENT_NAME` names the agent in the Agent Card, so a deployed pod advertises its own identity
rather than the library default. Every
route except readiness, metrics and the Agent Card requires `Authorization: Bearer <token>`, and a
service pod with no `INTERACTIVE_AUTH_TOKEN`, no `A2A_PUBLIC_URL` or no `A2A_AGENT_NAME` fails to
start.

The permission endpoint serves **every** permission request, whatever raised it. A gate raised by
an A2A turn parks in the pod's own in-process permission registry, exactly like a gate raised by a
`/prompt` turn: both appear on the pod's `GET /permission` route and are answered by a
`POST /permission` verdict. The turn stays in the working state while parked and resumes when the
verdict arrives; an unanswered request denies at its deadline rather than being released. Nothing
on the permission path is published to the attention store. The store's contract for the `message`
class — classes, the `permission` release rule and its read surfaces — is documented in
[docs/attention-store.md](docs/attention-store.md).

### A2A push notifications

The A2A endpoint accepts a push-notification registration per task, and the Agent Card
advertises `capabilities.pushNotifications: true` so a caller knows it may register one. The
registration is created with the `CreateTaskPushNotificationConfig` JSON-RPC method (the protocol's
legacy name for it is `tasks/pushNotificationConfig/set`) and requires the task to already exist:
the handler refuses a registration naming a task its task store does not hold, so register after
the turn's first `SendMessage` has created the task. Every task event of a registered task is
POSTed to the registered URL as the A2A stream-response envelope, and the registered token travels
as the `A2A-Notification-Token` header — never in the body and never in the log; a config that
carries no token sends no header at all. The callback must be a private-network address, which is
why the sender is built with `AllowPrivateNetworks: true`: a container reaches the host through the
Docker gateway, and the SDK's default guard refuses exactly that range. A failing push is logged
and swallowed and never fails the turn. While a turn runs, the service emits one mid-turn
working-state status update per turn, so a caller learns the turn is alive without polling. The
registration route is gated by the same bearer token as every other non-exempt route.

The push store and sender are built in `main.go`'s `newInteractiveService` rather than inside the
shared library, and the card's capability is derived from that one wiring rather than configured
separately — a worker built without the wiring advertises no push and refuses a registration, so
the capability can never be advertised without the machinery that honours it.

### Cluster heartbeat

A service agent publishes its own liveness so the fleet's cluster liveness reader can see it. Every
20 seconds it stamps one entry per session it has served within the last 90 seconds into the
`claude-worker-heartbeats` ConfigMap, in the namespace the pod runs in. A session's first entry is
stamped the moment it is served, and the 20-second ticker then keeps it fresh while the session
stays active. The key is the session id
(the `X-Session-Id` the caller supplies); the value is `{"refreshedAt": "<RFC3339>"}`. The reader
(`scripts/cluster-heartbeat.py` in `bborbe/claude-supervisor`) treats a stamp older than 60 seconds
as dead, so a worker that stops being addressed ages out on its own with nothing to clean up. The
write merges into the ConfigMap's existing data, so two pods cannot erase each other's entries. A
failing write is logged and does not stop the service serving prompts. The pod needs RBAC to write
the ConfigMap — granted in the config repo, not here.

## Env Vars

| Var | Required | Default | Purpose |
|---|---|---|---|
| `TASK_CONTENT` | yes (unless `AGENT_TYPE=service`) | — | Raw task markdown |
| `INTERACTIVE_AUTH_TOKEN` | yes (when `AGENT_TYPE=service`) | — | Bearer token the interactive service requires on its gated routes; redacted from the startup log |
| `A2A_PUBLIC_URL` | yes (when `AGENT_TYPE=service`) | — | Externally reachable A2A endpoint URL the Agent Card advertises; never derived from `LISTEN` |
| `A2A_AGENT_NAME` | yes (when `AGENT_TYPE=service`) | — | Name the A2A Agent Card advertises for this agent |
| `SERVICE_NAME` | no | — | Workload name stamped on the `github_api_*` metric labels; falls back to `A2A_AGENT_NAME` |
| `CLUSTER` | no | `unknown` | Cluster name stamped on the `github_api_*` metric labels |
| `AGENT_TYPE` | no | — | `service` for a long-running identity agent; empty for a task-routed one |
| `LISTEN` | no | `:9090` | Readiness/metrics address (service agents only) |
| `PROVIDER_BASE_URL` | no | — | Provider endpoint a service agent dials for readiness |
| `BRANCH` | yes | — | `dev`/`prod` — used as Kafka topic prefix |
| `TASK_ID` | no | — | Required when publishing results via Kafka |
| `MODEL` | no | `sonnet` | `sonnet` or `opus` |
| `ALLOWED_TOOLS` | no | — | Comma-separated Claude tool allowlist (e.g. `Read,Grep,Bash`) |
| `AGENT_DIR` | no | `agent` | Directory containing `.claude/CLAUDE.md` guardrails |
| `CLAUDE_CONFIG_DIR` | no | — | Claude Code OAuth config directory (PVC mount) |
| `CLAUDE_SESSION_ID` | no | — | Session id the executor injects; the Claude CLI adopts it. Unset means the CLI picks its own |
| `CLAUDE_WRAPPER_URL` | no | — | Base URL of a pod-local `claude-wrapper` (e.g. `http://127.0.0.1:18090`). When set, a task-mode run routes its Claude child through the wrapper instead of exec'ing `claude` directly, so the session is wrapper-hosted. Empty keeps the direct exec. The image starts the daemon on the URL's own host:port, so the two cannot disagree |
| `CLAUDE_WRAPPER_STATE_DIR` | no | `/tmp/claude-wrapper-state` | Where the in-pod wrapper keeps its state. Only read when `CLAUDE_WRAPPER_URL` is set |
| `ENV_CONTEXT` | no | — | Comma-separated `KEY=VAL` pairs injected into the prompt |
| `CLAUDE_ENV` | no | — | Comma-separated `KEY=VAL` pairs passed to the Claude CLI subprocess |
| `POD_ATTENTION_STORE_URL` | no | — | Attention store base URL forwarded to the Claude CLI subprocess; omitted when unset |
| `POD_ATTENTION_TOKEN` | no | — | Attention store bearer token forwarded to the Claude CLI subprocess; omitted when unset, redacted from the startup log |
| `KAFKA_BROKERS` | no | — | Required when `TASK_ID` is set |
| `SENTRY_DSN` | no | — | Error reporting |

## Creating a New Agent

To add a domain-specific agent that reuses this binary:

1. Create a task file in OpenClaw vault with `assignee: claude-agent` (or a new assignee routed to this image via a Config CRD).
2. Mount a PVC or Secret containing the domain-specific `.claude/CLAUDE.md` and any API credentials.
3. Set `ALLOWED_TOOLS` on the Config CRD to the minimum tools the agent needs.
4. Set `ENV_CONTEXT` to inject domain context (e.g. API URLs) into the prompt without modifying the binary.

### Config CRD env pattern

The `Config` CRD's `spec.env` map becomes pod env vars, which `main.go` consumes via struct tags. Example from `k8s/agent-claude.yaml`:

```yaml
spec:
  env:
    ALLOWED_TOOLS: WebSearch,WebFetch,Read,Grep
```

Tune `ALLOWED_TOOLS` per task shape (minimum viable set):

| Task shape | Minimum tools |
|---|---|
| Web research | `WebSearch,WebFetch,Read,Grep` |
| Vault I/O via scripts | `Bash(scripts/vault-read.sh:*),Bash(scripts/vault-write.sh:*),Bash(scripts/vault-complete.sh:*),Bash(scripts/vault-list.sh:*),Grep` |
| API query via script | `Bash(scripts/trading-api-read.sh:*),Grep` |
| Code edit | `Read,Write,Edit,Grep,Glob,Bash(go:*),Bash(make:*)` |

Prefer constrained `Bash(path:*)` forms over bare `Bash` to minimize shell attack surface.

### GitHub API call counting

Every `gh` invocation in the image passes through a Python shim installed at
`/usr/local/bin/gh` (the stock binary lives beside it as `/usr/local/bin/gh-real`).
Each API-spending attempt is counted as `github_api_calls_total` — one `call`
line per attempt (a retried invocation records one per attempt), not per HTTP
round trip — with `service`, `credential`,
`bucket` (`core`, `search` or `graphql`), `outcome` (`success` or `error`) and
`cluster` labels; failed invocations whose stderr mentions a rate limit or HTTP
429 also increment `github_api_rate_limited_total` with class `unclassified`.
The `credential` label is the GitHub App id (`GITHUB_APP_ID`), never a token.
Agents with neither a service name nor an App id emit no `github_api_*` series.

A rate-limited invocation is retried when repeating it cannot repeat a side
effect: read-only `gh` subcommands and `gh api` GET requests, plus repeatable
state changes (`gh pr merge`, `gh pr ready`, `gh pr close`, `gh pr reopen`,
`gh pr edit`, `gh issue edit`, `gh issue close`, `gh issue reopen` — except
`close`/`reopen` with `--comment`, `pr merge`/`pr close` with `--delete-branch`,
and `edit` with `--add-reviewer`/`--add-assignee`), up to 3 attempts with a wait
that follows a reported `Retry-After` / `X-RateLimit-Reset` time (capped at
30 s, default 5 s). Commands that add something (`gh pr create`, `gh pr
comment`, `gh pr review`, `gh release create`/`upload`, `gh workflow run`,
`gh run rerun`, `gh api` POST/…, `gh api graphql`), the excluded flag forms, and
streaming or large-output commands (`gh run watch`, `gh pr checks --watch`,
`gh pr diff`, `gh run view --log`) run exactly once. Each retry appends a
`retry <bucket> <wait>` line to the spool.

### Claude subprocess env allowlist

`lib/claude/claude-runner.go` strips pod env down to a safe allowlist (`HOME,PATH,USER,TZ,...`) before spawning `claude`. Custom env vars (API URLs, credentials) **must** be threaded explicitly via `ClaudeRunnerConfig.Env map[string]string` in `main.go`. Don't expect pod env to reach Claude by default. See `docs/` for precedent (trade-analysis commit `1ccfa674cf`).

## Local Quick Test

Both paths skip K8s, the task controller, the task executor and git writeback.

**Task shape — one task, then exit.** Iterating on prompts:

```bash
make run   # go run -mod=mod main.go -v=2; supply TASK_CONTENT, BRANCH, ALLOWED_TOOLS, … via the environment
```

**Service shape — long-running, A2A.** Iterating on the A2A client/worker path: build the
image, run it locally, and drive two turns on one conversation. See
[docs/local-docker-run.md](docs/local-docker-run.md).

## Links

Admin endpoints:
- Dev: <https://dev.quant.benjamin-borbe.de/admin/agent-claude/setloglevel/3>
- Prod: <https://prod.quant.benjamin-borbe.de/admin/agent-claude/setloglevel/3>

## Related

- `pkg/prompts/` — embedded prompts (`workflow.md`, `output-format.md`)
- `agent/.claude/CLAUDE.md` — default agent guardrails
- `docs/claude-oauth-setup.md` — seed PVC with Claude Code OAuth credentials
- `lib/claude/` — shared prompt assembly + Claude CLI invocation
- `lib/delivery/` — shared Kafka result publishing
- `task/controller/` — Obsidian→Kafka event source
- `task/executor/` — Kafka→K8s Job spawner
