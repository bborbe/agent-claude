// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package githubapimetrics_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/bborbe/agent-claude/pkg/githubapimetrics"
)

const pushgatewayMetrics = `# HELP github_api_calls_total Total GitHub API calls counted once per gh CLI invocation at the exec boundary
# TYPE github_api_calls_total counter
github_api_calls_total{agent="claude-agent",bucket="core",cluster="nuke-prod",credential="5252313",instance="",job="agent_job_claude_agent",outcome="success",service="pr-merge-agent",task_type="llm"} 43
github_api_calls_total{agent="claude-agent",bucket="core",cluster="nuke-prod",credential="5252313",instance="",job="agent_job_claude_agent",outcome="error",service="pr-merge-agent",task_type="llm"} 2
github_api_calls_total{agent="claude-agent",bucket="core",cluster="nuke-prod",credential="5252313",instance="",job="agent_job_claude_agent",outcome="success",service="pr-merge-agent",task_type="other"} 7
github_api_calls_total{agent="other-agent",bucket="core",cluster="nuke-prod",credential="999",instance="",job="agent_job_claude_agent",outcome="success",service="pr-merge-agent",task_type="llm"} 50
# HELP github_api_rate_limited_total Total rate-limited GitHub API responses
# TYPE github_api_rate_limited_total counter
github_api_rate_limited_total{agent="claude-agent",bucket="core",class="unclassified",cluster="nuke-prod",credential="5252313",instance="",job="agent_job_claude_agent",service="pr-merge-agent",task_type="llm"} 4
`

func gatherFamiliesFrom(reg *prometheus.Registry) map[string]*dto.MetricFamily {
	families, err := reg.Gather()
	Expect(err).NotTo(HaveOccurred())
	result := make(map[string]*dto.MetricFamily, len(families))
	for _, family := range families {
		result[family.GetName()] = family
	}
	return result
}

func metricValueIn(family *dto.MetricFamily, labels map[string]string) float64 {
	for _, metric := range family.GetMetric() {
		matches := true
		for key, want := range labels {
			found := false
			for _, pair := range metric.GetLabel() {
				if pair.GetName() == key && pair.GetValue() == want {
					found = true
					break
				}
			}
			if !found {
				matches = false
				break
			}
		}
		if matches {
			return metric.GetCounter().GetValue()
		}
	}
	return -1
}

func groupMatch() map[string]string {
	return map[string]string{
		"job":       "agent_job_claude_agent",
		"agent":     "claude-agent",
		"task_type": "llm",
	}
}

var _ = Describe("Previous counter accumulation", func() {
	var (
		spoolPath string
		registry  *prometheus.Registry
		collector *githubapimetrics.Collector
	)

	BeforeEach(func() {
		spoolPath = filepath.Join(GinkgoT().TempDir(), "gh-api-calls.log")
		Expect(os.WriteFile(spoolPath, []byte(
			"call core success\ncall core success\ncall core error\nrate_limited core unclassified\n",
		), 0o600)).To(Succeed())
		registry = prometheus.NewRegistry()
		collector = githubapimetrics.NewCollector(
			"pr-merge-agent",
			"test-accum",
			"test-cluster",
			spoolPath,
		)
		Expect(registry.Register(collector)).To(Succeed())
	})

	It("reads only the previous values pushed under the matching group", func() {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			Expect(r.URL.Path).To(Equal("/metrics"))
			_, _ = w.Write([]byte(pushgatewayMetrics))
		}))
		DeferCleanup(srv.Close)

		previous, err := githubapimetrics.ReadPreviousCounters(
			context.Background(), srv.Client(), srv.URL, groupMatch(),
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(previous.Calls).To(ConsistOf(
			githubapimetrics.CounterValue{Bucket: "core", Outcome: "success", Value: 43},
			githubapimetrics.CounterValue{Bucket: "core", Outcome: "error", Value: 2},
		))
		Expect(previous.RateLimited).To(ConsistOf(
			githubapimetrics.CounterValue{Bucket: "core", Class: "unclassified", Value: 4},
		))
	})

	It(
		"adds the previous values to this run's spool counts so the next push is cumulative",
		func() {
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					_, _ = w.Write([]byte(pushgatewayMetrics))
				}),
			)
			DeferCleanup(srv.Close)

			Expect(githubapimetrics.AccumulatePreviousCounters(
				context.Background(), srv.Client(), srv.URL, groupMatch(), collector,
			)).To(Succeed())

			families := gatherFamiliesFrom(registry)
			Expect(metricValueIn(families["github_api_calls_total"], map[string]string{
				"bucket": "core", "outcome": "success",
			})).To(Equal(45.0))
			Expect(metricValueIn(families["github_api_calls_total"], map[string]string{
				"bucket": "core", "outcome": "error",
			})).To(Equal(3.0))
			Expect(metricValueIn(families["github_api_rate_limited_total"], map[string]string{
				"bucket": "core", "class": "unclassified",
			})).To(Equal(5.0))
		},
	)

	It(
		"returns an error when the pushgateway answers non-200 and leaves the counts unchanged",
		func() {
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusInternalServerError)
				}),
			)
			DeferCleanup(srv.Close)

			err := githubapimetrics.AccumulatePreviousCounters(
				context.Background(), srv.Client(), srv.URL, groupMatch(), collector,
			)
			Expect(err).To(HaveOccurred())
			families := gatherFamiliesFrom(registry)
			Expect(metricValueIn(families["github_api_calls_total"], map[string]string{
				"bucket": "core", "outcome": "success",
			})).To(Equal(2.0))
		},
	)

	It("is a no-op for a nil collector", func() {
		Expect(githubapimetrics.AccumulatePreviousCounters(
			context.Background(), nil, "http://unused", groupMatch(), nil,
		)).To(Succeed())
	})
})
