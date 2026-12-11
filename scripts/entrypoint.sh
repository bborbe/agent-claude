#!/bin/sh
# Container entrypoint: mint GH_TOKEN from the GitHub App credential when one is
# present, then hand over to /main unchanged.
#
# WHY THIS EXISTS
# The image ships `gh` so an agent can drive GitHub without a bespoke client.
# `gh` authenticates from GH_TOKEN (or a hosts file), and neither existed: the
# App PEM was wired only into `git` through the credential helper, so `gh` would
# have run unauthenticated and every call would have failed 401. The token is
# minted here, once per container, from the SAME credential and the SAME code
# path `git` uses.
#
# WHY IT DEGRADES INSTEAD OF FAILING
# This is a shared image: most agents carry no GitHub App at all, and their
# `GITHUB_APP_*` vars are simply unset. A hard failure here would take down
# every agent that has no App credential. So the mint is attempted only when all
# three vars are present, and any failure leaves GH_TOKEN unset rather than
# aborting the container — the agent still starts, and `gh` still reports its own
# auth error if it is actually invoked.
#
# ⚠️ The token expires after one hour. That is longer than any single agent
# phase, and a job that outlives it fails on `gh` with a 401 rather than silently
# acting as a stale identity. Re-minting per invocation is deliberately not done
# here: `gh` reads the variable once at process start, so a wrapper would have to
# intercept every call, and the expiry would still be bounded by the phase.
set -eu

if [ -n "${GITHUB_APP_ID:-}" ] && [ -n "${GITHUB_APP_INSTALLATION_ID:-}" ] && [ -n "${GITHUB_APP_PEM:-}" ]; then
	# The helper's stderr is kept and printed on failure rather than discarded:
	# "GITHUB_APP_ID is unset" and "GitHub rejected the JWT (HTTP 401)" are the
	# difference between a misconfigured pod and a transient API failure, and the
	# mint runs once per container, so a silent failure costs the pod its gh
	# credential for its whole life. The helper never writes the token to stderr,
	# so forwarding it cannot leak the credential.
	if token=$(/usr/local/bin/gh-token 2>/tmp/gh-token.err) && [ -n "$token" ]; then
		GH_TOKEN="$token"
		export GH_TOKEN
	else
		echo "entrypoint: gh-token produced no token — continuing without GH_TOKEN" >&2
		cat /tmp/gh-token.err >&2 2>/dev/null || true
	fi
	rm -f /tmp/gh-token.err
fi

# ── pod-local claude-wrapper ─────────────────────────────────────────────────
# When CLAUDE_WRAPPER_URL is set, the agent routes its task-mode Claude child
# through a wrapper daemon instead of exec'ing `claude` itself. The daemon is
# started here.
#
# ⚠️ The listen address is DERIVED from CLAUDE_WRAPPER_URL, never taken from a
# second knob. Two independent values could disagree, and the failure is silent
# in the worst place: the health gate would pass on the listen address while
# every turn failed against the URL the agent actually dials.
#
# A wrapper that never becomes healthy aborts the container rather than starting
# an agent whose every turn would fail against a dead daemon.
if [ -n "${CLAUDE_WRAPPER_URL:-}" ]; then
	listen="${CLAUDE_WRAPPER_URL#*://}"   # strip the scheme
	listen="${listen%%/*}"                # strip any path
	state_dir="${CLAUDE_WRAPPER_STATE_DIR:-/tmp/claude-wrapper-state}"
	mkdir -p "$state_dir"
	# The Mac-fleet ticks (vault probe, flagged tick, fleet pusher) are opt-out and
	# meaningless in a job pod; disabling them keeps the daemon to the one job
	# this image needs — spawning and supervising the child.
	/usr/local/bin/claude-wrapper \
		-listen "$listen" \
		-state-dir "$state_dir" \
		-vault-probe-interval 0 \
		-flagged-tick-interval 0 \
		-fleet-pusher-interval 0 &
	wrapper_pid=$!
	i=0
	until curl -fsS "http://${listen}/healthz" >/dev/null 2>&1; do
		i=$((i + 1))
		if [ "$i" -ge 100 ]; then
			echo "entrypoint: claude-wrapper did not become healthy on ${listen}" >&2
			kill "$wrapper_pid" 2>/dev/null || true
			exit 1
		fi
		sleep 0.1
	done
	echo "entrypoint: claude-wrapper listening on ${listen}"
fi

exec /main "$@"
