// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package githubapimetrics_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/bborbe/agent-claude/pkg/githubapimetrics"
)

var _ = Describe("gh shim", func() {
	const shimPath = "../../scripts/gh-shim.py"

	var (
		tempDir   string
		spoolPath string
	)

	BeforeEach(func() {
		tempDir = GinkgoT().TempDir()
		spoolPath = filepath.Join(tempDir, "spool.log")
	})

	writeStub := func(name, body string) string {
		path := filepath.Join(tempDir, name)
		Expect(os.WriteFile(path, []byte(body), 0o755)).To(Succeed())
		return path
	}

	shimEnv := func(realBin, spool string) []string {
		env := []string{}
		for _, entry := range os.Environ() {
			if strings.HasPrefix(entry, "GH_API_CALLS_SPOOL=") ||
				strings.HasPrefix(entry, "GH_REAL_BIN=") {
				continue
			}
			env = append(env, entry)
		}
		if realBin != "" {
			env = append(env, "GH_REAL_BIN="+realBin)
		}
		if spool != "" {
			env = append(env, "GH_API_CALLS_SPOOL="+spool)
		}
		return env
	}

	runShimWithStdin := func(realBin, spool, stdin string, args ...string) (string, string, int) {
		cmd := exec.Command("python3", append([]string{shimPath}, args...)...)
		cmd.Env = shimEnv(realBin, spool)
		cmd.Stdin = strings.NewReader(stdin)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		exitCode := 0
		if err != nil {
			exitErr, ok := err.(*exec.ExitError)
			Expect(ok).To(BeTrue(), "unexpected error: %v", err)
			exitCode = exitErr.ExitCode()
		}
		return stdout.String(), stderr.String(), exitCode
	}

	runShim := func(realBin, spool string, args ...string) (string, string, int) {
		return runShimWithStdin(realBin, spool, "", args...)
	}

	readSpool := func(path string) string {
		content, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			return ""
		}
		Expect(err).NotTo(HaveOccurred())
		return string(content)
	}

	Context("with a succeeding real binary", func() {
		var realBin string

		BeforeEach(func() {
			realBin = writeStub(
				"gh-real",
				"#!/bin/sh\necho hello-out\necho hello-err >&2\nexit 0\n",
			)
		})

		It("records pr list as core success and passes stdio through", func() {
			stdout, stderr, code := runShim(realBin, spoolPath, "pr", "list")
			Expect(code).To(Equal(0))
			Expect(stdout).To(ContainSubstring("hello-out"))
			Expect(stderr).To(ContainSubstring("hello-err"))
			Expect(readSpool(spoolPath)).To(Equal("call core success\n"))
		})

		It("records -R owner/repo pr list as core success", func() {
			_, _, code := runShim(realBin, spoolPath, "-R", "owner/repo", "pr", "list")
			Expect(code).To(Equal(0))
			Expect(readSpool(spoolPath)).To(Equal("call core success\n"))
		})

		It("records api -X POST /search/issues as search success", func() {
			_, _, code := runShim(
				realBin,
				spoolPath,
				"api",
				"-X",
				"POST",
				"/search/issues",
			)
			Expect(code).To(Equal(0))
			Expect(readSpool(spoolPath)).To(Equal("call search success\n"))
		})

		It("records api graphql as graphql success", func() {
			_, _, code := runShim(realBin, spoolPath, "api", "graphql")
			Expect(code).To(Equal(0))
			Expect(readSpool(spoolPath)).To(Equal("call graphql success\n"))
		})

		It("records nothing for auth setup-git", func() {
			_, _, code := runShim(realBin, spoolPath, "auth", "setup-git")
			Expect(code).To(Equal(0))
			Expect(readSpool(spoolPath)).To(BeEmpty())
		})
	})

	Context("with a failing real binary", func() {
		It("records core error plus rate_limited when stderr mentions the rate limit", func() {
			realBin := writeStub(
				"gh-real",
				"#!/bin/sh\necho 'API rate limit exceeded' >&2\nexit 1\n",
			)
			stdout, stderr, code := runShim(realBin, spoolPath, "pr", "comment", "1", "--body", "x")
			Expect(code).To(Equal(1))
			Expect(stdout).To(BeEmpty())
			Expect(stderr).To(ContainSubstring("API rate limit exceeded"))
			Expect(readSpool(spoolPath)).To(Equal(
				"call core error\nrate_limited core primary\n",
			))
		})

		It("classifies a secondary rate limit from the stderr wording", func() {
			realBin := writeStub(
				"gh-real",
				"#!/bin/sh\necho 'You have exceeded a secondary rate limit' >&2\nexit 1\n",
			)
			_, _, code := runShim(realBin, spoolPath, "pr", "comment", "1", "--body", "x")
			Expect(code).To(Equal(1))
			Expect(readSpool(spoolPath)).To(Equal(
				"call core error\nrate_limited core secondary\n",
			))
		})

		It("records only core error for a non-rate-limit failure", func() {
			realBin := writeStub("gh-real", "#!/bin/sh\necho boom >&2\nexit 42\n")
			_, _, code := runShim(realBin, spoolPath, "pr", "list")
			Expect(code).To(Equal(42))
			Expect(readSpool(spoolPath)).To(Equal("call core error\n"))
		})

		It("matches HTTP 429 and status code 429", func() {
			for index, message := range []string{"HTTP 429 Too Many Requests", "status code 429"} {
				spool := filepath.Join(tempDir, "spool-429-"+string(rune('a'+index))+".log")
				realBin := writeStub(
					"gh-real-429",
					"#!/bin/sh\necho '"+message+"' >&2\nexit 1\n",
				)
				_, _, code := runShim(realBin, spool, "pr", "comment", "1", "--body", "x")
				Expect(code).To(Equal(1))
				Expect(readSpool(spool)).To(Equal(
					"call core error\nrate_limited core unclassified\n",
				))
			}
		})
	})

	Context("failure modes", func() {
		It("exits 127 without a traceback when the real binary is missing", func() {
			missing := filepath.Join(tempDir, "does-not-exist")
			_, stderr, code := runShim(missing, spoolPath, "pr", "list")
			Expect(code).To(Equal(127))
			Expect(stderr).To(ContainSubstring("not found"))
			Expect(stderr).NotTo(ContainSubstring("Traceback"))
			Expect(readSpool(spoolPath)).To(BeEmpty())
		})

		It("keeps the real exit code and output when the spool path is unwritable", func() {
			realBin := writeStub(
				"gh-real",
				"#!/bin/sh\necho hello-out\necho hello-err >&2\nexit 7\n",
			)
			unwritable := filepath.Join(tempDir, "missing-dir", "spool.log")
			stdout, stderr, code := runShim(realBin, unwritable, "pr", "list")
			Expect(code).To(Equal(7))
			Expect(stdout).To(ContainSubstring("hello-out"))
			Expect(stderr).To(ContainSubstring("hello-err"))
		})
	})

	Context("spool format boundary", func() {
		It("feeds the shim spool into NewCollector", func() {
			realBin := writeStub(
				"gh-real",
				"#!/bin/sh\necho ok\nexit 0\n",
			)
			_, _, code := runShim(realBin, spoolPath, "pr", "list")
			Expect(code).To(Equal(0))
			_, _, code = runShim(realBin, spoolPath, "api", "/search/issues")
			Expect(code).To(Equal(0))
			_, _, code = runShim(realBin, spoolPath, "api", "graphql")
			Expect(code).To(Equal(0))

			registry := prometheus.NewRegistry()
			Expect(registry.Register(
				githubapimetrics.NewCollector("svc", "123", "clu", spoolPath),
			)).To(Succeed())
			families, err := registry.Gather()
			Expect(err).NotTo(HaveOccurred())
			values := map[string]float64{}
			for _, family := range families {
				if family.GetName() != "github_api_calls_total" {
					continue
				}
				for _, metric := range family.GetMetric() {
					labels := map[string]string{}
					for _, label := range metric.GetLabel() {
						labels[label.GetName()] = label.GetValue()
					}
					values[labels["bucket"]+"/"+labels["outcome"]] = metric.GetCounter().
						GetValue()
				}
			}
			Expect(values["core/success"]).To(Equal(1.0))
			Expect(values["search/success"]).To(Equal(1.0))
			Expect(values["graphql/success"]).To(Equal(1.0))
			Expect(values["core/error"]).To(Equal(0.0))
		})
	})

	Context("default spool path boundary", func() {
		It("writes to the path the collector reads by default", func() {
			const defaultPath = "/tmp/gh-api-calls.log"
			Expect(githubapimetrics.DefaultSpoolPath).To(Equal(defaultPath))
			_ = os.Remove(defaultPath)
			DeferCleanup(func() { _ = os.Remove(defaultPath) })

			realBin := writeStub("gh-real", "#!/bin/sh\necho ok\nexit 0\n")
			_, _, code := runShim(realBin, "", "pr", "list")
			Expect(code).To(Equal(0))
			content, err := os.ReadFile(defaultPath)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(Equal("call core success\n"))
		})
	})

	Context("rate-limit retry", func() {
		It(
			"retries a rate-limited read-only call and returns the successful attempt's output",
			func() {
				attempts := filepath.Join(tempDir, "attempts")
				marker := filepath.Join(tempDir, "marker")
				realBin := writeStub(
					"gh-real",
					fmt.Sprintf(`#!/bin/sh
echo x >> %q
if [ ! -f %q ]; then
  touch %q
  echo "HTTP 403: API rate limit exceeded for 1.2.3.4. (retry after 1ms)" >&2
  exit 1
fi
echo retried-out
echo retried-err >&2
exit 0
`, attempts, marker, marker),
				)
				stdout, stderr, code := runShim(realBin, spoolPath, "pr", "list")
				Expect(code).To(Equal(0))
				Expect(stdout).To(Equal("retried-out\n"))
				Expect(stderr).To(ContainSubstring("retried-err"))
				Expect(stderr).NotTo(ContainSubstring("API rate limit exceeded"))
				Expect(readSpool(attempts)).To(Equal("x\nx\n"))
				Expect(readSpool(spoolPath)).To(Equal(
					"call core error\nrate_limited core primary\nretry core 1ms\ncall core success\n",
				))
			},
		)

		It(
			"returns the original stderr and exit code after the last attempt on a permanent limit",
			func() {
				attempts := filepath.Join(tempDir, "attempts")
				realBin := writeStub(
					"gh-real",
					fmt.Sprintf(`#!/bin/sh
echo x >> %q
echo "HTTP 403: API rate limit exceeded for 1.2.3.4. (retry after 1ms)" >&2
exit 3
`, attempts),
				)
				stdout, stderr, code := runShim(realBin, spoolPath, "pr", "list")
				Expect(code).To(Equal(3))
				Expect(stdout).To(BeEmpty())
				Expect(stderr).To(Equal(
					"HTTP 403: API rate limit exceeded for 1.2.3.4. (retry after 1ms)\n",
				))
				Expect(readSpool(attempts)).To(Equal("x\nx\nx\n"))
				Expect(readSpool(spoolPath)).To(Equal(
					"call core error\nrate_limited core primary\nretry core 1ms\n" +
						"call core error\nrate_limited core primary\nretry core 1ms\n" +
						"call core error\nrate_limited core primary\n",
				))
			},
		)

		It("does not retry a failure that is not a rate limit", func() {
			attempts := filepath.Join(tempDir, "attempts")
			realBin := writeStub(
				"gh-real",
				fmt.Sprintf(`#!/bin/sh
echo x >> %q
echo "HTTP 404: Not Found" >&2
exit 42
`, attempts),
			)
			_, stderr, code := runShim(realBin, spoolPath, "pr", "list")
			Expect(code).To(Equal(42))
			Expect(stderr).To(Equal("HTTP 404: Not Found\n"))
			Expect(readSpool(attempts)).To(Equal("x\n"))
			Expect(readSpool(spoolPath)).To(Equal("call core error\n"))
		})

		It("follows the reported retry time in the retry log line", func() {
			marker := filepath.Join(tempDir, "marker")
			realBin := writeStub(
				"gh-real",
				fmt.Sprintf(`#!/bin/sh
if [ ! -f %q ]; then
  touch %q
  echo "HTTP 403: API rate limit exceeded (retry after 7ms)" >&2
  exit 1
fi
echo ok
exit 0
`, marker, marker),
			)
			_, _, code := runShim(realBin, spoolPath, "pr", "list")
			Expect(code).To(Equal(0))
			Expect(readSpool(spoolPath)).To(ContainSubstring("retry core 7ms\n"))
		})
	})

	Context("retry side effects and output", func() {
		It("replays the identical stdin bytes to the second attempt", func() {
			cases := [][]string{
				{"api", "-X", "GET", "--input", "-", "/repos/o/r/issues"},
				{"pr", "edit", "1", "--body-file", "-"},
				{"pr", "merge", "1", "--merge", "-F", "-"},
			}
			for index, args := range cases {
				first := filepath.Join(tempDir, fmt.Sprintf("first-stdin-%d", index))
				second := filepath.Join(tempDir, fmt.Sprintf("second-stdin-%d", index))
				marker := filepath.Join(tempDir, fmt.Sprintf("marker-stdin-%d", index))
				realBin := writeStub(
					fmt.Sprintf("gh-real-stdin-%d", index),
					fmt.Sprintf(`#!/bin/sh
if [ -f %q ]; then
  cat > %q
  echo ok
  exit 0
fi
touch %q
cat > %q
echo "HTTP 403: API rate limit exceeded (retry after 1ms)" >&2
exit 1
`, marker, second, marker, first),
				)
				stdin := "line one\nline two\n"
				stdout, _, code := runShimWithStdin(
					realBin, spoolPath, stdin, args...,
				)
				Expect(code).To(Equal(0))
				Expect(stdout).To(Equal("ok\n"))
				firstBytes, err := os.ReadFile(first)
				Expect(err).NotTo(HaveOccurred())
				secondBytes, err := os.ReadFile(second)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(firstBytes)).To(Equal(stdin))
				Expect(string(secondBytes)).To(Equal(stdin))
			}
		})

		It("leaves stdin for the caller when the command does not read it", func() {
			out := filepath.Join(tempDir, "loop-args")
			realBin := writeStub(
				"gh-real",
				fmt.Sprintf("#!/bin/sh\necho \"$@\" >> %q\necho ok\nexit 0\n", out),
			)
			shimAbs, err := filepath.Abs(shimPath)
			Expect(err).NotTo(HaveOccurred())
			cmd := exec.Command(
				"sh", "-c",
				fmt.Sprintf(
					`printf '1\n2\n3\n' | while read n; do python3 %q pr view "$n"; done`,
					shimAbs,
				),
			)
			cmd.Env = shimEnv(realBin, spoolPath)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			Expect(cmd.Run()).To(Succeed())
			Expect(readSpool(out)).To(Equal("pr view 1\npr view 2\npr view 3\n"))
			Expect(strings.Count(readSpool(spoolPath), "call core success\n")).To(Equal(3))
		})

		It("starts and finishes when stdin is an open pipe nobody closes", func() {
			realBin := writeStub("gh-real", "#!/bin/sh\necho ok\nexit 0\n")
			readEnd, writeEnd, err := os.Pipe()
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(func() {
				_ = readEnd.Close()
				_ = writeEnd.Close()
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "python3", shimPath, "pr", "view", "1")
			cmd.Env = shimEnv(realBin, spoolPath)
			cmd.Stdin = readEnd
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			Expect(cmd.Run()).To(Succeed())
			Expect(stdout.String()).To(Equal("ok\n"))
			Expect(readSpool(spoolPath)).To(Equal("call core success\n"))
		})

		It("does not mix a failed attempt's stdout into the successful output", func() {
			marker := filepath.Join(tempDir, "marker")
			realBin := writeStub(
				"gh-real",
				fmt.Sprintf(`#!/bin/sh
if [ ! -f %q ]; then
  touch %q
  echo first-attempt-noise
  echo "HTTP 403: API rate limit exceeded (retry after 1ms)" >&2
  exit 1
fi
echo success-out
exit 0
`, marker, marker),
			)
			stdout, _, code := runShim(realBin, spoolPath, "pr", "list")
			Expect(code).To(Equal(0))
			Expect(stdout).To(Equal("success-out\n"))
			Expect(stdout).NotTo(ContainSubstring("first-attempt-noise"))
		})

		It("streams a long-running command without buffering and forwards SIGTERM", func() {
			realBin := writeStub(
				"gh-real",
				"#!/bin/sh\necho first-line\nexec sleep 30\n",
			)
			cmd := exec.Command("python3", shimPath, "run", "watch")
			cmd.Env = shimEnv(realBin, spoolPath)
			stdoutPipe, err := cmd.StdoutPipe()
			Expect(err).NotTo(HaveOccurred())
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			Expect(cmd.Start()).To(Succeed())
			DeferCleanup(func() {
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
			})

			firstLine := make(chan string, 1)
			go func() {
				reader := bufio.NewReader(stdoutPipe)
				line, _ := reader.ReadString('\n')
				firstLine <- line
			}()
			var line string
			Eventually(firstLine, 5*time.Second).Should(Receive(&line))
			Expect(line).To(Equal("first-line\n"))

			Expect(cmd.Process.Signal(syscall.SIGTERM)).To(Succeed())
			waitErr := make(chan error, 1)
			go func() { waitErr <- cmd.Wait() }()
			var err2 error
			Eventually(waitErr, 5*time.Second).Should(Receive(&err2))
			exitErr, ok := err2.(*exec.ExitError)
			Expect(ok).To(BeTrue(), "unexpected error: %v", err2)
			Expect(exitErr.ExitCode()).To(Equal(143))
			Expect(readSpool(spoolPath)).To(Equal("call core error\n"))
		})

		It("runs a mutating command that adds something exactly once", func() {
			cases := [][]string{
				{"pr", "create", "--title", "t", "--body", "b"},
				{"pr", "comment", "1", "--body", "x"},
				{"pr", "close", "1", "--comment", "Superseded by #2."},
				{"pr", "close", "1", "-dc", "Superseded by #2."},
				{"pr", "merge", "1", "--merge", "--delete-branch"},
				{"pr", "edit", "1", "--add-reviewer", "alice"},
				{"pr", "diff"},
				{"run", "view", "1", "--log"},
				{"issue", "close", "1", "--comment", "Done."},
				{"api", "-X", "POST", "/repos/o/r/issues/1/comments", "-f", "body=x"},
				{"api", "graphql", "-f", "query={viewer{login}}"},
			}
			for index, args := range cases {
				attempts := filepath.Join(tempDir, fmt.Sprintf("attempts-%d", index))
				spool := filepath.Join(tempDir, fmt.Sprintf("spool-mutating-%d.log", index))
				realBin := writeStub(
					fmt.Sprintf("gh-real-mutating-%d", index),
					fmt.Sprintf(`#!/bin/sh
echo x >> %q
echo "HTTP 403: API rate limit exceeded (retry after 1ms)" >&2
exit 1
`, attempts),
				)
				_, stderr, code := runShim(realBin, spool, args...)
				Expect(code).To(Equal(1))
				Expect(stderr).To(Equal(
					"HTTP 403: API rate limit exceeded (retry after 1ms)\n",
				))
				Expect(readSpool(attempts)).To(Equal("x\n"))
				spoolContent := readSpool(spool)
				Expect(strings.Count(spoolContent, "call ")).To(Equal(1))
				Expect(strings.Count(spoolContent, "rate_limited ")).To(Equal(1))
				Expect(spoolContent).NotTo(ContainSubstring("retry "))
			}
		})

		It("retries a repeatable state change after a rate limit", func() {
			cases := [][]string{
				{"pr", "merge", "1", "--merge", "--match-head-commit", "abc"},
				{"pr", "ready", "1"},
				{"pr", "close", "1"},
				{"pr", "reopen", "1"},
				{"pr", "edit", "1", "--title", "t"},
				{"issue", "edit", "1", "--title", "t"},
				{"issue", "close", "1"},
				{"issue", "reopen", "1"},
			}
			for index, args := range cases {
				attempts := filepath.Join(tempDir, fmt.Sprintf("attempts-repeatable-%d", index))
				spool := filepath.Join(tempDir, fmt.Sprintf("spool-repeatable-%d.log", index))
				marker := filepath.Join(tempDir, fmt.Sprintf("marker-repeatable-%d", index))
				realBin := writeStub(
					fmt.Sprintf("gh-real-repeatable-%d", index),
					fmt.Sprintf(`#!/bin/sh
echo x >> %q
if [ ! -f %q ]; then
  touch %q
  echo "HTTP 403: API rate limit exceeded (retry after 1ms)" >&2
  exit 1
fi
echo ok
exit 0
`, attempts, marker, marker),
				)
				stdout, _, code := runShim(realBin, spool, args...)
				Expect(code).To(Equal(0))
				Expect(stdout).To(Equal("ok\n"))
				Expect(readSpool(attempts)).To(Equal("x\nx\n"))
				Expect(readSpool(spool)).To(ContainSubstring("retry core 1ms\n"))
			}
		})

		It("ends a wait between attempts on SIGTERM", func() {
			attempts := filepath.Join(tempDir, "attempts")
			realBin := writeStub(
				"gh-real",
				fmt.Sprintf(`#!/bin/sh
echo x >> %q
echo "HTTP 403: API rate limit exceeded (retry after 30s)" >&2
exit 1
`, attempts),
			)
			cmd := exec.Command("python3", shimPath, "pr", "list")
			cmd.Env = shimEnv(realBin, spoolPath)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			Expect(cmd.Start()).To(Succeed())
			DeferCleanup(func() {
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
			})
			Eventually(func() string { return readSpool(spoolPath) }, 5*time.Second).
				Should(ContainSubstring("retry core 30s\n"))

			start := time.Now()
			Expect(cmd.Process.Signal(syscall.SIGTERM)).To(Succeed())
			waitErr := make(chan error, 1)
			go func() { waitErr <- cmd.Wait() }()
			var err2 error
			Eventually(waitErr, 5*time.Second).Should(Receive(&err2))
			Expect(time.Since(start)).To(BeNumerically("<", 5*time.Second))
			exitErr, ok := err2.(*exec.ExitError)
			Expect(ok).To(BeTrue(), "unexpected error: %v", err2)
			Expect(exitErr.ExitCode()).To(Equal(143))
			Expect(readSpool(attempts)).To(Equal("x\n"))
			Expect(stdout.String()).To(BeEmpty())
			Expect(stderr.String()).To(BeEmpty())
		})
	})

	Context("counters", func() {
		It(
			"writes one call line per attempt and one rate_limited line per limited attempt on a retried call",
			func() {
				marker := filepath.Join(tempDir, "marker")
				realBin := writeStub(
					"gh-real",
					fmt.Sprintf(`#!/bin/sh
if [ ! -f %q ]; then
  touch %q
  echo "HTTP 403: API rate limit exceeded (retry after 1ms)" >&2
  exit 1
fi
echo ok
exit 0
`, marker, marker),
				)
				_, _, code := runShim(realBin, spoolPath, "pr", "list")
				Expect(code).To(Equal(0))
				content := readSpool(spoolPath)
				Expect(strings.Count(content, "call core error\n")).To(Equal(1))
				Expect(strings.Count(content, "call core success\n")).To(Equal(1))
				Expect(strings.Count(content, "rate_limited core primary\n")).To(Equal(1))
			},
		)

		It(
			"writes one call line per attempt and one rate_limited line per limited attempt on a permanent limit",
			func() {
				realBin := writeStub(
					"gh-real",
					"#!/bin/sh\necho 'HTTP 403: API rate limit exceeded (retry after 1ms)' >&2\nexit 1\n",
				)
				_, _, code := runShim(realBin, spoolPath, "pr", "list")
				Expect(code).To(Equal(1))
				content := readSpool(spoolPath)
				Expect(strings.Count(content, "call core error\n")).To(Equal(3))
				Expect(strings.Count(content, "rate_limited core primary\n")).To(Equal(3))
				Expect(strings.Count(content, "retry core 1ms\n")).To(Equal(2))
			},
		)
	})
})
