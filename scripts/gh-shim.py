#!/usr/bin/env python3
"""Count GitHub API calls made through `gh` at the exec boundary.

The Claude child invokes the stock `gh` binary through its Bash tool, so the
only interception point is the `gh` binary path in the image. This shim is
installed as `/usr/local/bin/gh`; the stock binary lives beside it as
`/usr/local/bin/gh-real`.

Every API-spending invocation appends one line to a spool file (default
`/tmp/gh-api-calls.log`, override with `GH_API_CALLS_SPOOL` for tests) and the
Go binary reads that spool when `/metrics` is scraped or pushed:

  call <bucket> <success|error>
  rate_limited <bucket> <primary|secondary|unclassified>

Non-API subcommands (`auth setup-git`, `config`, `help`, ...) write nothing.
The bucket is derived from the subcommand arguments, never from a response
header: `search`, `graphql` or `core`. A failed invocation whose stderr mentions
a rate limit or HTTP 429 also records a `rate_limited` line.

The shim never imposes a timeout on the real binary (long-running commands such
as `gh run watch` must keep working) and forwards SIGINT/SIGTERM so an
interrupted Claude child terminates `gh` and exits with its status.
"""

import os
import signal
import subprocess
import sys

DEFAULT_REAL_BIN = "/usr/local/bin/gh-real"
DEFAULT_SPOOL_PATH = "/tmp/gh-api-calls.log"

# Flags that consume the following token as their value when finding the `api`
# endpoint argument.
API_VALUE_FLAGS = frozenset(
    (
        "-X",
        "--method",
        "-H",
        "--header",
        "-f",
        "--raw-field",
        "-F",
        "--field",
        "-q",
        "--jq",
        "-t",
        "--template",
        "--input",
        "--hostname",
        "--cache",
    )
)

NON_API_SUBCOMMANDS = frozenset(
    ("config", "completion", "help", "version", "alias", "extension")
)

NON_API_AUTH_SUBCOMMANDS = frozenset(("setup-git", "login", "logout", "token"))

RATE_LIMIT_PATTERNS = ("rate limit", "http 429", "status code 429")


def classify(args):
    """Return (bucket, is_api) for the arguments after the `gh` program name."""
    for arg in args:
        if arg in ("-h", "--help"):
            return ("core", False)

    remaining = _strip_leading_global_flags(args)
    if not remaining:
        return ("core", False)

    subcommand = remaining[0]
    if subcommand == "search":
        return ("search", True)
    if subcommand == "api":
        return (_classify_api(remaining[1:]), True)
    if subcommand in NON_API_SUBCOMMANDS:
        return ("core", False)
    if subcommand == "auth":
        if len(remaining) >= 2 and remaining[1] in NON_API_AUTH_SUBCOMMANDS:
            return ("core", False)
    return ("core", True)


def _strip_leading_global_flags(args):
    index = 0
    while index < len(args):
        arg = args[index]
        if arg in ("-h", "--help", "-v", "--version"):
            return []
        if arg in ("-R", "--repo"):
            index += 2
            continue
        if arg.startswith("-R=") or arg.startswith("--repo="):
            index += 1
            continue
        return args[index:]
    return []


def _classify_api(args):
    endpoint = ""
    index = 0
    while index < len(args):
        arg = args[index]
        if arg in API_VALUE_FLAGS:
            index += 2
            continue
        if arg.startswith("-"):
            index += 1
            continue
        endpoint = arg
        break

    path = endpoint[1:] if endpoint.startswith("/") else endpoint
    if path.startswith("search/"):
        return "search"
    if path == "graphql":
        return "graphql"
    return "core"


def _record(spool_path, line):
    """Append one complete line with a single O_APPEND write; ignore failures."""
    try:
        fd = os.open(spool_path, os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o644)
        try:
            os.write(fd, line.encode("utf-8"))
        finally:
            os.close(fd)
    except OSError:
        pass


def _resolve_real_bin():
    configured = os.environ.get("GH_REAL_BIN")
    return configured if configured else DEFAULT_REAL_BIN


def _exit_code(returncode):
    # A process killed by a signal reports a negative return code; map it to the
    # shell convention (128 + signal) so the caller sees the same status.
    if returncode < 0:
        return 128 - returncode
    return returncode


def _is_rate_limited(stderr_text):
    lowered = stderr_text.lower()
    return any(pattern in lowered for pattern in RATE_LIMIT_PATTERNS)


def _rate_limit_class(stderr_text):
    """Classify the rate limit from the gh stderr text.

    The shim sees only the CLI's stderr, not the HTTP response, so it applies
    the same rule as bborbe/http ClassifyRateLimitResponse on the wording the
    CLI prints: "secondary rate limit" names secondary limiting; "API rate
    limit exceeded" names primary-quota exhaustion; anything else is
    unclassified.
    """
    lowered = stderr_text.lower()
    if "secondary rate limit" in lowered:
        return "secondary"
    if "api rate limit exceeded" in lowered:
        return "primary"
    return "unclassified"


def main(args):
    real_bin = _resolve_real_bin()
    if not os.path.exists(real_bin):
        sys.stderr.write(
            "gh shim: real gh binary not found at %s; install it as %s or set GH_REAL_BIN\n"
            % (real_bin, DEFAULT_REAL_BIN)
        )
        return 127

    bucket, is_api = classify(args)
    if not is_api:
        try:
            os.execv(real_bin, [real_bin] + args)
        except OSError as exc:
            sys.stderr.write("gh shim: cannot execute %s: %s\n" % (real_bin, exc))
            return 127

    try:
        proc = subprocess.Popen(
            [real_bin] + args,
            stdout=None,
            stderr=subprocess.PIPE,
        )
    except OSError as exc:
        sys.stderr.write("gh shim: cannot execute %s: %s\n" % (real_bin, exc))
        return 127

    def forward_signal(signum, _frame):
        try:
            proc.send_signal(signum)
        except OSError:
            pass

    for sig in (signal.SIGINT, signal.SIGTERM):
        signal.signal(sig, forward_signal)

    _stdout, stderr_bytes = proc.communicate()
    stderr_text = stderr_bytes.decode("utf-8", errors="replace") if stderr_bytes else ""
    if stderr_bytes:
        sys.stderr.buffer.write(stderr_bytes)
        sys.stderr.buffer.flush()

    exit_code = _exit_code(proc.returncode)
    spool_path = os.environ.get("GH_API_CALLS_SPOOL") or DEFAULT_SPOOL_PATH
    outcome = "success" if proc.returncode == 0 else "error"
    _record(spool_path, "call %s %s\n" % (bucket, outcome))
    if proc.returncode != 0 and _is_rate_limited(stderr_text):
        _record(spool_path, "rate_limited %s %s\n" % (bucket, _rate_limit_class(stderr_text)))
    return exit_code


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
