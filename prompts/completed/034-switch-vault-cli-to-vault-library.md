---
status: completed
summary: Switched vault domain imports to github.com/bborbe/vault/pkg/domain, bumped agent to v0.159.1, tidied modules, and added the changelog entry
execution_id: agent-claude-vault-library-exec-034-switch-vault-cli-to-vault-library
dark-factory-version: v0.201.8
created: "2026-12-25T19:59:55Z"
queued: "2026-12-25T19:59:55Z"
started: "2026-12-25T20:02:04Z"
completed: "2026-12-25T20:06:10Z"
---

# Switch vault-cli imports to github.com/bborbe/vault

<summary>
- The agent-claude code takes its shared vault types from the standalone vault library instead of the vault command-line tool
- The dependency on the agent library is bumped to the release that uses the shared vault library
- No source file imports the vault command-line tool's packages any more
- The dependency list names the new library and drops the old one
- Runtime behavior is unchanged and the existing test suite still passes
- A changelog entry records the switch
</summary>

<objective>
Move agent-claude's dependency on the vault domain types from the CLI module `github.com/bborbe/vault-cli` to the shared library `github.com/bborbe/vault`, and bump `github.com/bborbe/agent` to the release that uses the library, so agent-claude no longer depends on the CLI as a library.
</objective>

<context>
This repository has no root `CLAUDE.md` — it is gitignored and absent from the container worktree; do not rely on it. Read `docs/dod.md` for the Definition of Done. Read the coding plugin docs at `/home/node/.claude/plugins/marketplaces/coding/docs/`: `changelog-guide.md` (Unreleased placement and the required conventional prefix), `go-mod-dependency-fix-guide.md` (go get + go mod tidy), and `go-precommit.md`.
`github.com/bborbe/vault-cli/pkg/domain` (v0.209.0) and `github.com/bborbe/vault/pkg/domain` (v0.7.0) are NOT type aliases: each defines its own named types, and `TaskPhase` and `TaskStatus` are distinct types in the two modules. The files this repo uses (`task_phase.go`, `task_status.go`, `task.go`, `content.go`) are identical copies in both modules; other files in the package have diverged, which is irrelevant here because the repo uses only the task-related types and constants. The exported API (`NewPhase`, `Agent.Run`, and the `Phase.Name` field) now carries `vault/pkg/domain` types.
`github.com/bborbe/agent` is at v0.152.0, which still requires `vault-cli`; the target `v0.159.1` is the release that uses `github.com/bborbe/vault`. Bumping agent to v0.159.1 and switching this repo's import together keeps the domain types identical and lets `go mod tidy` drop `vault-cli` completely.
`go.mod` currently requires `github.com/bborbe/vault-cli v0.209.0` and `github.com/bborbe/agent v0.152.0`; the target releases are `github.com/bborbe/vault v0.7.0` and `github.com/bborbe/agent v0.159.1`.
</context>

<requirements>
1. In every Go file that imports `github.com/bborbe/vault-cli/pkg/domain`, replace the import path with `github.com/bborbe/vault/pkg/domain` (keep any existing import alias). The files are:
   - cmd/run-task/main.go
   - main.go
   - pkg/factory/factory.go
2. Run `go get github.com/bborbe/vault@v0.7.0 github.com/bborbe/agent@v0.159.1` and then `go mod tidy`, so `go.mod` requires `github.com/bborbe/vault v0.7.0` and `github.com/bborbe/agent v0.159.1` and no longer names `github.com/bborbe/vault-cli`. The agent bump also raises shared transitive dependencies (`bborbe/*`, `ginkgo`/`gomega`, `golang.org/x/*`) in `go.mod`/`go.sum`; that is expected — do not pin them back.
3. Add a `## Unreleased` section directly below the `# Changelog` preamble and above the newest `## vX.Y.Z` header (today `## v0.31.1`) in `CHANGELOG.md`, with one bullet:
   `- refactor: switch vault domain types from github.com/bborbe/vault-cli/pkg/domain to github.com/bborbe/vault/pkg/domain`
4. Before finishing, re-run the <verification> commands and confirm they pass; walk each summary bullet against the change. No new test is required: this is an import-path and dependency swap with no new behavior, and the existing suite (run by `make precommit`'s `test` target) compiles and exercises the new `vault/pkg/domain` types through `main_internal_test.go`, `pkg/factory/factory_test.go` and `cmd/run-task/main_test.go`; say so in your final message so `docs/dod.md`'s testing criterion is answered rather than reported as a blocker.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git
- Do NOT change runtime behavior and do NOT add, remove or rename any types or methods — the only code change is the `pkg/domain` import path (the exported API keeps its names and now carries `vault/pkg/domain` types; that is expected)
- Do NOT bump the version or create a tag
- Leave the pre-existing `exclude` block in `go.mod` exactly as it is — `docs/dod.md` says `go.mod` should carry no `exclude` directive, but that block predates this change; do not remove it, and if you notice the criterion, name it as pre-existing rather than reporting it as a blocker
- Do NOT run `go mod vendor`
- Do NOT hand-edit `go.mod` or `go.sum`; let `go get` and `go mod tidy` write them
- Do NOT touch any file other than the Go imports, `go.mod`, `go.sum`, and `CHANGELOG.md`
- Existing tests must still pass
</constraints>

<verification>
- `ROOTDIR=/workspace make precommit` — must pass.
- `! grep -rq 'github.com/bborbe/vault-cli' --include='*.go' .` — must succeed (no Go import left).
- `! grep -q 'github.com/bborbe/vault-cli' go.mod` — must succeed (module no longer required).
- `! grep -q 'github.com/bborbe/vault-cli' go.sum` — must succeed (go.sum cleaned).
- `grep -q 'github.com/bborbe/vault v0.7.0' go.mod` — must succeed.
- `grep -q 'github.com/bborbe/agent v0.159.1' go.mod` — must succeed.
- `grep -q '^## Unreleased' CHANGELOG.md` — must succeed.
- `awk '/^## /{sec=$0} /vault\/pkg\/domain/{print "sits under: " sec}' CHANGELOG.md` — must print `sits under: ## Unreleased`.
</verification>
