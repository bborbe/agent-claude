// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package githubapimetrics_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/bborbe/agent-claude/pkg/githubapimetrics"
)

const (
	callsHelp = "Total GitHub API calls counted once per gh CLI invocation at the exec boundary, by service, credential, rate-limit bucket, outcome and cluster. The bucket is derived from the subcommand arguments (search, graphql or core), never from a response header; outcome is success for a zero exit code and error otherwise."
	rateHelp  = "Total rate-limited GitHub API responses inferred from a failed gh CLI invocation, by service, credential, subcommand bucket, class and cluster; class is primary, secondary or unclassified."
)

var _ = Describe("BucketForArgs", func() {
	DescribeTable("classifies gh arguments",
		func(args []string, expectedBucket string, expectedAPI bool) {
			bucket, api := githubapimetrics.BucketForArgs(args)
			Expect(bucket).To(Equal(expectedBucket))
			Expect(api).To(Equal(expectedAPI))
		},
		Entry("pr list", []string{"pr", "list"}, "core", true),
		Entry("api search issues", []string{"api", "/search/issues"}, "search", true),
		Entry("api graphql", []string{"api", "graphql"}, "graphql", true),
		Entry("search issues", []string{"search", "issues"}, "search", true),
		Entry("api with method flag", []string{"api", "-X", "POST", "/repos/x/y"}, "core", true),
		Entry(
			"api search with method flag",
			[]string{"api", "-X", "POST", "/search/issues"},
			"search",
			true,
		),
		Entry(
			"repo equals prefix stripped",
			[]string{"--repo=owner/repo", "search", "issues"},
			"search",
			true,
		),
		Entry("auth setup-git not api", []string{"auth", "setup-git"}, "core", false),
		Entry("config not api", []string{"config", "get", "x"}, "core", false),
		Entry(
			"repo flag stripped",
			[]string{"-R", "owner/repo", "pr", "list"},
			"core",
			true,
		),
		Entry("version not api", []string{"--version"}, "core", false),
		Entry("help anywhere not api", []string{"pr", "list", "--help"}, "core", false),
		Entry("nothing left after stripping", []string{"-R", "owner/repo"}, "core", false),
	)
})

var _ = Describe("Collector", func() {
	var (
		spoolPath string
		registry  *prometheus.Registry
	)

	BeforeEach(func() {
		spoolPath = filepath.Join(GinkgoT().TempDir(), "gh-api-calls.log")
		registry = prometheus.NewRegistry()
		Expect(registry.Register(
			githubapimetrics.NewCollector("svc-a", "12345", "cluster-a", spoolPath),
		)).To(Succeed())
	})

	gatherFamilies := func() map[string]*dto.MetricFamily {
		families, err := registry.Gather()
		Expect(err).NotTo(HaveOccurred())
		result := make(map[string]*dto.MetricFamily, len(families))
		for _, family := range families {
			result[family.GetName()] = family
		}
		return result
	}

	metricValue := func(family *dto.MetricFamily, labels map[string]string) float64 {
		for _, metric := range family.GetMetric() {
			metricLabels := map[string]string{}
			for _, label := range metric.GetLabel() {
				metricLabels[label.GetName()] = label.GetValue()
			}
			matched := true
			for key, value := range labels {
				if metricLabels[key] != value {
					matched = false
					break
				}
			}
			if matched {
				return metric.GetCounter().GetValue()
			}
		}
		Fail("metric series not found")
		return 0
	}

	It("describes both metrics with exact names, help and label keys", func() {
		families := gatherFamilies()
		Expect(families).To(HaveKey("github_api_calls_total"))
		Expect(families).To(HaveKey("github_api_rate_limited_total"))

		calls := families["github_api_calls_total"]
		Expect(calls.GetType()).To(Equal(dto.MetricType_COUNTER))
		Expect(calls.GetHelp()).To(Equal(callsHelp))
		Expect(calls.GetMetric()).To(HaveLen(6))
		for _, metric := range calls.GetMetric() {
			names := make([]string, 0, len(metric.GetLabel()))
			for _, label := range metric.GetLabel() {
				names = append(names, label.GetName())
			}
			Expect(names).To(
				ConsistOf("service", "credential", "bucket", "outcome", "cluster"),
			)
		}

		rateLimited := families["github_api_rate_limited_total"]
		Expect(rateLimited.GetType()).To(Equal(dto.MetricType_COUNTER))
		Expect(rateLimited.GetHelp()).To(Equal(rateHelp))
		Expect(rateLimited.GetMetric()).To(HaveLen(9))
		for _, metric := range rateLimited.GetMetric() {
			names := make([]string, 0, len(metric.GetLabel()))
			for _, label := range metric.GetLabel() {
				names = append(names, label.GetName())
			}
			Expect(names).To(
				ConsistOf("service", "credential", "bucket", "class", "cluster"),
			)
		}
	})

	It("emits all 9 bounded series at zero before any spool entry", func() {
		families := gatherFamilies()
		calls := families["github_api_calls_total"]
		for _, bucket := range []string{"core", "search", "graphql"} {
			for _, outcome := range []string{"success", "error"} {
				Expect(metricValue(calls, map[string]string{
					"bucket": bucket, "outcome": outcome,
				})).To(Equal(0.0))
			}
		}
		rateLimited := families["github_api_rate_limited_total"]
		for _, bucket := range []string{"core", "search", "graphql"} {
			for _, class := range []string{"primary", "secondary", "unclassified"} {
				Expect(metricValue(rateLimited, map[string]string{
					"bucket": bucket, "class": class,
				})).To(Equal(0.0))
			}
		}
	})

	It("aggregates spool entries and stamps constructor labels on every series", func() {
		Expect(os.WriteFile(spoolPath, []byte(
			"call core success\n"+
				"call core success\n"+
				"call search error\n"+
				"rate_limited core unclassified\n",
		), 0o600)).To(Succeed())

		families := gatherFamilies()
		calls := families["github_api_calls_total"]
		Expect(metricValue(calls, map[string]string{
			"bucket": "core", "outcome": "success",
		})).To(Equal(2.0))
		Expect(metricValue(calls, map[string]string{
			"bucket": "search", "outcome": "error",
		})).To(Equal(1.0))
		Expect(metricValue(calls, map[string]string{
			"bucket": "graphql", "outcome": "success",
		})).To(Equal(0.0))

		rateLimited := families["github_api_rate_limited_total"]
		Expect(metricValue(rateLimited, map[string]string{
			"bucket": "core", "class": "unclassified",
		})).To(Equal(1.0))
		Expect(metricValue(rateLimited, map[string]string{
			"bucket": "search", "class": "unclassified",
		})).To(Equal(0.0))

		for _, family := range []*dto.MetricFamily{calls, rateLimited} {
			for _, metric := range family.GetMetric() {
				labels := map[string]string{}
				for _, label := range metric.GetLabel() {
					labels[label.GetName()] = label.GetValue()
				}
				Expect(labels["service"]).To(Equal("svc-a"))
				Expect(labels["credential"]).To(Equal("12345"))
				Expect(labels["cluster"]).To(Equal("cluster-a"))
			}
		}
	})

	It("labels a primary and a secondary rate limit under their class", func() {
		Expect(os.WriteFile(spoolPath, []byte(
			"rate_limited core primary\n"+
				"rate_limited core secondary\n",
		), 0o600)).To(Succeed())

		families := gatherFamilies()
		rateLimited := families["github_api_rate_limited_total"]
		Expect(metricValue(rateLimited, map[string]string{
			"bucket": "core", "class": "primary",
		})).To(Equal(1.0))
		Expect(metricValue(rateLimited, map[string]string{
			"bucket": "core", "class": "secondary",
		})).To(Equal(1.0))
		Expect(metricValue(rateLimited, map[string]string{
			"bucket": "core", "class": "unclassified",
		})).To(Equal(0.0))
	})

	It("ignores malformed and unknown lines", func() {
		Expect(os.WriteFile(spoolPath, []byte(
			"garbage\n"+
				"call core\n"+
				"call unknown success\n"+
				"call core bogus\n"+
				"rate_limited core other\n"+
				"rate_limited unknown unclassified\n"+
				"other core success\n",
		), 0o600)).To(Succeed())

		families := gatherFamilies()
		calls := families["github_api_calls_total"]
		for _, bucket := range []string{"core", "search", "graphql"} {
			for _, outcome := range []string{"success", "error"} {
				Expect(metricValue(calls, map[string]string{
					"bucket": bucket, "outcome": outcome,
				})).To(Equal(0.0))
			}
		}
		rateLimited := families["github_api_rate_limited_total"]
		for _, bucket := range []string{"core", "search", "graphql"} {
			for _, class := range []string{"primary", "secondary", "unclassified"} {
				Expect(metricValue(rateLimited, map[string]string{
					"bucket": bucket, "class": class,
				})).To(Equal(0.0))
			}
		}
	})

	It("yields zero counts for a missing spool file", func() {
		families := gatherFamilies()
		calls := families["github_api_calls_total"]
		Expect(metricValue(calls, map[string]string{
			"bucket": "core", "outcome": "success",
		})).To(Equal(0.0))
	})

	It("yields zero counts for an unreadable spool path", func() {
		registry = prometheus.NewRegistry()
		directory := GinkgoT().TempDir()
		Expect(registry.Register(
			githubapimetrics.NewCollector("svc-a", "12345", "cluster-a", directory),
		)).To(Succeed())
		families := gatherFamilies()
		calls := families["github_api_calls_total"]
		Expect(metricValue(calls, map[string]string{
			"bucket": "core", "outcome": "success",
		})).To(Equal(0.0))
	})

	It("ignores a partial final line without a newline", func() {
		Expect(os.WriteFile(spoolPath, []byte("call core success"), 0o600)).To(Succeed())
		families := gatherFamilies()
		calls := families["github_api_calls_total"]
		Expect(metricValue(calls, map[string]string{
			"bucket": "core", "outcome": "success",
		})).To(Equal(0.0))
	})

	It("counts complete lines and ignores a trailing partial line", func() {
		Expect(os.WriteFile(spoolPath, []byte("call core success\ncall sea"), 0o600)).
			To(Succeed())
		families := gatherFamilies()
		calls := families["github_api_calls_total"]
		Expect(metricValue(calls, map[string]string{
			"bucket": "core", "outcome": "success",
		})).To(Equal(1.0))
		Expect(metricValue(calls, map[string]string{
			"bucket": "search", "outcome": "success",
		})).To(Equal(0.0))
	})

	It("exposes the default spool path matching the shim default", func() {
		Expect(githubapimetrics.DefaultSpoolPath).To(Equal("/tmp/gh-api-calls.log"))
	})
})
