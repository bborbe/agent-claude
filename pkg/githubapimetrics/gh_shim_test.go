// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package githubapimetrics_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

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

	runShim := func(realBin, spool string, args ...string) (string, string, int) {
		cmd := exec.Command("python3", append([]string{shimPath}, args...)...)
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
		cmd.Env = env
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
			stdout, stderr, code := runShim(realBin, spoolPath, "pr", "list")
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
			_, _, code := runShim(realBin, spoolPath, "pr", "list")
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
				_, _, code := runShim(realBin, spool, "pr", "list")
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
})
