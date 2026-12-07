---
status: completed
summary: Routed all permission requests, including A2A-source ones, to the in-process permission registry with a 900s fail-closed timeout; removed the unused attention-store gate and updated tests, changelog, and docs.
execution_id: agent-claude-gate-registry-exec-032-gate-registry-routing
dark-factory-version: v0.201.0
created: "2026-12-03T21:30:00Z"
queued: "2026-12-05T10:19:25Z"
started: "2026-12-05T10:22:19Z"
completed: "2026-12-05T10:31:45Z"
---

# Route an A2A Permission Request to the In-Process Registry

<summary>
- An A2A turn's permission request is currently decided by a decider that shells out to `scripts/pod-attention.py`, which posts to an external attention store and blocks until a deadline; nothing reads that store, so the turn stalls and the tool call is denied.
- The service already holds an in-process `interactive.PermissionRegistry` and already serves `GET /permission` (list) and `POST /permission` (resolve) against it.
- This change routes an A2A-source permission request to that same registry instead of the external gate, so the request parks in-process, is visible on `GET /permission`, and is answered by `POST /permission`.
- The turn stays in the working state while parked (no A2A final-event cancellation), and resumes on the answer.
- The external poster path is no longer used by the A2A branch; anything it leaves unused is removed, and `scripts/pod-attention.py` itself is left in place for a separate change.
- No behavior changes for a `/prompt`-raised (non-A2A) request — it already went to the registry and still does.
</summary>

<objective>
Make `permission.NewDecider` route every request — A2A-source and otherwise — to the in-process `interactive.PermissionRegistry`, so a k8s A2A worker's gated tool call parks in the registry and is answered through the existing `POST /permission` route instead of an unread external store.
</objective>

<context>
This repo's dark-factory workflow forbids direct code changes — every change goes through a prompt, which is why this is one. (`CLAUDE.md` is gitignored and is not present in the worktree the container mounts; do not rely on it.) Read `docs/dod.md` — the Definition of Done the daemon grades against. This is a single Go module; run `make` at the repo root.

Read before changing anything:
- `pkg/permission/decider.go` — the decider today: `DecidePermission` sends an A2A-source request (`request.Source == claudelib.A2APermissionSource`) to `d.gate.Decide(...)` and every other request to `d.registry.DecidePermission(...)`.
- `pkg/permission/gate.go` — the gate the A2A branch uses: it shells out to `pod-attention.py gate` and blocks on an external attention store. After this change nothing routes to it.
- `main.go` — the wiring: one `interactive.PermissionRegistry` (`permissions`) is built and passed **both** to `permission.NewDecider(permissions, <gate>)` and to `interactive.NewServiceWithPermissions(…, permissions, …)`. That shared instance is the whole mechanism: routing to it makes the gate answerable on the service's `/permission` route.
- `interactive/permission-handler.go` (in `github.com/bborbe/agent`, already a dependency) — `GET /permission` lists pending requests, `POST /permission {id, allow, message}` resolves by id. Do not modify the library. The route is served on the **same listener** as `/a2a` (one `interactive.Service.Handler()` router), so the manager reaches it at the worker's `a2a_url` host, bearer-token gated.
- `specs/in-progress/005-an-a2a-permission-gate-reaches-the-attention-store.md` — the prompted spec this change reverses: it routed the A2A gate to the external attention store. Its Goal and ACs describe the behavior being removed, so they are retired by this prompt, not satisfied by it. Do not implement anything from it; the caller moves the spec out of `in-progress`.

Why this works without a library change: `interactive.PermissionRegistry.DecidePermission` blocks on a verdict or the turn context, and `Resolve` delivers it. An A2A turn stays in the working state while it blocks (only `TASK_STATE_INPUT_REQUIRED`/terminal states are final and cancel the turn), so the answer resumes it.
</context>

<requirements>
1. **Route the A2A branch to the registry.** In `pkg/permission/decider.go`, change `DecidePermission` so it returns the registry's decision for **every** request, deleting the `request.Source != claudelib.A2APermissionSource` branch and the `d.gate.Decide(...)` arm. **Bound the wait:** wrap the registry call in a context with a deadline (`context.WithTimeout(ctx, 900*time.Second)`, matching the poster's old deadline) and return a denial (`Allow: false`) on expiry, so an unanswered gate fails closed instead of hanging until the client disconnects. The `decider` no longer needs its `gate` field; remove the field and the corresponding `gate` parameter from `NewDecider`, updating its doc comment (the decider no longer routes by source — it has one channel).

2. **Update the wiring in `main.go`.** Drop the gate argument from the `permission.NewDecider(...)` call. Remove the now-unused `permission.NewGate(...)` construction and `gateProducerID` if nothing else references them. The `permissions` registry stays exactly as it is and remains passed to both the decider and `NewServiceWithPermissions`.

3. **Delete only what becomes unused, and prove it.** If `pkg/permission/gate.go` (the `Gate` interface, `NewGate`, `gate`, `PosterPath`, `parseDecision`, `payloadFor`) is now referenced by nothing, delete it and its test. If any part is still referenced (grep the whole module, including tests and `main.go`), keep exactly that part and report which. Do **not** count `mocks/permission-gate.go` as a live reference: it is counterfeiter output generated from the `//counterfeiter:generate` directive inside `gate.go`, and `make precommit`'s `generate` target (`rm -rf mocks` then `go generate ./...`) deletes and regenerates it — with the directive gone the mock is not recreated, so `Gate`, `NewGate`, `gate`, `PosterPath`, `parseDecision` and `payloadFor` are all safe to delete. Move the package doc comment (`gate.go` lines 5–8) to `decider.go` before deleting `gate.go`: it is the package's only package comment, and `revive`'s `package-comments` rule is enabled in `.golangci.yml`. **Do not touch `scripts/pod-attention.py`** or its Dockerfile `COPY` line — the poster script's removal is a separate change.

4. **Keep the non-A2A behavior identical, and test through the real route.** A `/prompt`-raised request (empty `Source`) already reached `d.registry`; it must still reach `d.registry` with the same result. Rewrite `pkg/permission/decider_test.go`: drop the `mocks.PermissionGate` variable and every spec that references it (the gate-counter specs and the `gate.DecideCallCount()` assertions), and delete the second `Describe("Decider interactive path")` block — it drives `permission.NewGate` and calls `writePoster`, which lives in `gate_test.go` and disappears with it. Then assert both sources now resolve through the registry, and add a case proving an A2A-source request parks in the registry and is resolved through the **real** `POST /permission` route: build the service with `interactive.NewServiceWithPermissions(...)` (a fake/no-op session factory is fine), call `Handler()` with `httptest.NewRecorder`/`httptest.NewRequest` — `GET /permission` to read the parked id (from `[]PendingPermission`, field `ID`), then `POST /permission` with JSON `{"id": "<id>", "allow": true}` — and assert the parked `DecidePermission` returns allow and the id leaves the list. Do not substitute a direct `permissions.Resolve(...)` call: the JSON body tags and the 400/404 behaviour live in the library handler and are the boundary this change depends on.

5. **Add a `## Unreleased` section** at the top of `CHANGELOG.md` (create it if absent; the current top heading is `## v0.29.x`-style) with one `fix:` bullet: an A2A worker's permission gate now parks in the service's in-process permission registry and is answered via `POST /permission`, instead of posting to an external attention store with no reader.

6. **Reconcile the docs that describe the removed route.** Rewrite `README.md` lines 45–51: the A2A gate is no longer published to the attention store — it parks in the pod's own `/permission` route and is answered by `POST /permission`, exactly like a `/prompt` gate. In `docs/attention-store.md`, the statements that `pkg/permission`'s gate shells out to the poster and that the pod reaches the store "never through Go code" (lines 14–19) are now false for the permission path; update them to say the poster is used only by `pod-attention.py ask` (the `message` class), not by `pkg/permission`. Keep the rest of the store contract — classes, the `permission` release rule, read surfaces — it is still true for the `message` class. `docs/dod.md` requires the README update.

7. **Before finishing, re-run `<verification>` and confirm every command passes; then walk each `<summary>` bullet and each numbered requirement above against the change, and state in your final message which check covers each one.**
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass; `make precommit` must be green at the repo root.
- Do NOT modify `github.com/bborbe/agent` (the `interactive` package) — the registry and both routes already exist there; this is a routing change in this repo only.
- Do NOT touch `scripts/pod-attention.py`, the Dockerfile, or any manifest.
- Do NOT change `NewServiceWithPermissions` or the `permissions` instance wiring — the shared registry is the mechanism and must stay shared.
- Do NOT introduce a new environment variable, route, or credential.
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit` at the repo root — it must pass (format, generate, test, lint, license).

Then confirm the routing landed:

```
! grep -q 'A2APermissionSource' pkg/permission/decider.go    # the A2A special-case branch is gone
grep -q 'DecidePermission' pkg/permission/decider.go         # the decider still exists and routes
grep -q 'd.registry.DecidePermission' pkg/permission/decider.go
grep -q 'v0' CHANGELOG.md && awk '/^## /{sec=$0} /permission registry/{print "sits under: " sec}' CHANGELOG.md
```

The `awk` must print `sits under: ## Unreleased` (the changelog fold guard — the one check whose output, not exit code, matters). The `!`-prefixed line is an absence assertion, written that way on purpose.
</verification>
