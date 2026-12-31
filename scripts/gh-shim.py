#!/usr/bin/env python3
"""Count GitHub API calls made through `gh` at the exec boundary and retry a
rate-limited read-only call with a bounded wait.

The Claude child invokes the stock `gh` binary through its Bash tool, so the
only interception point is the `gh` binary path in the image. This shim is
installed as `/usr/local/bin/gh`; the stock binary lives beside it as
`/usr/local/bin/gh-real`.

Every API-spending invocation appends one line per attempt to a spool file
(default `/tmp/gh-api-calls.log`, override with `GH_API_CALLS_SPOOL` for tests)
and the Go binary reads that spool when `/metrics` is scraped or pushed:

  call <bucket> <success|error>
  rate_limited <bucket> <primary|secondary|unclassified>
  retry <bucket> <wait>

`retry` lines are ignored by the collector; they record each retry wait.

Non-API subcommands (`auth setup-git`, `config`, `help`, ...) write nothing.
The bucket is derived from the subcommand arguments, never from a response
header: `search`, `graphql` or `core`. A failed invocation whose stderr mentions
a rate limit or HTTP 429 also records a `rate_limited` line.

Retry rule: the shim retries a rate-limited invocation in two classes only:

- read-only commands: read-only `gh` subcommands and `gh api` GET requests;
- repeatable changes: commands that set a state rather than add something, so a
  second run sets the same state or is a no-op — `gh pr merge` (gh skips the
  merge on an already-merged PR and exits 0), `gh pr ready`, `gh pr close`,
  `gh pr reopen`, `gh pr edit`, `gh issue edit`, `gh issue close`,
  `gh issue reopen` — except `close`/`reopen` with a `--comment` flag, which
  posts a comment before the state change and would duplicate it,
  `pr merge`/`pr close` with `--delete-branch` (`-d`), where a retry on an
  already-merged/closed PR exits 0 without deleting the branch, and
  `pr edit`/`issue edit` with `--add-reviewer`/`--add-assignee`, which add a
  request/notification.

Every other command runs exactly once: commands that add something
(`gh pr create`, `gh pr comment`, `gh pr review`, `gh release create`/`upload`,
`gh workflow run`, `gh run rerun`, `gh issue create`, ...), `gh api` with a
non-GET method and `gh api graphql`, because a multi-request CLI command may
already have applied an earlier request before a later one hits the limit, so a
second run can create a duplicate. Streaming commands (`gh run watch`,
`gh pr checks --watch`) and large-output read-only commands (`gh pr diff`,
`gh run view --log`) also run once and stream stdout through unbuffered, so live
output keeps working and memory stays bounded; a retryable command's stdout is
captured so a retry discards the failed attempt's output, and stdin is captured and replayed only
when the arguments ask gh to read it (`--input -`, `--body-file -` / `-F -`, or
a `gh api -F` field whose value is `@-` or `key=@-`), leaving stdin inherited
otherwise.

Retries are bounded by GH_RETRY_MAX_ATTEMPTS (3 total attempts: the initial call
plus 2 retries) and GH_RETRY_MAX_WAIT_SECONDS (30 s; a single wait never exceeds
it), the same limits as `ghRetryMaxAttempts` / `ghRetryMaxWait` in
`bborbe/github-update-go-agent@v0.31.1`. The wait follows a `Retry-After` or
`X-RateLimit-Reset` time reported on stderr (capped at the maximum wait), else
GH_RETRY_DEFAULT_WAIT_SECONDS (5 s).

The shim never imposes a timeout on the real binary (long-running commands such
as `gh run watch` must keep working) and forwards SIGINT/SIGTERM so an
interrupted Claude child terminates `gh` and exits with its status. SIGINT and
SIGTERM also end a wait between attempts immediately, with the signal's status.
"""

import os
import re
import signal
import subprocess
import sys
import time

DEFAULT_REAL_BIN = "/usr/local/bin/gh-real"
DEFAULT_SPOOL_PATH = "/tmp/gh-api-calls.log"

# Retry bounds, the same limits as ghRetryMaxAttempts / ghRetryMaxWait /
# ghRetryDefaultWait in bborbe/github-update-go-agent@v0.31.1.
GH_RETRY_MAX_ATTEMPTS = 3
GH_RETRY_MAX_WAIT_SECONDS = 30.0
GH_RETRY_DEFAULT_WAIT_SECONDS = 5.0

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

# Read-only subcommands by top-level command. `pr diff` and `run view --log`
# are excluded below as large-output commands that stream through unbuffered.
READ_ONLY_ACTIONS = {
    "pr": frozenset(("list", "view", "status", "checks")),
    "issue": frozenset(("list", "view", "status")),
    "run": frozenset(("list", "view")),
    "workflow": frozenset(("list", "view")),
    "release": frozenset(("list", "view")),
    "repo": frozenset(("list", "view")),
    "label": frozenset(("list",)),
    "cache": frozenset(("list",)),
    "gist": frozenset(("list", "view")),
    "secret": frozenset(("list",)),
    "variable": frozenset(("list",)),
    "project": frozenset(("list", "view", "field-list", "item-list")),
    "auth": frozenset(("status",)),
}

# State-setting subcommands by top-level command: a repeat sets the same state
# or is a no-op (gh 2.103.0: pr merge on a MERGED PR skips the merge and exits 0;
# pr ready on a ready PR, pr/issue close on a closed item, pr/issue reopen on an
# open item print a warning and exit 0; pr/issue edit set the same fields).
# close/reopen with --comment is excluded: the comment is posted before the
# state change and a retry would duplicate it.
REPEATABLE_ACTIONS = {
    "pr": frozenset(("merge", "ready", "close", "reopen", "edit")),
    "issue": frozenset(("edit", "close", "reopen")),
}

# Wait formats GitHub reports on gh's stderr, mirroring ghRetryAfterPattern and
# ghRateLimitResetPattern in bborbe/github-update-go-agent pkg/gh_retry.go.
RETRY_AFTER_PATTERN = re.compile(
    r"retry[- ]after[:= ]+([0-9]+(?:\.[0-9]+)?(?:ns|us|µs|ms|s|m|h)|[0-9]+)",
    re.IGNORECASE,
)
RATE_LIMIT_RESET_PATTERN = re.compile(r"x-ratelimit-reset[:= ]+([0-9]+)", re.IGNORECASE)
WAIT_DURATION_PATTERN = re.compile(r"([0-9]+(?:\.[0-9]+)?)(ns|us|µs|ms|s|m|h)", re.IGNORECASE)
WAIT_DURATION_UNITS = {
    "ns": 1e-9,
    "us": 1e-6,
    "µs": 1e-6,
    "ms": 1e-3,
    "s": 1.0,
    "m": 60.0,
    "h": 3600.0,
}


class _SignalInterrupt(Exception):
    """Raised when SIGINT/SIGTERM arrives while no child process is running."""

    def __init__(self, signum):
        super().__init__(signum)
        self.signum = signum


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


def _api_endpoint(args):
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
    return endpoint


def _classify_api(args):
    path = _api_endpoint(args)
    path = path[1:] if path.startswith("/") else path
    if path.startswith("search/"):
        return "search"
    if path == "graphql":
        return "graphql"
    return "core"


def _api_method(args):
    """Return the HTTP method `gh api` will send (GET, POST, ...)."""
    method = None
    has_body = False
    index = 0
    while index < len(args):
        arg = args[index]
        if arg in ("-X", "--method"):
            if index + 1 < len(args):
                method = args[index + 1].upper()
            index += 2
            continue
        if arg.startswith("--method="):
            method = arg.split("=", 1)[1].upper()
            index += 1
            continue
        if arg.startswith("-X") and len(arg) > 2:
            method = arg[2:].upper()
            index += 1
            continue
        if arg in ("-f", "--raw-field", "-F", "--field", "--input"):
            has_body = True
            index += 2
            continue
        if (
            arg.startswith("--raw-field=")
            or arg.startswith("--field=")
            or arg.startswith("--input=")
            or (arg.startswith("-f") and len(arg) > 2)
            or (arg.startswith("-F") and len(arg) > 2)
        ):
            has_body = True
        index += 1
    if method is not None:
        return method
    return "POST" if has_body else "GET"


def _api_is_retryable(args):
    endpoint = _api_endpoint(args)
    path = endpoint[1:] if endpoint.startswith("/") else endpoint
    if path == "graphql":
        return False
    return _api_method(args) == "GET"


def _has_comment_flag(args):
    """Return True when a close/reopen invocation carries a --comment flag.

    Handles `--comment value`, `--comment=value`, `-c value`, `-cVALUE` and a
    combined shorthand cluster such as `-dc value` (delete-branch + comment).
    """
    index = 0
    while index < len(args):
        arg = args[index]
        if arg in ("--comment", "-c"):
            return True
        if arg.startswith("--comment="):
            return True
        if arg.startswith("-") and not arg.startswith("--") and len(arg) > 1:
            cluster = arg[1:]
            if "c" in cluster:
                return True
            if cluster in ("R", "r") and index + 1 < len(args):
                index += 2
                continue
        if arg in ("-R", "--repo", "-r", "--reason", "--duplicate-of"):
            index += 2
            continue
        index += 1
    return False


def _has_additive_edit_flag(args):
    """Return True for edit flags that add/notify rather than set state."""
    for arg in args:
        if arg in ("--add-reviewer", "--add-assignee"):
            return True
        if arg.startswith("--add-reviewer=") or arg.startswith("--add-assignee="):
            return True
    return False


def _has_bool_flag(args, long_name, short_name):
    """Return True when a boolean flag (long, short or combined shorthand) is set."""
    for arg in args:
        if arg == "--" + long_name or arg.startswith("--" + long_name + "="):
            return True
        if arg == "-" + short_name:
            return True
        if arg.startswith("-") and not arg.startswith("--") and len(arg) > 1:
            if short_name in arg[1:]:
                return True
    return False


def _is_retryable(args):
    """Return True when repeating this invocation cannot repeat a side effect."""
    remaining = _strip_leading_global_flags(args)
    if not remaining:
        return False
    subcommand = remaining[0]
    if subcommand in ("search", "status"):
        return True
    if subcommand == "api":
        return _api_is_retryable(remaining[1:])
    if len(remaining) < 2:
        return False
    action = remaining[1]
    rest = remaining[2:]
    if action in READ_ONLY_ACTIONS.get(subcommand, ()):
        if subcommand == "pr" and action == "checks":
            for arg in rest:
                if (
                    arg in ("--watch", "-w")
                    or arg.startswith("--watch=")
                    or arg.startswith("-w=")
                ):
                    return False
        if subcommand == "run" and action == "view":
            for arg in rest:
                if (
                    arg in ("--log", "--log-failed")
                    or arg.startswith("--log=")
                    or arg.startswith("--log-failed=")
                ):
                    return False
        return True
    if action in REPEATABLE_ACTIONS.get(subcommand, ()):
        if action in ("close", "reopen") and _has_comment_flag(rest):
            return False
        if action == "edit" and _has_additive_edit_flag(rest):
            return False
        # --delete-branch makes pr merge/close non-repeatable: a retry on an
        # already-merged/closed PR exits 0 without deleting the branch, so the
        # cleanup is silently skipped. Keep those invocations one-shot.
        if (
            subcommand == "pr"
            and action in ("merge", "close")
            and _has_bool_flag(rest, "delete-branch", "d")
        ):
            return False
        return True
    return False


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


def _parse_wait_value(value):
    """Parse a Go duration ("30s") or a whole-second count ("30") into seconds."""
    try:
        return float(value), True
    except ValueError:
        pass
    match = WAIT_DURATION_PATTERN.fullmatch(value)
    if not match:
        return 0.0, False
    return float(match.group(1)) * WAIT_DURATION_UNITS[match.group(2).lower()], True


def _rate_limit_wait(stderr_text, now):
    """Return the wait GitHub reported on stderr, if any: Retry-After, else reset delta."""
    text = stderr_text.lower()
    match = RETRY_AFTER_PATTERN.search(text)
    if match:
        wait, ok = _parse_wait_value(match.group(1))
        if ok:
            return wait, True
    match = RATE_LIMIT_RESET_PATTERN.search(text)
    if match:
        return float(int(match.group(1))) - now, True
    return 0.0, False


def _retry_wait(stderr_text, now=None):
    """Return the wait between attempts: reported wait capped, else the default."""
    if now is None:
        now = time.time()
    wait, ok = _rate_limit_wait(stderr_text, now)
    if not ok or wait <= 0:
        return GH_RETRY_DEFAULT_WAIT_SECONDS
    if wait > GH_RETRY_MAX_WAIT_SECONDS:
        return GH_RETRY_MAX_WAIT_SECONDS
    return wait


def _format_wait(seconds):
    if seconds >= 1 and float(seconds).is_integer():
        return "%ds" % int(seconds)
    if seconds >= 1:
        return "%gs" % seconds
    return "%gms" % (seconds * 1000.0)


def _reads_stdin(args):
    """Return True only when the arguments tell gh to read stdin.

    The stock gh leaves stdin alone otherwise, so reading it eagerly would eat a
    caller's input: a `while read n; do gh pr view "$n"; done` loop would end
    after the first item, and an open pipe nobody closes would block the shim
    before gh starts. Read stdin only for the flags that mean stdin:
    `--input -`, `--body-file -` / `-F -` (pr edit, pr merge, issue edit, ...),
    and for `gh api` a `-F`/`--field` value that is exactly `@-` (or `key=@-`).
    """
    remaining = _strip_leading_global_flags(args)
    if not remaining:
        return False
    if remaining[0] == "api":
        return _api_reads_stdin(remaining[1:])
    return _common_reads_stdin(remaining[1:])


def _common_reads_stdin(args):
    index = 0
    while index < len(args):
        arg = args[index]
        if arg in ("--input", "--body-file", "-F"):
            if index + 1 < len(args) and args[index + 1] == "-":
                return True
            index += 2
            continue
        if arg in ("--input=-", "--body-file=-", "-F-", "-F=-"):
            return True
        index += 1
    return False


def _field_value_reads_stdin(value):
    """Return True when a gh api -F/--field value is `@-` or `key=@-`.

    Only the value part after the first `=` counts, and it must be exactly
    `@-`: a literal field value ending in `@-` (e.g. `key=foo@-`) does not read
    stdin.
    """
    if "=" in value:
        value = value.split("=", 1)[1]
    return value == "@-"


def _api_reads_stdin(args):
    index = 0
    while index < len(args):
        arg = args[index]
        if arg == "--input":
            if index + 1 < len(args) and args[index + 1] == "-":
                return True
            index += 2
            continue
        if arg == "--input=-":
            return True
        if arg in ("-F", "--field"):
            if index + 1 < len(args) and _field_value_reads_stdin(args[index + 1]):
                return True
            index += 2
            continue
        if arg.startswith("--field=") and _field_value_reads_stdin(arg.split("=", 1)[1]):
            return True
        if arg.startswith("-F") and len(arg) > 2:
            value = arg[2:]
            if value.startswith("="):
                value = value[1:]
            if _field_value_reads_stdin(value):
                return True
        index += 1
    return False


def _read_stdin_bytes():
    """Read stdin once so every retry sees the same bytes; None leaves it inherited."""
    stdin = sys.stdin
    if stdin is None:
        return None
    try:
        if stdin.isatty():
            return None
        return stdin.buffer.read()
    except (AttributeError, OSError, ValueError):
        return None


def _write_bytes(stream, data):
    if not data:
        return
    try:
        stream.buffer.write(data)
        stream.buffer.flush()
    except (AttributeError, OSError):
        pass


def _run_passthrough(real_bin, args, bucket, spool_path):
    """Run a non-retryable command once: stdout inherited, stderr captured for counting."""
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
    outcome = "success" if proc.returncode == 0 else "error"
    _record(spool_path, "call %s %s\n" % (bucket, outcome))
    if proc.returncode != 0 and _is_rate_limited(stderr_text):
        _record(spool_path, "rate_limited %s %s\n" % (bucket, _rate_limit_class(stderr_text)))
    return exit_code


def _block_signals():
    """Block SIGINT/SIGTERM across Popen + active['proc'] assignment; None if unsupported."""
    if not hasattr(signal, "pthread_sigmask"):
        return None
    return signal.pthread_sigmask(signal.SIG_BLOCK, (signal.SIGINT, signal.SIGTERM))


def _restore_signals(mask):
    if mask is not None:
        signal.pthread_sigmask(signal.SIG_SETMASK, mask)


def _run_retryable(real_bin, args, bucket, spool_path):
    """Run a retryable command with the bounded rate-limit retry."""
    active = {"proc": None}

    def forward_signal(signum, _frame):
        proc = active["proc"]
        if proc is not None:
            try:
                proc.send_signal(signum)
            except OSError:
                pass
            return
        raise _SignalInterrupt(signum)

    stdout_bytes = b""
    stderr_bytes = b""
    exit_code = 0
    try:
        for sig in (signal.SIGINT, signal.SIGTERM):
            signal.signal(sig, forward_signal)
        stdin_bytes = _read_stdin_bytes() if _reads_stdin(args) else None
        for attempt in range(1, GH_RETRY_MAX_ATTEMPTS + 1):
            # Block SIGINT/SIGTERM across Popen and the active['proc'] assignment:
            # a signal delivered between the fork and the assignment would raise
            # _SignalInterrupt with the child already spawned and orphan it.
            old_mask = _block_signals()
            try:
                proc = subprocess.Popen(
                    [real_bin] + args,
                    stdin=subprocess.PIPE if stdin_bytes is not None else None,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE,
                )
                active["proc"] = proc
            except OSError as exc:
                sys.stderr.write("gh shim: cannot execute %s: %s\n" % (real_bin, exc))
                return 127
            finally:
                _restore_signals(old_mask)
            out, err = proc.communicate(input=stdin_bytes)
            active["proc"] = None
            stdout_bytes = out or b""
            stderr_bytes = err or b""
            exit_code = _exit_code(proc.returncode)
            stderr_text = stderr_bytes.decode("utf-8", errors="replace") if stderr_bytes else ""
            outcome = "success" if proc.returncode == 0 else "error"
            _record(spool_path, "call %s %s\n" % (bucket, outcome))
            limited = proc.returncode != 0 and _is_rate_limited(stderr_text)
            if limited:
                _record(
                    spool_path,
                    "rate_limited %s %s\n" % (bucket, _rate_limit_class(stderr_text)),
                )
            if not limited or attempt == GH_RETRY_MAX_ATTEMPTS:
                break
            wait = _retry_wait(stderr_text)
            _record(spool_path, "retry %s %s\n" % (bucket, _format_wait(wait)))
            time.sleep(wait)
        _write_bytes(sys.stdout, stdout_bytes)
        _write_bytes(sys.stderr, stderr_bytes)
    except _SignalInterrupt as exc:
        return _exit_code(-exc.signum)
    return exit_code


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

    spool_path = os.environ.get("GH_API_CALLS_SPOOL") or DEFAULT_SPOOL_PATH
    if _is_retryable(args):
        return _run_retryable(real_bin, args, bucket, spool_path)
    return _run_passthrough(real_bin, args, bucket, spool_path)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
