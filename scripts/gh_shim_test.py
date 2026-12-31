#!/usr/bin/env python3
"""Hermetic unit tests for the gh shim's retry bounds, wait parsing and retry rule.

Run: python3 -m unittest discover -s scripts -t scripts -p '*_test.py' -v
"""

import importlib.util
import os
import unittest

SHIM_PATH = os.path.join(os.path.dirname(os.path.abspath(__file__)), "gh-shim.py")


def load_shim():
    spec = importlib.util.spec_from_file_location("gh_shim", SHIM_PATH)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


shim = load_shim()


class RetryBoundsTest(unittest.TestCase):
    def test_attempt_and_wait_bounds_match_the_go_updater(self):
        self.assertEqual(shim.GH_RETRY_MAX_ATTEMPTS, 3)
        self.assertEqual(shim.GH_RETRY_MAX_WAIT_SECONDS, 30.0)
        self.assertEqual(shim.GH_RETRY_DEFAULT_WAIT_SECONDS, 5.0)

    def test_reported_retry_after_is_used(self):
        self.assertEqual(shim._retry_wait("API rate limit exceeded (retry after 2s)", 0), 2.0)
        self.assertEqual(shim._retry_wait("API rate limit exceeded (Retry-After: 7)", 0), 7.0)

    def test_reported_wait_is_capped_at_the_maximum(self):
        self.assertEqual(shim._retry_wait("API rate limit exceeded (retry after 10m)", 0), 30.0)

    def test_reset_time_delta_is_used_and_capped(self):
        now = 1_700_000_000.0
        self.assertEqual(
            shim._retry_wait(
                "HTTP 403: API rate limit exceeded (X-RateLimit-Reset: %d)" % (now + 12),
                now,
            ),
            12.0,
        )
        self.assertEqual(
            shim._retry_wait(
                "HTTP 403: API rate limit exceeded (X-RateLimit-Reset: %d)" % (now + 3600),
                now,
            ),
            30.0,
        )

    def test_default_wait_when_no_wait_or_past_reset_is_reported(self):
        self.assertEqual(shim._retry_wait("HTTP 429: Too Many Requests", 0), 5.0)
        now = 1_700_000_000.0
        self.assertEqual(
            shim._retry_wait(
                "HTTP 403: API rate limit exceeded (X-RateLimit-Reset: %d)" % (now - 5),
                now,
            ),
            5.0,
        )

    def test_wait_format_names_the_wait(self):
        self.assertEqual(shim._format_wait(1.0), "1s")
        self.assertEqual(shim._format_wait(30.0), "30s")
        self.assertEqual(shim._format_wait(0.001), "1ms")
        self.assertEqual(shim._format_wait(0.5), "500ms")


class RetryRuleTest(unittest.TestCase):
    def test_retries_read_only_commands(self):
        for args in (
            ["pr", "list"],
            ["pr", "view", "1"],
            ["pr", "checks", "1"],
            ["issue", "list"],
            ["run", "list"],
            ["run", "view", "1"],
            ["search", "issues", "--repo", "o/r"],
            ["status"],
            ["api", "/repos/o/r/issues"],
            ["api", "-X", "GET", "/repos/o/r/issues"],
            ["api", "--method=GET", "/search/issues"],
        ):
            with self.subTest(args=args):
                self.assertTrue(shim._is_retryable(args))

    def test_retries_repeatable_state_changes(self):
        for args in (
            ["pr", "merge", "1", "--merge"],
            ["pr", "merge", "-R", "o/r", "1", "--merge", "--match-head-commit", "abc"],
            ["pr", "ready", "1"],
            ["pr", "close", "1"],
            ["pr", "reopen", "1"],
            ["pr", "edit", "1", "--title", "t"],
            ["issue", "edit", "1", "--title", "t"],
            ["issue", "close", "1"],
            ["issue", "reopen", "1"],
        ):
            with self.subTest(args=args):
                self.assertTrue(shim._is_retryable(args))

    def test_does_not_retry_mutating_commands(self):
        for args in (
            ["pr", "create", "--title", "t", "--body", "b"],
            ["pr", "comment", "1", "--body", "x"],
            ["pr", "review", "1", "--approve"],
            ["issue", "create", "--title", "t"],
            ["issue", "comment", "1", "--body", "x"],
            ["release", "create", "v1"],
            ["release", "upload", "v1", "file"],
            ["run", "rerun", "1"],
            ["workflow", "run", "ci.yml"],
            ["repo", "create", "x"],
            ["api", "-X", "POST", "/repos/o/r/issues/1/comments"],
            ["api", "-XPOST", "/repos/o/r/issues/1/comments"],
            ["api", "--method", "POST", "/repos/o/r/issues/1/comments"],
            ["api", "-R", "o/r", "-X", "POST", "/repos/o/r/issues/1/comments"],
            ["api", "-f", "body=x", "/repos/o/r/issues/1/comments"],
            ["api", "graphql", "-f", "query={viewer{login}}"],
            ["api", "--method=PATCH", "/repos/o/r/issues/1"],
            ["api", "-X", "DELETE", "/repos/o/r/issues/1"],
        ):
            with self.subTest(args=args):
                self.assertFalse(shim._is_retryable(args))

    def test_does_not_retry_close_or_reopen_with_a_comment(self):
        for args in (
            ["pr", "close", "1", "--comment", "Superseded by #2."],
            ["pr", "close", "1", "-c", "Superseded by #2."],
            ["pr", "close", "1", "-cSuperseded."],
            ["pr", "close", "1", "-dc", "Superseded."],
            ["pr", "reopen", "1", "--comment", "Reopening."],
            ["issue", "close", "1", "--comment", "Done."],
            ["issue", "reopen", "1", "-c", "Still open."],
            ["issue", "close", "1", "--comment=Done."],
        ):
            with self.subTest(args=args):
                self.assertFalse(shim._is_retryable(args))

    def test_does_not_retry_delete_branch_forms(self):
        for args in (
            ["pr", "merge", "1", "--merge", "--delete-branch"],
            ["pr", "merge", "1", "--merge", "-d"],
            ["pr", "close", "1", "--delete-branch"],
            ["pr", "close", "1", "-d"],
        ):
            with self.subTest(args=args):
                self.assertFalse(shim._is_retryable(args))

    def test_does_not_retry_additive_edit_and_large_output_commands(self):
        for args in (
            ["pr", "edit", "1", "--add-reviewer", "alice"],
            ["pr", "edit", "1", "--add-reviewer=alice"],
            ["pr", "edit", "1", "--add-assignee", "bob"],
            ["issue", "edit", "1", "--add-assignee", "bob"],
            ["pr", "diff"],
            ["run", "view", "1", "--log"],
            ["run", "view", "1", "--log-failed"],
        ):
            with self.subTest(args=args):
                self.assertFalse(shim._is_retryable(args))

    def test_retries_merge_without_delete_branch(self):
        for args in (
            ["pr", "merge", "-R", "o/r", "1", "--merge", "--match-head-commit", "abc"],
            ["pr", "close", "1", "--reason", "completed"],
        ):
            with self.subTest(args=args):
                self.assertTrue(shim._is_retryable(args))

    def test_does_not_retry_streaming_commands(self):
        for args in (
            ["run", "watch"],
            ["pr", "checks", "--watch"],
            ["pr", "checks", "--watch=true"],
            ["pr", "checks", "-w"],
            ["pr", "checks", "-w=true"],
        ):
            with self.subTest(args=args):
                self.assertFalse(shim._is_retryable(args))

    def test_global_flags_do_not_change_the_rule(self):
        self.assertTrue(shim._is_retryable(["-R", "owner/repo", "pr", "list"]))
        self.assertTrue(shim._is_retryable(["-R", "owner/repo", "pr", "merge", "1"]))
        self.assertFalse(shim._is_retryable(["-R", "owner/repo", "pr", "comment", "1"]))


class StdinDetectionTest(unittest.TestCase):
    def test_reads_stdin_only_for_flags_that_mean_stdin(self):
        for args in (
            ["api", "--input", "-", "/repos/o/r/issues"],
            ["api", "--input=-", "/repos/o/r/issues"],
            ["api", "-X", "GET", "-F", "key=@-", "/repos/o/r/issues"],
            ["api", "--field", "key=@-", "/repos/o/r/issues"],
            ["api", "--field=key=@-", "/repos/o/r/issues"],
            ["api", "-Fkey=@-", "/repos/o/r/issues"],
            ["api", "-F=key=@-", "/repos/o/r/issues"],
            ["api", "-F", "@-", "/repos/o/r/issues"],
            ["pr", "edit", "1", "--body-file", "-"],
            ["pr", "edit", "1", "--body-file=-"],
            ["pr", "edit", "1", "-F", "-"],
            ["pr", "edit", "1", "-F-"],
            ["pr", "edit", "1", "-F=-"],
            ["pr", "merge", "1", "--merge", "-F", "-"],
            ["issue", "edit", "1", "--body-file", "-"],
            ["issue", "edit", "1", "-F", "-"],
        ):
            with self.subTest(args=args):
                self.assertTrue(shim._reads_stdin(args))

    def test_leaves_stdin_alone_when_no_flag_asks_for_it(self):
        for args in (
            ["pr", "view", "1"],
            ["pr", "list"],
            ["pr", "merge", "1", "--merge"],
            ["api", "-X", "GET", "/repos/o/r/issues"],
            ["api", "-F", "key=value", "/repos/o/r/issues"],
            ["api", "-F", "key=@file", "/repos/o/r/issues"],
            ["api", "-F", "key=foo@-", "/repos/o/r/issues"],
            ["pr", "edit", "1", "--body-file", "body.txt"],
            ["pr", "edit", "1", "-F", "body.txt"],
        ):
            with self.subTest(args=args):
                self.assertFalse(shim._reads_stdin(args))


if __name__ == "__main__":
    unittest.main()
