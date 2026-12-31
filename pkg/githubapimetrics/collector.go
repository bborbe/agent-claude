// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package githubapimetrics exposes the per-caller GitHub API counters read from
// the spool file written by the image's `gh` shim. The metric names, label sets
// and Help strings are shared with the github-pr-watcher and github-build-watcher
// repositories.
package githubapimetrics

import (
	"os"
	"strings"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
)

// DefaultSpoolPath is the spool file the `gh` shim appends to by default and
// the collector reads on every scrape. It lives under /tmp because the Claude
// child's environment is a fixed allowlist, so a pod-level env override would
// never reach the shim.
const DefaultSpoolPath = "/tmp/gh-api-calls.log"

const (
	metricCallsName       = "github_api_calls_total"
	metricRateLimitedName = "github_api_rate_limited_total"

	metricCallsHelp       = "Total GitHub API calls counted once per gh CLI invocation at the exec boundary, by service, credential, rate-limit bucket, outcome and cluster. The bucket is derived from the subcommand arguments (search, graphql or core), never from a response header; outcome is success for a zero exit code and error otherwise."
	metricRateLimitedHelp = "Total rate-limited GitHub API responses inferred from a failed gh CLI invocation, by service, credential, subcommand bucket, class and cluster; class is primary, secondary or unclassified."

	bucketCore    = "core"
	bucketSearch  = "search"
	bucketGraphQL = "graphql"

	outcomeSuccess = "success"
	outcomeError   = "error"

	classPrimary      = "primary"
	classSecondary    = "secondary"
	classUnclassified = "unclassified"

	recordKindCall        = "call"
	recordKindRateLimited = "rate_limited"
)

// buckets is the bounded set of rate-limit buckets, in emission order.
var buckets = []string{bucketCore, bucketSearch, bucketGraphQL}

// outcomes is the bounded set of call outcomes, in emission order.
var outcomes = []string{outcomeSuccess, outcomeError}

// classes is the bounded set of rate-limit classes, in emission order.
var classes = []string{classPrimary, classSecondary, classUnclassified}

// apiValueFlags are the `gh api` flags that consume the following token as
// their value when locating the endpoint argument.
var apiValueFlags = map[string]struct{}{
	"-X": {}, "--method": {},
	"-H": {}, "--header": {},
	"-f": {}, "--raw-field": {},
	"-F": {}, "--field": {},
	"-q": {}, "--jq": {},
	"-t": {}, "--template": {},
	"--input": {}, "--hostname": {}, "--cache": {},
}

// nonAPISubcommands are top-level subcommands that spend no GitHub API quota.
var nonAPISubcommands = map[string]struct{}{
	"config": {}, "completion": {}, "help": {}, "version": {}, "alias": {}, "extension": {},
}

// nonAPIAuthSubcommands are `gh auth` subcommands that spend no API quota.
var nonAPIAuthSubcommands = map[string]struct{}{
	"setup-git": {}, "login": {}, "logout": {}, "token": {},
}

// BucketForArgs classifies the arguments after the `gh` program name into a
// rate-limit bucket and whether the invocation spends GitHub API quota. It
// mirrors the classification in scripts/gh-shim.py.
func BucketForArgs(args []string) (bucket string, api bool) {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			return bucketCore, false
		}
	}

	remaining := stripLeadingGlobalFlags(args)
	if len(remaining) == 0 {
		return bucketCore, false
	}

	subcommand := remaining[0]
	switch subcommand {
	case "search":
		return bucketSearch, true
	case "api":
		return classifyAPIArgs(remaining[1:]), true
	case "auth":
		if len(remaining) >= 2 {
			if _, ok := nonAPIAuthSubcommands[remaining[1]]; ok {
				return bucketCore, false
			}
		}
		return bucketCore, true
	}
	if _, ok := nonAPISubcommands[subcommand]; ok {
		return bucketCore, false
	}
	return bucketCore, true
}

func stripLeadingGlobalFlags(args []string) []string {
	index := 0
	for index < len(args) {
		arg := args[index]
		switch {
		case arg == "-h" || arg == "--help" || arg == "-v" || arg == "--version":
			return nil
		case arg == "-R" || arg == "--repo":
			index += 2
		case strings.HasPrefix(arg, "-R=") || strings.HasPrefix(arg, "--repo="):
			index++
		default:
			return args[index:]
		}
	}
	return nil
}

func classifyAPIArgs(args []string) string {
	endpoint := ""
	for index := 0; index < len(args); {
		arg := args[index]
		if _, ok := apiValueFlags[arg]; ok {
			index += 2
			continue
		}
		if strings.HasPrefix(arg, "-") {
			index++
			continue
		}
		endpoint = arg
		break
	}

	path := strings.TrimPrefix(endpoint, "/")
	if strings.HasPrefix(path, "search/") {
		return bucketSearch
	}
	if path == bucketGraphQL {
		return bucketGraphQL
	}
	return bucketCore
}

type counts struct {
	calls       map[string]map[string]int
	rateLimited map[string]map[string]int
}

func emptyCounts() *counts {
	result := &counts{
		calls:       make(map[string]map[string]int, len(buckets)),
		rateLimited: make(map[string]map[string]int, len(buckets)),
	}
	for _, bucket := range buckets {
		result.calls[bucket] = make(map[string]int, len(outcomes))
		for _, outcome := range outcomes {
			result.calls[bucket][outcome] = 0
		}
		result.rateLimited[bucket] = make(map[string]int, len(classes))
		for _, class := range classes {
			result.rateLimited[bucket][class] = 0
		}
	}
	return result
}

// Collector implements prometheus.Collector over the gh shim spool file.
type Collector struct {
	service         string
	credential      string
	cluster         string
	spoolPath       string
	callsDesc       *prometheus.Desc
	rateLimitedDesc *prometheus.Desc
	mu              sync.Mutex
	baseline        *counts
}

// NewCollector returns a prometheus.Collector that reads the gh shim spool file
// on every scrape and emits github_api_calls_total and
// github_api_rate_limited_total labelled with the supplied service, credential
// and cluster. The credential is the GitHub App id, never a token.
func NewCollector(service, credential, cluster, spoolPath string) *Collector {
	return &Collector{
		service:    service,
		credential: credential,
		cluster:    cluster,
		spoolPath:  spoolPath,
		callsDesc: prometheus.NewDesc(
			metricCallsName,
			metricCallsHelp,
			[]string{"service", "credential", "bucket", "outcome", "cluster"},
			nil,
		),
		rateLimitedDesc: prometheus.NewDesc(
			metricRateLimitedName,
			metricRateLimitedHelp,
			[]string{"service", "credential", "bucket", "class", "cluster"},
			nil,
		),
	}
}

// Describe sends the two metric descriptors to the supplied channel.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.callsDesc
	ch <- c.rateLimitedDesc
}

// Collect reads the spool file and emits every bounded label combination,
// including zero-valued series absent from the spool. The spool is append-only
// and grows for the pod's lifetime; deleting it resets the counts.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	parsed := c.readCounts()
	c.addBaseline(parsed)
	for _, bucket := range buckets {
		for _, outcome := range outcomes {
			ch <- prometheus.MustNewConstMetric(
				c.callsDesc,
				prometheus.CounterValue,
				float64(parsed.calls[bucket][outcome]),
				c.service,
				c.credential,
				bucket,
				outcome,
				c.cluster,
			)
		}
		for _, class := range classes {
			ch <- prometheus.MustNewConstMetric(
				c.rateLimitedDesc,
				prometheus.CounterValue,
				float64(parsed.rateLimited[bucket][class]),
				c.service,
				c.credential,
				bucket,
				class,
				c.cluster,
			)
		}
	}
}

// readCounts parses the spool file. A missing or unreadable file yields zero
// counts; malformed or partial lines are ignored. Only complete newline-
// terminated lines are parsed, so a partially written final line never counts.
func (c *Collector) readCounts() *counts {
	result := emptyCounts()
	content, err := os.ReadFile(
		c.spoolPath,
	) // #nosec G304 -- spool path is package constant or test temp file
	if err != nil {
		return result
	}
	text := string(content)
	if lastNewline := strings.LastIndex(text, "\n"); lastNewline >= 0 {
		text = text[:lastNewline]
	} else {
		return result
	}
	for _, line := range strings.Split(text, "\n") {
		parseLine(result, line)
	}
	return result
}

func parseLine(result *counts, line string) {
	fields := strings.Fields(line)
	if len(fields) != 3 {
		return
	}
	switch fields[0] {
	case recordKindCall:
		if _, ok := result.calls[fields[1]]; !ok {
			return
		}
		if _, ok := result.calls[fields[1]][fields[2]]; !ok {
			return
		}
		result.calls[fields[1]][fields[2]]++
	case recordKindRateLimited:
		if _, ok := result.rateLimited[fields[1]]; !ok {
			return
		}
		if _, ok := result.rateLimited[fields[1]][fields[2]]; !ok {
			return
		}
		result.rateLimited[fields[1]][fields[2]]++
	}
}
