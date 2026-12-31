// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package githubapimetrics

import (
	"context"
	"net/http"
	"strings"

	"github.com/bborbe/errors"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

// CounterValue is one github_api_* counter value read back from the
// pushgateway. Outcome is set for github_api_calls_total, Class for
// github_api_rate_limited_total.
type CounterValue struct {
	Bucket  string
	Outcome string
	Class   string
	Value   float64
}

// PreviousCounters holds the values the previous run already pushed under the
// same pushgateway group.
type PreviousCounters struct {
	Calls       []CounterValue
	RateLimited []CounterValue
}

// ReadPreviousCounters reads the pushgateway's /metrics and returns the
// github_api_* counter values stored under the group whose labels match every
// entry in match (for example job, agent and task_type).
//
// The pushgateway REPLACES a group's series on every push, so a run-once
// process that pushes only its own run total leaves the series flat across
// runs and increase() reads near zero. Adding these previous values to the
// current run's counters before the push makes the pushed value cumulative
// across runs.
func ReadPreviousCounters(
	ctx context.Context,
	client *http.Client,
	pushgatewayURL string,
	match map[string]string,
) (*PreviousCounters, error) {
	if client == nil {
		client = http.DefaultClient
	}
	url := strings.TrimRight(pushgatewayURL, "/") + "/metrics"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "create pushgateway metrics request %s", url)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "get pushgateway metrics %s", url)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Errorf(
			ctx,
			"pushgateway metrics %s returned status %d",
			url,
			resp.StatusCode,
		)
	}
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(resp.Body)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "parse pushgateway metrics %s", url)
	}
	previous := &PreviousCounters{}
	for name, family := range families {
		if name != metricCallsName && name != metricRateLimitedName {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := map[string]string{}
			for _, label := range metric.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}
			if !matches(labels, match) {
				continue
			}
			value := metric.GetCounter().GetValue()
			switch name {
			case metricCallsName:
				previous.Calls = append(previous.Calls, CounterValue{
					Bucket:  labels["bucket"],
					Outcome: labels["outcome"],
					Value:   value,
				})
			case metricRateLimitedName:
				previous.RateLimited = append(previous.RateLimited, CounterValue{
					Bucket: labels["bucket"],
					Class:  labels["class"],
					Value:  value,
				})
			}
		}
	}
	return previous, nil
}

func matches(labels, match map[string]string) bool {
	for key, want := range match {
		if labels[key] != want {
			return false
		}
	}
	return true
}

// AddPrevious stores the previously pushed values so Collect adds them to the
// spool counts. A later call replaces the baseline.
func (c *Collector) AddPrevious(previous *PreviousCounters) {
	if previous == nil {
		return
	}
	baseline := emptyCounts()
	for _, v := range previous.Calls {
		if _, ok := baseline.calls[v.Bucket]; !ok {
			continue
		}
		if _, ok := baseline.calls[v.Bucket][v.Outcome]; !ok {
			continue
		}
		baseline.calls[v.Bucket][v.Outcome] += int(v.Value)
	}
	for _, v := range previous.RateLimited {
		if _, ok := baseline.rateLimited[v.Bucket]; !ok {
			continue
		}
		if _, ok := baseline.rateLimited[v.Bucket][v.Class]; !ok {
			continue
		}
		baseline.rateLimited[v.Bucket][v.Class] += int(v.Value)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.baseline = baseline
}

// addBaseline adds the stored previous values onto parsed.
func (c *Collector) addBaseline(parsed *counts) {
	c.mu.Lock()
	baseline := c.baseline
	c.mu.Unlock()
	if baseline == nil {
		return
	}
	for _, bucket := range buckets {
		for _, outcome := range outcomes {
			parsed.calls[bucket][outcome] += baseline.calls[bucket][outcome]
		}
		for _, class := range classes {
			parsed.rateLimited[bucket][class] += baseline.rateLimited[bucket][class]
		}
	}
}

// AccumulatePreviousCounters reads the values the previous run pushed under
// the group matching match and adds them to the collector. A read failure is
// returned so the caller can log it and still push this run's own values.
func AccumulatePreviousCounters(
	ctx context.Context,
	client *http.Client,
	pushgatewayURL string,
	match map[string]string,
	collector *Collector,
) error {
	if collector == nil {
		return nil
	}
	previous, err := ReadPreviousCounters(ctx, client, pushgatewayURL, match)
	if err != nil {
		return err
	}
	collector.AddPrevious(previous)
	return nil
}
