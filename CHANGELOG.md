# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).


## Unreleased

- chore: update github.com/bborbe/argument/v2 to v2.13.16, github.com/bborbe/cqrs to v0.6.22, github.com/bborbe/errors to v1.7.5, github.com/bborbe/k8s to v1.17.3, github.com/bborbe/kafka to v1.31.1, github.com/bborbe/run to v1.13.4, github.com/bborbe/sentry to v1.11.5, github.com/bborbe/service to v1.12.6, github.com/bborbe/vault to v0.13.1, github.com/onsi/ginkgo/v2 to v2.41.1, github.com/onsi/gomega to v1.47.7, github.com/prometheus/common to v0.75.0

## v0.33.0

- feat: retry a rate-limited `gh` invocation in the shim with a bounded wait (3 attempts, 30 s cap, follows Retry-After / X-RateLimit-Reset, default 5 s) for read-only commands and repeatable state changes (`gh pr merge`, `gh pr ready`, `gh pr close`, `gh pr reopen`, `gh pr edit`, `gh issue edit`/`close`/`reopen` without `--comment`, `pr merge`/`pr close` without `--delete-branch`, and `edit` without `--add-reviewer`/`--add-assignee`), replaying stdin only when the arguments ask for it and discarding the failed attempt's output; commands that add something, the excluded flag forms, `gh api` non-GET, graphql, streaming and large-output commands (`gh pr diff`, `gh run view --log`) run once and each retry logs `retry <bucket> <wait>` to the spool

## v0.32.1

- fix: accumulate the previously pushed github_api_* counter values before the run-once Pushgateway push, so increase() counts each run instead of reading a flat series

## v0.32.0

- feat: classify the rate-limit class from the `gh` stderr wording in the shim (`primary`, `secondary` or `unclassified`) and pre-initialise all three class label values on `github_api_rate_limited_total`

## v0.31.5

- chore: re-release so the release-triggered build ships both declared destinations at one tag under the watcher's BUILD_MAX_CONCURRENT=1 cap

## v0.31.4

- chore: re-release so the release-triggered build ships the internal-destination image after the v0.31.3 internal build Job was evicted

## v0.31.3

- chore: declare dockerhub + internal destinations for release-triggered image builds

## v0.31.2

- refactor: switch vault domain types from github.com/bborbe/vault-cli/pkg/domain to github.com/bborbe/vault/pkg/domain

## v0.31.1

- docs: name the new code folder in Makefile.precommit and docs

## v0.31.0

- feat: add per-caller GitHub API counters (`github_api_calls_total` and `github_api_rate_limited_total`) counted at the `gh` exec boundary through a new python3 shim installed at `/usr/local/bin/gh` (stock binary at `/usr/local/bin/gh-real`), and new `SERVICE_NAME` / `CLUSTER` env vars stamped on the `service` and `cluster` labels.

## v0.30.0

- feat: **a task-mode run can route its Claude child through a pod-local `claude-wrapper`.** `CLAUDE_WRAPPER_URL` selects a wrapper-backed `ClaudeRunner` (`factory.CreateWrapperAgentProvider`); empty keeps today's direct `claude` exec unchanged. The image now installs `claude-wrapper` from its pinned, checksum-verified release asset (it is no longer `go install`-able: the module moved to `bborbe/claude-supervisor`, whose zip the Go toolchain rejects), and `scripts/entrypoint.sh` starts it on loopback when the switch is set, aborting the container if it never becomes healthy. The child keeps its `--allowedTools` + `dontAsk` posture, carried through the wrapper's spawn options rather than silently running permissive. Change set: `main.go`, `main_internal_test.go`, `pkg/factory/factory.go`, `Dockerfile`, `scripts/entrypoint.sh`, `README.md`, `go.mod`, `go.sum`, `CHANGELOG.md`. Task: 9c4e7a2b-3f61-4d08-b5a2-6e1f0c9d7a34

## v0.29.7

- chore: update Go to 1.27.5 and github.com/bborbe/agent to v0.151.0, github.com/bborbe/argument/v2 to v2.13.15, github.com/bborbe/cqrs to v0.6.19, github.com/bborbe/errors to v1.7.2, github.com/bborbe/k8s to v1.17.1, github.com/bborbe/kafka to v1.30.6, github.com/bborbe/run to v1.13.1, github.com/bborbe/sentry to v1.11.3, github.com/bborbe/service to v1.12.3, github.com/bborbe/time to v1.27.31, github.com/bborbe/vault-cli to v0.209.0, github.com/onsi/ginkgo/v2 to v2.36.0, github.com/onsi/gomega to v1.45.0, k8s.io/api to v0.39.0-alpha.0, k8s.io/apimachinery to v0.39.0-alpha.0

## v0.29.6

- fix: An A2A worker's permission gate now parks in the service's in-process permission registry and is answered via `POST /permission`, instead of posting to an external attention store with no reader.

## v0.29.5

- chore: update github.com/a2aproject/a2a-go/v2 to v2.9.0, github.com/bborbe/agent to v0.150.0, github.com/bborbe/argument/v2 to v2.13.14, github.com/bborbe/cqrs to v0.6.18, github.com/bborbe/errors to v1.7.1, github.com/bborbe/k8s to v1.17.0, github.com/bborbe/kafka to v1.30.5, github.com/bborbe/run to v1.13.0, github.com/bborbe/sentry to v1.11.1, github.com/bborbe/service to v1.12.2, github.com/bborbe/time to v1.27.30, github.com/bborbe/vault-cli to v0.203.1, github.com/onsi/ginkgo/v2 to v2.35.0

## v0.29.4

- fix(gate): log the attention poster's stdout when a gate does not complete. The poster writes its `NO_DECISION:` / `FAILED:` reason to stdout while the gate logged only stderr, so every failed gate read as `exit status 1; stderr: ` with the reason discarded; the warning now carries both streams, and a completed gate logs the `ITEM_ID:` / `DECISION:` lines it parses. Diagnostics only — no behaviour change.

## v0.29.3

- chore: remove stale vulnerability ignore IDs that no longer apply (govulncheck, trivy)

## v0.29.2

- chore: bump `github.com/bborbe/agent` to v0.146.0. It carries the run's four token counts and a per-run `metrics_runs` history onto the task file (written by the claude deliverer), so `bborbe/agent-task-executor`'s per-window `tokenCeiling` has something to sum. Version pin only — no code changes.

## v0.29.1

- fix(vault): forward `VAULT_API_URL` to the Claude child. v0.29.0 made the helpers' host configurable, but `github.com/bborbe/agent` replaces the child environment with a fixed allowlist and `main.go` only re-adds the variables it names — so the pod's `VAULT_API_URL` never reached the Bash tool, the helpers fell back to `http://vault-obsidian-personal:9090`, and a cluster running its own git-rest saw every request addressed to a host it does not have. Measured on sun 2026-11-13: the Job's env read `git-rest-openclaw.agent:9090` while the egress proxy logged `GET http://vault-obsidian-personal:9090/api/v1/files/…`, which is why the helpers returned curl exit 22 with no body and the misconfiguration read as an authorization failure. Same forwarding rule as `GATEWAY_SECRET`, `HTTP_PROXY` and the GitHub App triple.

## v0.29.0

- fix(vault): make the vault helpers' host configurable and their gateway secret optional. All four scripts hardcoded `http://vault-obsidian-personal:9090` and required `GATEWAY_SECRET` to be non-empty, so on a cluster that runs its own git-rest — sun runs `git-rest-openclaw:9090` and `git-rest:9090` — every helper died at `line 7: GATEWAY_SECRET: GATEWAY_SECRET is required` before it could even reach a host that does not exist there. `VAULT_API_URL` now selects the service (default unchanged, so nuke is unaffected) and `X-Gateway-Secret` is sent only when `GATEWAY_SECRET` is set, which matches git-rest's own behaviour: it wraps its API in gateway-secret auth only when it was configured with a secret, so a cluster whose service has none must not require one of the caller. Both halves are tested — a set secret is still sent, an unset one is not, and `VAULT_API_URL` replaces the default rather than being ignored.

## v0.28.1

- chore: update Go to 1.27.4

## v0.28.0

- feat: `make build` resolves `BUILD_TARGET` from a bounded sun probe - sun when reachable, local docker as the fallback. An explicit `BUILD_TARGET` always wins, and the decision prints at parse time so it is visible under `make -n`

## v0.27.0

- feat: adopt the executor-injected `CLAUDE_SESSION_ID` as the Claude CLI session id (`--session-id`) in both task and service mode, rejecting an id that does not match the intake pattern before it reaches the argv

## v0.26.10

- chore: update github.com/a2aproject/a2a-go/v2 to v2.8.0, github.com/bborbe/agent to v0.139.7, github.com/bborbe/k8s to v1.14.32, github.com/bborbe/kafka to v1.29.12, github.com/bborbe/time to v1.27.26, github.com/bborbe/vault-cli to v0.191.0, k8s.io/api to v0.38.0-beta.0, k8s.io/apimachinery to v0.38.0-beta.0

## v0.26.9

- chore: restate the do-not-merge contract in the gate workflow

## v0.26.8

- fix: update github.com/bborbe/agent to v0.139.5, so a task whose body already carries an **empty** output-section heading is re-dispatched instead of being treated as finished. `agentStep.ShouldRun` skipped whenever the section existed, and an empty body matched neither the success nor the failure marker, so every dispatch returned no result and the Job failed in ~50 ms without ever invoking claude. An empty or whitespace-only body now re-runs; a section with content still skips, and the `## Failure` rule is unchanged.

## v0.26.7

- fix: update github.com/bborbe/agent to v0.139.4, so the runner's child-process environment is logged by key **name only** — no value is written to the Job's pod log whatever the variable is called. The previous redaction was a denylist of key markers, which is what let `GITHUB_APP_PEM` through: the name matched no marker. `envparse.KeysOnly` replaces it at both env-logging call sites (the claude runner and the pi runner), and `envparse.RedactForLog` now stars every value rather than only marker-matched ones.

## v0.26.6

- fix: update github.com/bborbe/agent to v0.139.2, so an agent-claude Job whose `ALLOWED_TOOLS` omits a tool is refused instead of silently running it. The runner now passes `--permission-mode dontAsk` alongside `--allowedTools`, and a conditional `--disallowedTools Edit Write` when the list contains neither write tool, so an agent configured read-only can no longer edit files or run arbitrary Bash; a decider-less streaming session is restricted the same way, while a session with a permission decider keeps its `manual` mode. An agent that configures no `ALLOWED_TOOLS` is unchanged.

## v0.26.5

- fix: update github.com/bborbe/agent to v0.139.1, so `GITHUB_APP_PEM` is redacted in the subprocess env debug log instead of being written into the Job's pod log in full

## v0.26.4

- chore: update github.com/bborbe/agent to v0.138.0, github.com/bborbe/argument/v2 to v2.13.9, github.com/bborbe/errors to v1.6.6, github.com/bborbe/k8s to v1.14.31, github.com/bborbe/kafka to v1.29.11, github.com/bborbe/run to v1.11.10, github.com/bborbe/sentry to v1.10.7, github.com/bborbe/time to v1.27.25, github.com/bborbe/vault-cli to v0.186.2, github.com/onsi/ginkgo/v2 to v2.34.0

## v0.26.3

- chore: update github.com/bborbe/agent to v0.132.5, github.com/bborbe/cqrs to v0.6.15, github.com/bborbe/kafka to v1.29.2, github.com/bborbe/service to v1.11.2, github.com/bborbe/time to v1.27.19, github.com/bborbe/vault-cli to v0.184.0, k8s.io/api to v0.38.0-alpha.3, k8s.io/apimachinery to v0.38.0-alpha.3

## v0.26.2

- chore: update github.com/bborbe/agent to v0.131.0, github.com/bborbe/argument/v2 to v2.13.8, github.com/bborbe/cqrs to v0.6.14, github.com/bborbe/errors to v1.6.5, github.com/bborbe/kafka to v1.29.1, github.com/bborbe/run to v1.11.5, github.com/bborbe/vault-cli to v0.183.0

## v0.26.1

- fix: pass `BUILD_GIT_VERSION` to the in-cluster build so a remote release image reports its tag instead of the Dockerfile's `dev` default, and correct `docs/publish-image.md`, which told operators the opposite in three places. `hack/build-job.yaml` is re-vendored verbatim from `bborbe/go-skeleton` at `3c5fed83` (`bborbe/go-skeleton#148`), so the byte-identity invariant holds rather than being forked; it forwarded only `SOURCE_DATE_EPOCH`, so `org.opencontainers.image.version` carried `dev` on every cluster-built image: measured on `docker.io/bborbe/agent-claude` as `v0.26.0` → `dev` against `v0.25.0` → `v0.25.0` and `v0.24.0` → `v0.24.0` from the local arm. Because `## Verify` is exactly the procedure that reads that label, the arm's own verification could never pass — so the doc's *"this check is for a locally built image only"*, *"the label check above does not apply to it"* and the "Build in the cluster" intro's *"passes only the commit epoch"* are all false now and are removed. The version is derived from the tree actually built (`git -C /src describe --tags --always --dirty > /meta/git-version`) rather than asserted from `__TAG__`, so the label cannot disagree with the commit it came from. ⚠️ **The clone fetch had to gain `--tags` too**, which is the part that is easy to miss: `git fetch --depth=1 origin <tag>` creates no tag ref, so `git describe --tags` falls through to `--always` and returns a short SHA. Measured at `v0.6.2` on the upstream skeleton — `c31a2d3` without `--tags`, `v0.6.2` with it — and the same sequence returns a SHA at the latest tag of `kafka-topic-reader`, `a2a-worker-controller` and `agent-code`, which already pass the arg and so publish a SHA as their version.

## v0.26.0

- feat: dispatch `make build` on `BUILD_TARGET` — `local` (the default) builds on the invoking machine with `docker buildx build` and a commit-derived clock, producing the same binary and image config for two builds of one commit (the image ID itself differs, because the image ships a warm Go build cache whose file contents embed build timestamps), while any other value runs the build as a Job in that cluster via the vendored `hack/` scripts, with the registry credential held only inside the pod; `upload` and `clean` are no-ops on the cluster arm because the Job already pushed and no local image exists; and the image no longer requires a vendored tree and defaults its base registry to `docker.io`.

## v0.25.0

- feat: ship the `gh` CLI and authenticate it from the GitHub App credential. The image installed `git`, `curl` and `openssl` but no `gh`, so an agent whose task is a sequence of `gh pr merge` / `gh search prs` calls failed at its first command with `gh: not found` — and adding the binary alone would not have helped, because nothing minted a token: the App PEM was wired only into `git` via the credential helper, and `gh` reads `GH_TOKEN`. `gh` is fetched from its release tarball at a pinned version rather than `apk add`, so a flag an agent depends on cannot appear or vanish under an unrelated base-image bump, and `gh --version` runs at build time to prove the binary executes on musl. `scripts/gh-token` mints the installation token by importing `git-credential-github-app`'s own functions, so `git` and `gh` cannot drift apart on how the App is exchanged. `scripts/entrypoint.sh` calls it and `exec`s `/main`, and is now the image's ENTRYPOINT. ⚠️ The token is also forwarded to the Claude child by `main.go`'s `buildClaudeEnv`, and that half is load-bearing: `github.com/bborbe/agent` replaces the child environment with a fixed allowlist, so an exported `GH_TOKEN` would stop at the boundary and `gh` would run unauthenticated — a 401 on every call, from a pod whose own environment plainly carried the token. It is a dedicated field rather than a `CLAUDE_ENV` entry because that bag is printed in the startup log and this value is a live credential. ⚠️ The mint is attempted only when all three `GITHUB_APP_*` vars are present and any failure leaves `GH_TOKEN` unset rather than aborting — this is a shared image, and most agents carry no App credential at all, so a hard failure here would take them all down. ⚠️ The token expires after an hour, which outlives any single agent phase; a job that overruns fails on `gh` with a 401 rather than acting as a stale identity.

## v0.24.0

- feat: forward `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` to the Claude child. `github.com/bborbe/agent` replaces the child environment with a fixed allowlist (`HOME`, `PATH`, `USER`, `TZ`, `ZONEINFO`, `TMPDIR`, `LANG`, `LC_ALL`), so a proxy set only on the pod never reached the Bash tool — and therefore never reached `git`, the Go toolchain, `govulncheck`, `osv-scanner` or `trivy`, the processes that actually need it. A worker behind an egress proxy was silently unproxied, and every clone and module fetch was refused by its own NetworkPolicy. `NO_PROXY` matters as much as the other two: without it an in-cluster endpoint (the model router, the attention store, the vault writer) is sent to the proxy and refused, so the worker loses its own model rather than degrading. ⚠️ The three have dedicated fields rather than riding `CLAUDE_ENV` because that bag splits on commas and `NO_PROXY` is itself a comma-separated list — packing it there keeps only the first entry and silently drops every in-cluster bypass after it.

## v0.23.0

- feat: warm the Go build cache in the runtime image by running each check tool's own `go run pkg@$(VERSION)` once at build time (`golangci-lint` v2.14.0, `govulncheck` v1.3.0, `osv-scanner` v2.6.0), so a fresh k8s A2A pod's first `make check` is a cache hit rather than a from-source compile — measured 601 s cold (cancelled at the interactive server's 10-minute write deadline) against 70 s warm. `make check` invokes these as `go run`, which never consults an installed binary, so baking the binaries alone would not have removed the compile. Versions pin to `bborbe/go-skeleton`'s canonical `tools.env`; the cache is keyed by those pins, the Go version and `CGO_ENABLED=0`, matching the pod's env.

## v0.22.3

- chore: update github.com/bborbe/agent to v0.117.0

## v0.22.2

- chore: update github.com/a2aproject/a2a-go/v2 to v2.7.0, github.com/bborbe/agent to v0.114.0, github.com/bborbe/argument/v2 to v2.13.6, github.com/bborbe/cqrs to v0.6.12, github.com/bborbe/errors to v1.6.3, github.com/bborbe/k8s to v1.14.23, github.com/bborbe/kafka to v1.28.5, github.com/bborbe/run to v1.11.2, github.com/bborbe/sentry to v1.10.5, github.com/bborbe/service to v1.11.1, github.com/bborbe/time to v1.27.18, github.com/bborbe/vault-cli to v0.177.0, github.com/onsi/ginkgo/v2 to v2.33.1, github.com/onsi/gomega to v1.44.0, github.com/prometheus/client_golang to v1.25.0, k8s.io/api to v0.38.0-alpha.2, k8s.io/apimachinery to v0.38.0-alpha.2

## v0.22.1

- fix: guard `application.Run` against a nil result from `agent.Run` — the run dereferenced `result.Status` without checking it, so the `(nil, nil)` that `github.com/bborbe/agent` returns when every step of a phase is skipped panicked the binary and burned a Job attempt; the tail of `Run` now lives in `recordAgentResult`, which records a failed run and returns a named `agent run returned no result` error instead, and the agent provider is reachable through the package-level `createAgentProvider` seam so a spec drives the production call site rather than a helper beside it.
- chore: bump Go to 1.27.3 in `go.mod` and the `Dockerfile` build stage so `govulncheck` clears `GO-2026-6809`, which fails the vulncheck gate for every merge while the module sits on 1.27.1.

## v0.22.0

- feat: give a cluster worker a way to close its own vault task row — the pod could already write vault files but had no verb to move a row's `status` to `completed`, so `agent/scripts/vault-complete.sh <repo-relative-path>` now GETs the file, sets the `status` key in its YAML frontmatter to `completed` and POSTs the whole file back so the `git-rest` service commits and pushes it; the change is scoped to the frontmatter block — a body line that merely looks like `status:` is never touched — and a missing, duplicate or unclosed frontmatter fails loudly instead of guessing, and its fixture-driven test runs on every `make precommit` through the `shell-test` target's `agent/scripts/*_test.sh` glob.

- fix: make a missing `GATEWAY_SECRET` exit non-zero on every bash version in `agent/scripts/vault-complete.sh` and `agent/scripts/vault-set-section.sh` — the `: "${GATEWAY_SECRET:?…}"` guard's exit status was bash-version-dependent: on macOS `/bin/bash` 3.2 the two helpers printed `GATEWAY_SECRET is required` and then exited 0 because the `EXIT` trap's `rm -f` supplied the final status, while bash 5 exits 1, so a caller branching on the exit code could see success on a request that was never sent under bash 3.2 — the bash the repo's host-side `make precommit` preflight runs under — and both helpers now guard explicitly as the first statement of `main` and exit 1 on every bash version, with the `GATEWAY_SECRET is required` substring unchanged, and `agent/scripts/vault-set-section_test.sh` gains a missing-secret case that also asserts the `:?` form is gone.

## v0.21.2

- docs: add `docs/publish-image.md`, the procedure for turning a released tag into a pullable `docker.io/bborbe/agent-claude:<tag>` image. Every tag previously required a hand build by whoever happened to pick the work up, with no written step: `v0.17.1` was released at `2026-10-10T09:00:35Z` and still had no image at `15:44Z`, which held up the `claude-interactive` pin bump for about six hours. The page names the owner (the operator — agents get no Docker credentials), the `VERSION=<tag> make build upload` invocation from a detached worktree at the tag, the `check-version-tag` trap, and three registry-side verification commands. No behaviour change.

## v0.21.1

- chore: bump `github.com/bborbe/agent` to v0.103.1, so the terminal `TASK_STATE_COMPLETED` status-update event carries a `status.message` with a non-empty `messageId` instead of `nil`. The spawning supervisor's receiver already extracts `payload.status.message.messageId` when present (`claude-supervisor` `server/a2a-receive.mjs`), but with no message on the completion event its completion record carried none — the mid-turn working event was the only one that had one. The library change landed in `bborbe/agent` v0.103.1 (`interactive/a2a-handler.go:218` now passes `a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart(completionStatusText))`); this repo only picks it up, so the change set is `go.mod` and `go.sum`.

## v0.21.0

- feat: wire A2A push notifications into the interactive service, so a spawner that registers a callback for a task actually receives the task's events — `main.go`'s `newInteractiveService` now builds the push store (`a2apush.NewInMemoryStore()`) and the HTTP push sender (`a2apush.NewHTTPPushSender`) itself and passes both through `interactive.WithPushNotifications`, which makes `github.com/a2aproject/a2a-go/v2` a direct dependency of this module. The sender is built with `AllowPrivateNetworks: true` because the callback the spawner registers is a same-host private address: a container reaches the Mac host through the Docker gateway, and the SDK's default SSRF guard refuses exactly that range, so without the opt-out every push is refused, logged only, and the channel is silently inert while looking deployed; `FailOnError` and `Timeout` are left at their zero values, so a failing push never cancels the turn and the sender's own 30-second default governs. The Agent Card now advertises `capabilities.pushNotifications: true`, and that capability is derived from the same wiring that builds the handler — a service built without the option advertises no push and refuses a registration with `PUSH_NOTIFICATION_NOT_SUPPORTED` (-32003), so the capability can never be advertised without the machinery that honours it. `github.com/bborbe/agent` is bumped to v0.103.0 for the `interactive.WithPushNotifications` seam and the derived card capability; `README.md` and `docs/local-docker-run.md` record the worker-side contract (per-task registration, the task must exist, the token in the `A2A-Notification-Token` header, the private-network callback, one mid-turn status per turn).

## v0.20.1

- fix: **re-vendor `pod-attention.py` from `bborbe/claude-supervisor` v0.152.3, so a gate this image posts is not pruned before the operator can see it.** The vendored copy still declared `liveness_ref: session:<producer-id>`, and the attention store resolves `session:` against its **own host's** registry `~/.claude/sessions` — a directory a container's session id can never appear in. The store therefore classified the card as a dead asker's and removed it on the first list read: `pkg/permission`'s `Gate` shelled out, read a `201` and an item id, and then polled a `404` until the 15-minute deadline and denied. The failure was silent in the direction that matters — the deny is the poster's fail-open path, so the gate failed *safe* while never reaching an operator at all. Upstream moved the default to `owner:` and, because `owner:` is exempt from that same prune, paired it with an `expires_at` bound (the gate's own `--timeout` for `gate`, a TTL for `ask`); the two are one change and this image needs both. ⚠️ The copy is vendored **verbatim and is not a link** — `Dockerfile:55` `COPY`s it into `/usr/local/bin/` — so it must be re-vendored on every upstream change, which is what this commit does. Verified byte-identical: `shasum -a 256 scripts/pod-attention.py` prints `806f2fe1fbd9b3f377f97d8ee64fbfca9d376950e1c0424ff31ee0079967efde`, equal to `git show v0.152.3:scripts/pod-attention.py` in `bborbe/claude-supervisor`. Change set: `scripts/pod-attention.py`, `CHANGELOG.md`.

## v0.20.0

- feat: publish a permission gate raised by an A2A turn to the attention store as a `permission`-class item and block the turn until the operator answers it there, while a gate raised by a `/prompt` turn keeps resolving through the pod's own `/permission` route — `pkg/permission` adds a `Gate` that shells out to the already-installed `pod-attention.py` poster (so the store token is read from the pod's environment at decision time and never baked into the image) and a `Decider` that routes on `claudelib.PermissionRequest.Source` and hands every non-A2A request to the existing `interactive.PermissionRegistry` unchanged; every poster outcome — an unparsable response, a non-zero exit, a refusal and the 15-minute deadline — denies, so nothing on the A2A path resolves to allow without a verdict the poster read. `github.com/bborbe/agent` is bumped to v0.101.0 for `PermissionRequest.Source`.

- test: prove the interactive path is unchanged by the A2A gate — `pkg/permission`'s specs now drive the production routing (`NewDecider` over a real `interactive.NewPermissionRegistry()` and a real `NewGate`) for a `/prompt` request and for a request with an empty `Source`, asserting the pair that a broken implementation cannot satisfy together: the request reaches the registry and a marker-writing poster shim never runs, checked over a 100 ms window and again after cancellation; `main_internal_test.go` serves the pod's own `GET /permission` end to end and asserts the pending `/prompt` gate is listed with its `tool_name` while the body names no attention-store host.

- docs: record the attention store's contract in `docs/attention-store.md` — its classes and the `answer_mechanism` that distinguishes them, the `permission` class's verbatim release rule (`state == "answered"` and `decision in {allow, deny}` and a non-empty `resolved_by`, so a board click cannot release a gate while `answered-attribution.py`'s withdrawn `resolved_by` requirement governs the `message` class instead), `dedup_key` keying, the three poll terminals and why `NOT_OPERATOR_ANSWERED:` reads as `OPEN`, the open-only list versus `/api/1.0/attention/history`, the runtime-only `POD_ATTENTION_STORE_URL`/`POD_ATTENTION_TOKEN` auth seam, and the fail-open-never-fail-allow rule — linked from `README.md`'s Service mode section.

- fix: make `agent/scripts/vault-set-section.sh` report success after a successful write, because the helper's exit code contradicted its own output — the `EXIT` trap was armed inside `main` with the two `mktemp` paths declared `local`, and an `EXIT` trap fires when the *script* exits, after `main` has returned and those locals are gone, so under `set -u` the trap's `"$tmp_src"` raised `tmp_src: unbound variable` and the process exited 1 *after* the POST had already succeeded and printed `{"ok":true}`, which meant a worker told to report the helper's result verbatim read a correct write as a failure and could retry or fall back to the hand-built whole-file POST this helper exists to replace, while the trap died before its `rm -f` and leaked both files on every invocation; the paths are now hoisted to script scope and removed by a `cleanup` function armed at top level, so cleanup runs on every exit path, and `agent/scripts/vault-set-section_test.sh` gains a process-level case that reproduces the false failure and is now run by `make precommit`, superseding the v0.19.1 note that recorded that suite as hand-run only.

## v0.19.2

- fix: sync golangci-lint to v2.14.0 and retire the standalone `errcheck`/`gosec` Make targets, so `make precommit` runs green on Go 1.27.2 and dark-factory's daemon preflight can start in this repo again — v2.13.1's bundled errcheck cannot read Go 1.27.2 export data (`export data version 5 is greater than maximum supported version 4`), so the `lint` target failed on the host toolchain; the standalone `errcheck@v1.20.0` and `gosec@v2.26.1` targets failed for the same reason, and golangci-lint already runs both linters, with the exclusions those targets carried still applied by the `std-error-handling` preset in `.golangci.yml`.

## v0.19.1

- fix: make a pod's vault write a read-modify-write, because a write had no such protocol — the POST body was model-generated text, so a single write destroyed a vault task file: sections duplicated, one section replaced wholesale, and the file left truncated mid-sentence. `agent/.claude/CLAUDE.md` § Vault now defines a write as GET → modify a local copy → POST the whole file and states outright that a write replaces the whole file and that anything omitted is destroyed, and three helpers under `agent/scripts/` — `vault-read.sh`, `vault-write.sh` and `vault-set-section.sh` — make that protocol the easy path, the section helper touching exactly one named section and failing loudly on an ambiguous heading rather than guessing; `agent/scripts/vault-set-section_test.sh` is run only by hand and is not yet wired into `make precommit`.

## v0.19.0

- feat: give the pod a build toolchain, so a cluster worker can run a source repository's own `make check` — the runtime stage was plain `alpine` with no `go`, so every prerequisite of that check failed with `command not found` (`lint`, `vet`, `errcheck`, `vulncheck`, `osv-scanner` and `gosec` are all `go run …`), and `trivy` was absent as a binary too. `go` is **copied from the existing `golang:1.27.1` build stage** rather than `apk add`-ed, so the pod's toolchain is the same version the binary is built with: this repo's own `Makefile.precommit` records 1.27.2 as not adoptable here, because `errcheck` v1.20.0 — the newest release — cannot read its export data and the check chain stops. `GOTOOLCHAIN=local` stops Go fetching a different one at run time, which would reintroduce exactly the version that pin avoids. `jq`, `make` and `util-linux` (`column`, for `vulncheck`'s failure path) join the apk set; `gcompat` supplies the glibc shim `trivy`'s release binary needs on musl; and `trivy` is pinned and asserted with `trivy --version` **at build time**, so a binary that installs but cannot execute fails the build rather than surfacing later as an environment-caused non-zero exit that reads like a finding. ⚠️ This is the **shared** image — every pod running `bborbe/agent-claude` gains the toolchain, not only `claude-interactive`. The change is additive: no package or binary is removed.
- feat: require the worker to clone the repo its task names — `## Source repositories` said a `git clone` *could* obtain a token automatically, which reads as permission rather than as a step, so a worker asked to review a repository answered *"repository not found in working directory"* with the plumbing present and unused. The section now states the clone as **required**, names the destination `/agent/<repo>` and says why (`/agent` is where the worker's own `Read`/`Write`/`Bash` tools operate, so a tree outside it is not one it can edit), and rejects the two substitutions that would otherwise pass for success: reporting a named repository as missing without having attempted the clone, and satisfying a repo task by quoting a file's contents from the vault or memory — reading a file is not having a tree to build in.

## v0.18.0

- feat: bump `github.com/bborbe/agent` to v0.100.0, so the served A2A Agent Card advertises streaming — the library's frozen `docs/interactive-service.md` contract previously disclaimed the SDK's SSE route (`that inherited method is not part of this contract`), and the card was the faithful encoding of that contract: `newAgentCard` set `Capabilities: a2a.AgentCapabilities{}`, whose zero value serialises both fields `false`, so a conforming client read `"streaming": false` and never tried a route that in fact worked. The contract now claims `SendStreamingMessage` and `interactive/a2a.go` sets `Capabilities: a2a.AgentCapabilities{Streaming: true}`, so the served card carries `"streaming": true`; `pushNotifications` stays `false` and is still disclaimed, as are task lookup, cancellation, push-configuration management and the extended card. No code changes in this repository — the card is built inside the library — and no exported API changed, so the one-line `require` bump is the whole change.

## v0.17.2

- fix: tell the worker to send the vault gateway headers — `git-rest` refuses every `/api/v1/*` request without `X-Gateway-Initator` (`500`) and `X-Gateway-Secret` (`401`), so the `## Vault` route added in v0.16.0 could not read or write a single file: the instruction said only to `curl` the service, and a pod that followed it saw `header 'X-Gateway-Initator' missing` and had no way to learn otherwise. `## Vault` now names both headers, records that the spelling `Initator` is deliberate, and states which refusal means what — including that a `401` is what a secret that never reached the process looks like, which is the likeliest cause and is not repairable from inside a task — plus that `/readiness` answering `200` beside a file call answering `401` is the expected split rather than a contradiction. `## Forbidden`'s no-exfiltration rule gains the single named exception that makes the route possible: that one header value goes to `vault-obsidian-personal:9090` and nowhere else. ⚠️ This instruction alone does not make the route work: `GATEWAY_SECRET` must also be forwarded into the Claude CLI child, because the library's fixed env allowlist drops it otherwise.

## v0.17.1

- fix: forward the GitHub App credential to the Claude CLI child, so a cluster worker can actually push — the pod's own environment carries `GITHUB_APP_ID`, `GITHUB_APP_INSTALLATION_ID` and `GITHUB_APP_PEM`, but `github.com/bborbe/agent` replaces the child environment with a fixed allowlist (`HOME`, `PATH`, `USER`, `TZ`, `ZONEINFO`, `TMPDIR`, `LANG`, `LC_ALL`), so none of the three reached the CLI or the `git` a worker runs, and `git-credential-github-app` failed with `GITHUB_APP_ID is unset or empty` — a push that could not succeed, from a pod whose own environment plainly held the credential. All three now ride `ClaudeRunnerConfig.Env`, the library's documented final layer over that allowlist and the same escape hatch the attention-store vars already use. `GITHUB_APP_PEM` is `display:"length"`, so the startup log names the field and reports its length but never the key.

- fix: point `git` at the credential helper by absolute path instead of by name — the v0.17.0 line wrote `credential.https://github.com.helper git-credential-github-app`, and `git` prepends `git-credential-` to every value that is not an absolute path, so it looked up `git-credential-git-credential-github-app`, warned that the helper was not found, and fell back to a username prompt — which fails in a pod that has no terminal. A `claude-interactive` pod could therefore clone a public repository but never push one. The image's own acceptance check missed it because it read the stored value back (`git config --get-all …helper` prints the name) instead of resolving it, so it passed green against an unreachable helper. The value is now `/usr/local/bin/git-credential-github-app`, which `git` uses verbatim, and the build asserts `test -x` on the configured value, so an image whose helper is missing or misnamed cannot be built at all. The credential still never lands in a remote URL, a config file, a credentials file or a command line.

## v0.17.0

- feat: install the `git-credential-github-app` helper in the `agent-claude` image and point `git` at it at build time — `scripts/git_credential_github_app.py` is copied to `/usr/local/bin/git-credential-github-app`, chmodded `0755`, and a `git config --system credential.https://github.com.helper git-credential-github-app` line wires it for `github.com` over HTTPS, so a `claude-interactive` pod can clone, commit and push a source repository with the installation token minted from `GITHUB_APP_ID`, `GITHUB_APP_INSTALLATION_ID` and the `GITHUB_APP_PEM` and handed to `git` over the credential-helper protocol on stdin/stdout — never written to a remote URL, a config file, a credentials file or a command line. The wiring is build-time rather than runtime because a worker is forbidden from modifying system config, so a worker that forgets to set anything up fails loudly rather than operating unauthenticated-but-seemingly-fine. This completes the pair the binary-only predecessors began — `git` in v0.14.0 and `openssl` in v0.15.0 — with the prod Secret and apply remaining a separate deployment step.

## v0.16.0

- feat: point the agent's vault instructions at the deployed `git-rest` service instead of a clone — the `## Vault` section of `agent/.claude/CLAUDE.md` now teaches `GET` / `POST` / `DELETE` on `http://vault-obsidian-personal:9090/api/v1/files/<path>`, because that service holds the git credential and commits and pushes on every write, so a `{"ok":true}` is already on the vault's remote. The previous text told the agent to clone the vault and push it itself, which this pod cannot do: it holds no vault credential and the ruling is that it never will, so the instruction described an operation that could only fail. `## Forbidden` gains exactly one named exception for that host — the cluster-DNS and private-IP ban holds everywhere else.

## v0.15.1

- docs: repoint the `docs/creating-claude-agents.md` CRD example at the live registry — `docker.quant.benjamin-borbe.de:443` is decommissioned (404), so the example now reads `docker.prod.nuke.benjamin-borbe.de:443`.

## v0.15.0

- feat: install `openssl` in the `agent-claude` image — the `alpine` stage's `apk --no-cache add` line gains the binary so a `claude-interactive` pod can sign a JWT with an RS256 private key and print the signature. A GitHub App installation token is minted by signing a JWT with the App's private key and exchanging it at `POST /app/installations/<id>/access_tokens`, and every step of that exchange except the signature was already possible in the pod, which carries `curl` and `python3`; the image shipped no tool that could sign one, so the pod could not produce the signature even though it could perform the exchange. This is the binary alone — no credential, no key, no token-minting script and no git change — so a pod can sign before any credential exists, and the increment that wires a credential is a separate change


## v0.14.0

- feat: install `git` in the `agent-claude` image — the `alpine` stage's `apk --no-cache add` line gains the binary so a `claude-interactive` pod can clone a public repository into a directory under `/agent` and read it with its own `Read`/`Grep`/`Bash` tools. The image shipped no `git` at all, so the pod could not clone or read any repository: a credential would not have helped, because there was nothing to authenticate with. This is the binary alone — no credential, no push and no helper script — so a pod can read a public repository before any authentication exists, and the clone lands in the container's writable layer and is deliberately not persisted; the increment that authenticates over HTTPS is a separate change


## v0.13.1

- fix: bump `golang.org/x/net` to v0.60.0, with its `x/crypto`, `x/mod`, `x/sync`, `x/sys`, `x/term` and `x/text` transitives — the third gate behind the same required check, and the one that showed the earlier suppressions were aimed at the wrong layer. `trivy` reports these findings under **CVE** ids (`CVE-2026-97032`, `CVE-2026-78659`, `CVE-2026-78660`, `CVE-2026-78663`), not the `GO-` ids govulncheck uses, so the ids added to `.trivyignore` never matched them; the correct fix was the patch trivy itself named, `v0.58.0 → 0.60.0`. ⚠️ This is a **library** bump, not a toolchain bump, and the distinction is load-bearing: `go` stays at 1.27.1, because the `errcheck`/`golangci-lint` breakage that blocked the Go bump comes from the *toolchain* reading 1.27.2 export data, and a library bump touches none of that. Verified locally: `make lint` 0 issues, `make trivy` 0 vulnerabilities, `make osv-scanner` 0 packages affected with no unused ignores. Five of the thirteen advisories in `VULNCHECK_IGNORE` also carry an `x/net` line, but this bump does **not** retire them there — govulncheck reports each against the 1.27.1 stdlib as well, which was confirmed by removing them and watching `vulncheck` go red

- fix: bump `OSV_SCANNER_VERSION` to v2.6.0, which clears the second failure blocking the same required check — `panic: unexpected expr: *ast.KeyValueExpr`. Root-caused in a sibling session's PR #37, and credited here rather than absorbed silently: osv-scanner v2.3.1 pins `golang.org/x/tools v0.38.0`, whose SSA builder panics on a composite literal that keys a **promoted** struct field — a form Go 1.27 allows and the Linux stdlib uses at `internal/poll/splice_linux.go` (`&splicePipe{rfd: …, wfd: …}`). That file is GOOS-gated, so the panic fires only on Linux CI and every local macOS run of the same pinned version looks clean — which is exactly why it read as environment-specific until the gate was found. v2.4.0 is the first release carrying the fix; v2.6.0 is latest. ⚠️ `.osv-scanner.toml` is pruned to the five advisories v2.6.0 actually reports, because an entry that does not fire comes back as an unused ignore — the list is what the scan needs, not a mirror of `VULNCHECK_IGNORE`. The three containerd entries it used to carry no longer fire and were dropped with it

- fix: ignore the 13 `GO-2026-6599`…`GO-2026-6617` advisories that turned `make vulncheck` red on 2026-10-09, because their only fix is not adoptable in this repo. Every one of the 13 is fixed by Go 1.27.2, and moving to 1.27.2 breaks the check chain: `errcheck` dies with *"package sort without types was imported"* (export data version 5 > maximum supported 4) and `golangci-lint` needs ≥ v2.14.0 to read 1.27.2 export data. `golangci-lint` can move; `errcheck` cannot — v1.20.0 is its newest release, so no version reads 1.27.2 and the chain is stuck. The bump was tried and reverted rather than shipped half-working. The findings are not from this repo's code: they were published 2026-10-08T22:31Z, seven hours *after* master's last green run, and `go.mod` was untouched, so every open branch went red at once and master follows on its next run. It blocks more than a normal red check — `vulncheck` is one of the two required status checks on `master`, so while it is red no pull request in the repo can merge, whatever it changes. ⚠️ These are reachable stdlib `net/http` and `x/net` HTTP/2 paths, not unreachable transitives, so this is a suppression of live surface and not a free one. It is one line, reversible, and the comment above `VULNCHECK_IGNORE` names the exit condition: drop the ids and bump `go.mod` as soon as `errcheck` ships a Go 1.27.2-compatible release


## v0.13.0

- feat: teach the agent guardrails where a vault checkout lives and how to write to it — a new `## Vault` section in `agent/.claude/CLAUDE.md` states the `/agent/repos/<owner>/<repo>` convention (supplied by the deployment, not created by the agent), clone-on-demand, and the write policy: writes go to `master` because a vault's readers all read `master`, so an unmerged write is invisible to every one of them; `git pull --rebase` immediately before every push; on a rejected push re-read the remote version of the conflicted file, re-apply the intended change and retry once; on a second failure abort the push and raise the question to the operator rather than resolving it. It also forbids committing conflict markers into a vault file — an aborted push is the correct outcome — and excludes the daily note (`60 Periodic Notes/Daily/`), a vault's highest-collision file, which no task requires. Three rules harden the same path, all from the first review: the second failure runs `git rebase --abort` rather than leaving the checkout mid-rebase; `git push --force` is forbidden outright, because a vault has other writers and a force-push discards their work; and a credential must never be written into the checkout — not the remote URL, `.netrc`, `.git/config` or a committed file — since `No secret exfiltration` bans printing, logging and transmitting, not persisting to disk. ⚠️ One clause in `## Forbidden` is widened in the same change: public internet is now allowed for **the task's own repository remotes** as well as documentation and research, because a vault clone and push are neither. Nothing else is narrowed or relaxed — the ban on internal domains, cluster DNS and private IPs is untouched, the vault checkout is named as a designated output path rather than widening `## Data`, and **no vault is named**, so the image stays a template and the deployment names the checkout.


## v0.12.1

- fix: forward `POD_ATTENTION_STORE_URL` and `POD_ATTENTION_TOKEN` into the Claude child's environment — the pod's own env carries both, but the library replaces the child environment with a fixed allowlist (`HOME,PATH,USER,TZ,…`), so the poster running inside a turn never saw them and fell back to `http://localhost:18080`, where nothing listens inside a pod. The two names now ride `buildClaudeEnv`'s map, which the library applies as its final env layer — the seam `README.md` § Claude subprocess env allowlist already prescribes for exactly this case, so no `bborbe/agent` change is needed and no shared-library allowlist is widened. The failure is silent in the direction that matters: a turn that never needs the store completes normally, so the gap stays invisible until the first turn that must reach it. ⚠️ The token is read from the pod environment at runtime (`POD_ATTENTION_TOKEN` via a `secretRef`), so no credential becomes a literal in a CR or manifest; it is marked `display:"length"` and never reaches the startup log. Both names are omitted when unset, leaving a laptop run's child environment unchanged


## v0.12.0

- feat: ship the pod-side attention poster in the image — `scripts/pod-attention.py` and the sibling it loads by path, `scripts/answered-attribution.py`, are vendored verbatim from `bborbe/claude-supervisor` `scripts/` and copied to `/usr/local/bin/`, and `python3` joins the `alpine` stage's `apk add` because both are Python scripts and the image carried no interpreter. The poster is not a single file: it imports its sibling relative to its own directory (`_HERE`), so a copy that brings only the poster dies at import — before `argparse` runs, meaning even `--help` fails rather than degrading — which is why both are shipped and why a future sibling must be added here too. Until now the `claude-interactive` pod had no route by which to raise a question or a permission gate: the poster lived only in the supervisor plugin, which this image does not install, and nothing else in the pod spoke the attention store's protocol. The gap is silent in the direction that matters — a pod can serve a whole turn without ever needing a gate, so a missing poster stays invisible until the first turn that does, which is precisely the turn that then cannot reach the operator. `python3` is added to the `alpine` stage rather than to the final one, because the final `FROM alpine` resolves to that named stage — so the interpreter is installed where the runtime already is, not into a layer the image never copies from. The poster is baked in rather than fetched at runtime: a pod that pulled it over the network would depend on an egress path and an unpinned version, and could change behaviour under a running container. ⚠️ The copy is not a link — re-vendor it when the upstream script changes, or the pod keeps posting with an older protocol


## v0.11.1

- fix: bump `github.com/bborbe/agent` to v0.99.1 — the release evaluates the interactive service's session size limit (`interactive.DefaultMaxSessions`, 8) when a session is created as well as on the 30-second sweep, so a burst of callers arriving inside one window can no longer overshoot the maximum and grow the `claude-interactive` container until the kernel kills it; v0.99.0 enforced the limit only on the sweep, which left exactly that window open, because a session that keeps serving turns is never idle and the sweep only runs on its tick. No source change accompanies the bump: no shipped exported signature moved, so `main.go`'s `interactive.NewServiceWithPermissions` call site compiles unchanged. The same sessions are held and the same least recently used ones are dropped — what changed is when the bound is evaluated, not which sessions are kept


## v0.11.0

- feat: bump `github.com/bborbe/agent` to v0.99.0 and pass `interactive.DefaultMaxSessions` (8) as the interactive service's maximum session count — the release makes the constructors take a final `maxSessions` and enforce it on the allocation path, closing and dropping the least recently used conversation to make room; idle eviction alone bounded accumulation but not concurrency, because a session that keeps serving turns is never idle, so many simultaneous callers still grew the container until the kernel killed it. The deployment states the library default explicitly, and a non-positive value would be normalised back to it with a warning rather than disabling the limit. A caller returning after its conversation was dropped still gets a working session that has started over rather than an error, and the `claude-interactive` container's memory is now bounded by how many sessions are held at once, not only by how long they accumulate

## v0.10.0

- feat: bump `github.com/bborbe/agent` to v0.98.0 and pass `interactive.DefaultSessionIdleTimeout` (15 minutes) as the interactive service's session idle period — the release makes the constructors take a `sessionIdleTimeout` and evict a session that has gone that long without serving a turn, closing its conversation and dropping it from the cache; the deployment states the library default explicitly, and a non-positive value would be normalised back to it rather than disabling eviction. A caller returning after a long pause now gets a working session whose conversation has been rebuilt rather than the previous one, and the `claude-interactive` container's memory is bounded instead of growing with every distinct session id it has served

## v0.9.3

- fix: the `CLAUDE_ENV` and `ENV_CONTEXT` bags are no longer printed with their values by the startup configuration log — either can carry a credential (`ANTHROPIC_AUTH_TOKEN` is read from `CLAUDE_ENV` when the dedicated field is empty), and both were logged verbatim; each now renders as its sorted key names only, so the log still shows which variables a pod received

## v0.9.2

- fix: bump `github.com/bborbe/agent` to v0.97.1 — the interactive HTTP service now builds its server with a ten-minute `libhttp.ServerOptions.WriteTimeout` instead of the thirty-second `github.com/bborbe/http` default, so a turn that outlives thirty seconds can still write its answer instead of losing it to a write deadline that expired while the handler was still running (observed as `502 Bad Gateway`)

## v0.9.1

- fix: the Anthropic auth token is no longer printed in plaintext by the startup configuration log — `display:"password"` is not a value the argument printer honours, so the token fell through to the default branch and was logged verbatim; it now uses `display:"length"`, matching `INTERACTIVE_AUTH_TOKEN` and the Sentry fields

## v0.9.0

- feat: bump `github.com/bborbe/agent` to v0.97.0 (also pulls in the v0.96.1 result-deliverer fix that keeps an in-process-advanced phase across saves) and name the deployed agent in the A2A Agent Card — the card now advertises the value of `A2A_AGENT_NAME` instead of the shared library default, supplied through `interactive.CardConfig` alongside the public URL, and a service agent refuses to start without `A2A_AGENT_NAME` rather than advertising a generic name

## v0.8.0

- feat: bump `github.com/bborbe/agent` to v0.96.0 and wire the A2A public address — a service agent now serves the A2A Agent Card at `/.well-known/agent-card.json` and the A2A JSON-RPC endpoint at `/a2a`, and it refuses to start without `A2A_PUBLIC_URL` rather than advertising an empty or container-local endpoint; the address is bound through the `application` argument struct (not read from the environment ad hoc) and is passed to `interactive.NewServiceWithPermissions` as the advertised public URL, never derived from `LISTEN`; the task-routed job path is unchanged and does not need the address

## v0.7.0

- feat: a service agent publishes its own cluster liveness — every 20 seconds it stamps one entry per session it has served within the last 90 seconds into the `claude-worker-heartbeats` ConfigMap (key: the session id, value: `{"refreshedAt": "<RFC3339>"}`), so the cluster liveness reader in `bborbe/claude-supervisor` returns a live cluster worker while it is served and stops returning it within 60 seconds of its last refresh, and a session's first entry is stamped the moment it is served; the write merges into the ConfigMap's existing data, a failing write is logged without taking prompt serving down, and the pod's own namespace is resolved from the service-account mount rather than configured
- feat: add `pkg/heartbeat` — an `ActivityRecorder` that remembers recently-served session ids within a 90s idle cutoff, a `ConfigMapWriter` that read-modify-writes one `refreshedAt` entry per session into the `claude-worker-heartbeats` ConfigMap so a write merges with other writers' keys instead of replacing them, a `Publisher` that re-stamps active sessions every 20s and logs-and-continues on a failed write, and a `NewObservingSessionFactory` decorator that records a session id when its `Prompt` returns; nothing is wired into the running service yet

## v0.6.0

- feat: the interactive service now requires a bearer token on every gated route — a service agent refuses to start without `INTERACTIVE_AUTH_TOKEN` instead of serving its prompt-intake and permission routes unauthenticated; the task-routed job path is unchanged and does not need the token; the token is delivered as a runtime-only pod secret and its value is redacted from the startup config log
- chore: update github.com/bborbe/agent to v0.94.0 — the library adds the required `auth` parameter to `interactive.NewService` and `interactive.NewServiceWithPermissions` and the bearer-token gate that consumes it

## v0.5.0

- chore: update github.com/bborbe/agent to v0.93.1 — the library now passes `--permission-mode manual` to the Claude session process whenever a decider is wired. Without it the CLI ran in its default `auto` mode, which approves a tool invocation without asking, so the decider was never consulted and `GET /permission` stayed empty however many turns ran. With the flag a tool call outside the allow set pauses the turn and appears on the endpoint, which is what the service mode exists to expose.

## v0.4.0

- feat: wire the service mode to the permission endpoint — `factory.CreateClaudeSessionFactory` takes the caller's `interactive.PermissionRegistry` and passes it where it previously passed a literal `nil`, and `runService` constructs one registry and hands the same instance to both the session factory and `interactive.NewServiceWithPermissions`, so a turn that pauses on a tool permission is observable on `GET /permission` and releasable by `POST /permission`
- chore: update github.com/bborbe/agent to v0.93.0 — pulls in the permission registry, the `NewServiceWithPermissions` constructor and the `/permission` routes

## v0.3.0

- feat: `agent-claude` gains a service mode — with `AGENT_TYPE=service` the binary serves readiness, metrics and prompt intake on `LISTEN` (default `:9090`) via the shared `github.com/bborbe/agent/interactive` service instead of running one task and exiting, holding one conversation per session id; the task-routed job path is unchanged
- feat: add `factory.AgentTypeService` (the `AGENT_TYPE` value the executor stamps from a service Config's `spec.type`) and `factory.CreateClaudeSessionFactory`
- fix: `TASK_CONTENT` is no longer required at argument-parse time and `TASK_ID` is a plain `string` — a service agent carries neither, and `TaskIdentifier.Validate` rejected the empty id before the pod could reach the service branch
- chore: update github.com/bborbe/agent to v0.92.0 — pulls in the `interactive` service and the Claude streaming session
- chore: pin `@anthropic-ai/claude-code` to `2.1.286` in `Dockerfile` so the stream-json protocol the session implementation speaks cannot change under the image at build time
- fix: depguard's `github.com/bborbe/argument` deny rule now matches v1 exactly (`$` suffix). Prefix matching also denied `github.com/bborbe/argument/v2` — the package its own description says to use — so any file importing it failed `make lint`

## v0.2.6

- chore: update github.com/bborbe/agent to v0.89.0 — pulls github.com/bborbe/errors to v1.6.1, github.com/bborbe/kafka to v1.25.16 and github.com/bborbe/vault-cli to v0.126.3
- chore: exclude `k8s.io/kube-openapi v0.0.0-20260904170622-9ab3195f2a72` — it pulls `sigs.k8s.io/structured-merge-diff/v7`, which collides with the `v6` the k8s v0.37.0 stack uses and fails to compile in `k8s.io/apimachinery@v0.37.0`

## v0.2.5

- fix: `make build` refuses to stamp a version onto a tree that is not that version's tag (`check-version-tag`, escape hatch `ALLOW_UNTAGGED_BUILD=1`). `VERSION` defaults to the newest tag repo-wide, so an operator-run build from an untagged or older tree silently republishes under the newest tag. The guard compares `git describe --exact-match HEAD` against `$(VERSION)` and exits non-zero on mismatch.

## v0.2.4

- chore: update Go to 1.27.1 and github.com/bborbe/agent to v0.87.1, github.com/bborbe/kafka to v1.25.13, github.com/bborbe/sentry to v1.10.1, github.com/bborbe/service to v1.10.13, github.com/bborbe/time to v1.27.14, github.com/bborbe/vault-cli to v0.122.4

## v0.2.3

- fix: update `golang.org/x/crypto` to v0.56.0 — clears the vulnerability gate that blocked this repo's CI
- fix: `Dockerfile` `ARG DOCKER_REGISTRY` default now points at `docker.prod.nuke.benjamin-borbe.de:443` instead of the decommissioned `docker.quant.benjamin-borbe.de:443`. Inert in CI (which passes `DOCKER_REGISTRY` explicitly) but a bare local `docker build` silently targeted a dead host

## v0.2.2

- chore: update github.com/bborbe/agent to v0.85.1, github.com/bborbe/cqrs to v0.6.10, github.com/bborbe/kafka to v1.25.11, github.com/bborbe/vault-cli to v0.121.0

## v0.2.1

- chore: update github.com/bborbe/agent to v0.85.0, github.com/bborbe/cqrs to v0.6.9, github.com/bborbe/errors to v1.6.0, github.com/bborbe/kafka to v1.25.10, github.com/bborbe/sentry to v1.10.0, github.com/bborbe/service to v1.10.10, github.com/bborbe/time to v1.27.11, github.com/bborbe/vault-cli to v0.118.4, github.com/onsi/gomega to v1.43.0

## v0.2.0

- feat: opt into `autoMerge.trivial` for mechanically-trivial update PRs

## v0.1.8

- chore: update github.com/bborbe/agent to v0.83.1, github.com/bborbe/cqrs to v0.6.8, github.com/bborbe/errors to v1.5.21, github.com/bborbe/kafka to v1.25.9, github.com/bborbe/sentry to v1.9.27, github.com/bborbe/service to v1.10.9, github.com/bborbe/time to v1.27.10, github.com/bborbe/vault-cli to v0.116.2

## v0.1.7

- chore: update Go to 1.27.0

## v0.1.6

- exclude no-fix docker/containerd advisories in checker config (GO-2026-4883/4887/5064/5338/5622/5932 v1 no-fix)
## v0.1.5

- fix: remove vestigial `include ../../common.env` from `cmd/run-task/Makefile` — leftover monorepo path that broke the recursive `make apply` sweep

## v0.1.4

- update Go to 1.26.6 and update dependencies (fixes GO-2026-6179, GO-2026-6180 in golang.org/x/mod)

## v0.1.3

- chore: update Go to 1.26.5, update dependencies, fix GO-2026-5841 in github.com/klauspost/compress

## v0.1.2

- fix(deps): bump x/text v0.39.0 (CVE-2026-56852) + Go 1.26.5 (GO-2026-5856); suppress unreachable/unfixable transitive CVEs (containerd, x/crypto/openpgp)

## v0.1.1

- refactor: converge build to bborbe/kafka-topic-reader publish-only model — make buca publishes docker.io/bborbe/agent-claude:$(VERSION); deploy machinery removed.

## v0.1.0

- feat: adopt cqrs v0.6.0 / agent v0.72.0 explicit `base.TopicPrefix`; add optional `TopicPrefix` config (`env TOPIC_PREFIX`) for Kafka result topic naming — empty means unprefixed topics (Octopus per-stage clusters), non-empty preserves `develop`/`master` names (quant)
- chore: bump `github.com/bborbe/agent` v0.70.0 → v0.72.0, `github.com/bborbe/cqrs` v0.5.2 → v0.6.0
