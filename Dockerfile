ARG DOCKER_REGISTRY=docker.io
FROM ${DOCKER_REGISTRY}/golang:1.27.5 AS build
ARG BUILD_GIT_VERSION=dev
ARG BUILD_GIT_COMMIT=none
ARG BUILD_DATE=unknown
COPY . /workspace
WORKDIR /workspace
# With no explicit module flag, Go uses `vendor/` when it is present and the module
# cache when it is not — which is the state of every cluster clone. `make check-go-mod`
# still vendors the local arm's tree, so a local build keeps using it.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s" -a -installsuffix cgo -o /main
# ── claude-wrapper ───────────────────────────────────────────────────────────
# The pod-local daemon a task-mode job routes its Claude child through, so the
# job's session is wrapper-hosted and its state is readable from the wrapper
# instead of inferred from a transcript.
#
# Pinned to a released tag rather than `@latest`: an unpinned fetch would let the
# wrapper's spawn protocol change under an image recorded as evidence.
#
# ⚠️ Installed from the goreleaser RELEASE ASSET, not `go install`, and both halves
# of that are load-bearing:
#   1. The wrapper's source moved into bborbe/claude-supervisor; the archived
#      bborbe/claude-wrapper repo stops at v0.94.6 and never carried the
#      `allowed_tools` spawn option this image depends on.
#   2. `go install github.com/bborbe/claude-supervisor@<any tag>` FAILS: the module
#      zip is rejected because a testdata path contains an apostrophe
#      ("invalid char '\''" — testdata/sweepgate/apostrophe/…), so the module is
#      unfetchable by the Go toolchain at every tag. Verified 2026-12-11.
# The release asset is the binary the project actually ships, and its checksum is
# verified here so the image cannot silently carry a different one. The binary is
# statically linked (goreleaser `env: CGO_ENABLED=0`).
#
# ⚠️ The version must be ≥ v0.450.3 — the tag that added `allowed_tools`. An older
# version still runs, but a switched task-mode job would have no way to carry its
# tool allowlist and, under dontAsk, would refuse every tool.
ARG CLAUDE_WRAPPER_VERSION=v0.450.5
RUN apt-get update && apt-get install -y --no-install-recommends curl ca-certificates \
 && rm -rf /var/lib/apt/lists/*
RUN set -eu; \
    base="https://github.com/bborbe/claude-supervisor/releases/download/${CLAUDE_WRAPPER_VERSION}"; \
    curl -sSfL -o /tmp/claude-wrapper_linux_amd64.tar.gz "${base}/claude-wrapper_linux_amd64.tar.gz"; \
    curl -sSfL -o /tmp/checksums.txt "${base}/checksums.txt"; \
    cd /tmp; \
    grep -F '  claude-wrapper_linux_amd64.tar.gz' checksums.txt | sha256sum -c -; \
    mkdir -p /out; \
    tar -xzf claude-wrapper_linux_amd64.tar.gz -C /out claude-wrapper; \
    test -x /out/claude-wrapper; \
    /out/claude-wrapper -h 2>&1 | grep -q -- '-state-dir'
CMD ["/bin/bash"]

FROM ${DOCKER_REGISTRY}/alpine:3.23 AS alpine
# Claude Code CLI is pinned so the stream-json protocol the interactive session
# implementation speaks cannot change under the image at build time.
# 2.1.286 is the current stable from the npm registry (`npm view @anthropic-ai/claude-code version`).
# `python3` carries the pod-side attention poster (scripts/pod-attention.py, vendored
# from bborbe/claude-supervisor). The poster is a Python script, so without an
# interpreter the image ships a file nothing can execute — and the failure surfaces
# only when a pod first tries to raise a gate, not at build time.
# `git` is installed so a `claude-interactive` pod can clone a public repository
# into a directory under `/agent` and read it with its own `Read`/`Grep`/`Bash`
# tools. This is the binary only: no credential, no push, no helper script — the
# increment that authenticates is a separate change.
# `openssl` is installed so a pod can produce an RS256 signature. A GitHub App
# installation token is obtained by signing a JWT with the App's private key,
# and the image shipped no tool that could sign one. This is the binary only:
# no credential, no key, no token-minting script — the increment that wires the
# credential is a separate change.
# `make`, `jq` and `util-linux` are the check prerequisites that are not Go: a
# repo's own `make check` needs `make` to run at all, `vulncheck` pipes through
# `jq`, and its failure path formats with `column` (util-linux — busybox has
# none). `gcompat` is the glibc shim `trivy`'s release binary needs on musl; see
# the toolchain block below. The Go toolchain and `trivy` are added there too.
RUN apk --no-cache add ca-certificates curl bash nodejs npm python3 git openssl jq make util-linux gcompat \
 && npm install -g --omit=dev --no-optional @anthropic-ai/claude-code@2.1.286 \
 && npm cache clean --force \
 && apk del npm \
 && rm -rf /root/.npm /tmp/*

FROM alpine
ARG BUILD_GIT_VERSION=dev
ARG BUILD_GIT_COMMIT=none
ARG BUILD_DATE=unknown
LABEL org.opencontainers.image.version="${BUILD_GIT_VERSION}"
COPY --from=build /main /main
# The pod-local wrapper a task-mode job talks to on loopback. It is started by
# entrypoint.sh only when CLAUDE_WRAPPER_URL is set, so an unswitched agent keeps
# today's direct `claude` exec and pays nothing for the binary.
COPY --from=build /out/claude-wrapper /usr/local/bin/claude-wrapper
RUN test -x /usr/local/bin/claude-wrapper
COPY agent/ /agent/
# The pod-side attention poster and the sibling it loads by path, vendored verbatim
# from bborbe/claude-supervisor `scripts/`. It is how a cluster worker raises a
# question or a permission gate to the operator's attention board; `python3` is
# installed in the `alpine` stage above.
# ⚠️ The poster resolves its siblings relative to its own directory (`_HERE`), so every
# file it `_load`s must sit beside it — `answered-attribution.py` today. A missing one
# fails at import, before argparse runs, so even `--help` dies rather than degrading.
# ⚠️ Copied, not linked — re-vendor both when upstream changes, or the pod posts with
# an older protocol.
COPY scripts/pod-attention.py scripts/answered-attribution.py /usr/local/bin/
RUN chmod 0755 /usr/local/bin/pod-attention.py
# The git credential helper. It mints a GitHub App installation token from the
# environment and serves the git credential-helper protocol, so `git` obtains a
# token without the credential ever reaching a remote URL, a config file or a
# command line — `git` runs the helper itself and reads the answer from its
# stdout. The executable is named exactly `git-credential-github-app` because
# that is the name `git` looks for: there is no second executable and no alias.
COPY scripts/git_credential_github_app.py /usr/local/bin/git-credential-github-app
RUN chmod 0755 /usr/local/bin/git-credential-github-app
# `gh-token` prints an installation token for GH_TOKEN, importing the minting
# functions from the helper above rather than reimplementing them — so `git` and
# `gh` cannot drift apart on how the App is exchanged. `entrypoint.sh` is what
# calls it and is why `gh` is authenticated at all; see that file for why it
# degrades instead of failing when no App credential is present.
COPY scripts/gh-token /usr/local/bin/gh-token
COPY scripts/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod 0755 /usr/local/bin/gh-token /usr/local/bin/entrypoint.sh
# Point `git` at the helper for github.com over HTTPS. This is a BUILD-time
# configuration, not a runtime one: agent/.claude/CLAUDE.md § Forbidden forbids a
# worker from modifying system config, so a worker cannot be asked to run
# `git config` itself — and a worker that forgets to set anything up cannot
# therefore operate unauthenticated-but-seemingly-fine.
#
# ⚠️ The value is the helper's ABSOLUTE PATH, and that is load-bearing. `git`
# prepends `git-credential-` to every value that is not an absolute path, so the
# obvious-looking `git-credential-github-app` resolves to
# `git-credential-git-credential-github-app` — a binary that does not exist. `git`
# then warns, falls back to a username prompt, and a non-interactive push dies.
# That is what shipped in v0.17.0, and the check that missed it read the stored
# value back (`git config --get-all …helper` prints the name) instead of resolving
# it, so it passed green against an unreachable helper. An absolute path is used
# verbatim, so the trap cannot be re-entered by editing the name.
# The `test -x` asserts the configured value really is an executable, so the image
# cannot build at all if the helper is missing or misnamed.
#
# `git` writes no credential here: /etc/gitconfig gains the helper's path only,
# and the token is minted per invocation and handed over on stdin/stdout.
RUN git config --system credential.https://github.com.helper /usr/local/bin/git-credential-github-app \
 && test -x "$(git config --get credential.https://github.com.helper)"
ENV HOME=/home/claude
RUN mkdir -p /home/claude/.claude
ENV ZONEINFO=/zoneinfo.zip
COPY --from=build /usr/local/go/lib/time/zoneinfo.zip /

# ── Source-repository build toolchain ─────────────────────────────────────────
# A cluster worker asked to carry a repo task must be able to run that repo's OWN
# `make check`. Its prerequisites are `go vet`, the three tools below
# (`golangci-lint`, `govulncheck`, `osv-scanner`) and `trivy`; `errcheck` and
# `gosec` are embedded in golangci-lint, not standalone. With no Go toolchain
# `go vet` cannot run at all, and its failure is an ENVIRONMENT failure
# (`exit 127`, `command not found`) rather than a finding. Removing that state is
# the point.
#
# ⚠️ `make check` invokes the three tools as `go run pkg@$(VERSION)` — the
# canonical Makefile does NOT consult an installed binary — so installing them
# would not remove the compile. What does is a WARM CACHE: the block below runs
# each `go run` once at BUILD time, leaving GOCACHE and GOMODCACHE populated for
# the same HOME the pod uses. A fresh pod's first `make check` is then a cache
# hit. Measured: cold 601 s (cancelled at the 10-minute write deadline) vs 70 s
# warm. ⚠️ The cache is keyed by module version, Go version, CGO_ENABLED and
# build inputs; it is warmed for `bborbe/go-skeleton`'s canonical `tools.env`
# pins, and a repo pinning a different version pays its own compile as before.
#
# ⚠️ `go` is COPIED from the build stage, NOT `apk add`-ed, and that is load-bearing.
# The build stage is `golang:1.27.5`. This repo's own `Makefile.precommit` had
# recorded 1.27.2 as **not adoptable here**: `errcheck` v1.20.0 — then the newest
# release — could not read 1.27.2 export data, so the whole check chain stopped.
# 1.27.3 is adopted on 2026-10-21 because `GO-2026-6809` fails the vulncheck gate
# for every merge while `go.mod` sits on 1.27.1, and CI's `golangci-lint` chain
# reports 0 issues on 1.27.3 — so the errcheck hold does not extend to it. Copying the
# build stage's toolchain makes the pod's Go the SAME version the binary is built
# with, and makes that constraint impossible to drift past on an unrelated `apk`
# bump. `GOTOOLCHAIN=local` stops Go downloading a different one at run time, which
# would reintroduce exactly the version this pins away from.
#
# ⚠️ This is the SHARED image: every pod running `bborbe/agent-claude` gains this
# toolchain, not only `claude-interactive`. It is additive — nothing is removed —
# and it is the operator's own ruling (attention card
# `551f0d37d721f1963523cd505de4fcd0`, 2026-10-12) to fix the class, not the instance.
COPY --from=build /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}"
ENV GOTOOLCHAIN=local

# `trivy` is not a `go run` — the repo's `trivy` target invokes the binary
# directly — and Alpine packages none, so it comes from its own release tarball. Pinned: an unpinned fetch would let the scanner change
# underneath a check whose result is recorded as evidence.
# ⚠️ `Linux-64bit` is the amd64 asset; this image is built for that platform.
# ⚠️ `trivy --version` runs at BUILD time on purpose. That binary is built against
# glibc and this stage is musl, so the failure mode to catch is "installs fine,
# cannot execute" — which would otherwise surface only when a pod first runs
# `make check`, as an environment-caused non-zero exit that reads like a finding.
# The `gcompat` package above is the shim for it; this assertion is what proves
# the shim actually worked, and it fails the build loudly if it did not.
ARG TRIVY_VERSION=0.75.0
RUN curl -sSfL "https://github.com/aquasecurity/trivy/releases/download/v${TRIVY_VERSION}/trivy_${TRIVY_VERSION}_Linux-64bit.tar.gz" \
      | tar -xz -C /usr/local/bin trivy \
 && test -x /usr/local/bin/trivy \
 && trivy --version

# ── Warm the Go build cache ───────────────────────────────────────────────────
# Runs each tool's own `go run pkg@$(VERSION)` once, exactly as `make check`
# does, so the build artifacts land in GOCACHE and the modules in GOMODCACHE —
# both under the pod's HOME. `CGO_ENABLED=0` matches what the alpine runtime
# resolves by default (no C compiler), so the cache key matches the pod's.
# Go verifies every downloaded module against the checksum DB (sum.golang.org),
# so no separate artifact checksum is needed here.
ARG GOLANGCI_LINT_VERSION=v2.14.0
ARG GOVULNCHECK_VERSION=v1.3.0
ARG OSV_SCANNER_VERSION=v2.6.0
RUN CGO_ENABLED=0 go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@${GOLANGCI_LINT_VERSION} --version \
 && CGO_ENABLED=0 go run golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION} -version \
 && CGO_ENABLED=0 go run github.com/google/osv-scanner/v2/cmd/osv-scanner@${OSV_SCANNER_VERSION} --version

# `gh` is the GitHub CLI, and it is the reason this image can drive GitHub at all
# without a bespoke client per lane. Alpine packages it, but as with `trivy` the
# release tarball is used instead: the version is then PINNED here rather than
# following whatever the base image's repo happens to carry on a rebuild, and an
# agent whose behaviour depends on a `gh` flag cannot have that flag appear or
# vanish under an unrelated `apk` bump.
#
# ⚠️ `gh --version` runs at BUILD time on purpose, for the same reason
# `trivy --version` does: it proves the binary executes on musl, not merely that
# the download landed. A tarball that extracts but cannot run would otherwise
# surface only when a pod first calls `gh`, as an environment failure that reads
# like a tooling bug. Because the shim is installed as `/usr/local/bin/gh`
# BEFORE this RUN, the final `gh --version` exercises the shim end-to-end and
# the stock binary is checked separately as `/usr/local/bin/gh-real --version`.
#
# ⚠️ The binary alone authenticates nothing. `gh-token` + `entrypoint.sh` mint
# GH_TOKEN from the App credential; without them `gh` runs unauthenticated and
# every call 401s. The two changes belong together.
#
# ⚠️ The stock binary is extracted to a temporary path and moved to
# `/usr/local/bin/gh-real`, beside the shim at `/usr/local/bin/gh`, so the two
# cannot collide and the shim can exec the real binary. `--strip-components=2`,
# not 1: the archive's members are rooted at `gh_${GH_VERSION}_linux_amd64/`,
# and the binary sits one level deeper at `.../bin/gh` — so stripping only the
# versioned root extracts it to `/tmp/bin/gh`, and the `test -x` below then
# fails and aborts the build. CI runs `make precommit`, which does not build the
# image, so nothing catches this until a release build; the assertion is what
# makes it loud then rather than at pod start.
ARG GH_VERSION=2.103.0
COPY scripts/gh-shim.py /usr/local/bin/gh
RUN chmod 0755 /usr/local/bin/gh
RUN curl -sSfL "https://github.com/cli/cli/releases/download/v${GH_VERSION}/gh_${GH_VERSION}_linux_amd64.tar.gz" \
      | tar -xz --strip-components=2 -C /tmp "gh_${GH_VERSION}_linux_amd64/bin/gh" \
 && mv /tmp/gh /usr/local/bin/gh-real \
 && test -x /usr/local/bin/gh-real \
 && /usr/local/bin/gh-real --version \
 && gh --version

ENV BUILD_GIT_VERSION=${BUILD_GIT_VERSION}
ENV BUILD_GIT_COMMIT=${BUILD_GIT_COMMIT}
ENV BUILD_DATE=${BUILD_DATE}
# The wrapper mints GH_TOKEN (when an App credential is present) and then
# `exec`s /main with the arguments below, so it adds one step and changes nothing
# else: the same binary, the same `-v=2`, the same signal handling.
ENTRYPOINT ["/usr/local/bin/entrypoint.sh", "-v=2"]
