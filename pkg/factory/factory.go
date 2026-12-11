// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package factory wires concrete dependencies for the agent-claude binary.
//
// All factory functions follow the Create* prefix convention and contain
// zero business logic — they compose constructors with config.
package factory

import (
	"context"

	agentlib "github.com/bborbe/agent"
	claudelib "github.com/bborbe/agent/claude"
	delivery "github.com/bborbe/agent/delivery"
	healthcheck "github.com/bborbe/agent/healthcheck"
	"github.com/bborbe/cqrs/base"
	libkafka "github.com/bborbe/kafka"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/domain"

	"github.com/bborbe/agent-claude/pkg/prompts"
)

const serviceName = "agent-claude"

// AgentTypeService is the AGENT_TYPE value the executor stamps for a Config whose
// spec.type is service. The executor owns this value; this side only reads it.
// The coupling is silent when it breaks: a mismatch means the binary stays in
// task mode and never serves, with nothing logged as an error.
const AgentTypeService = "service"

// CreateClaudeRunner constructs a ClaudeRunner pre-configured with tools,
// model, working directory, and CLI environment.
func CreateClaudeRunner(
	claudeConfigDir claudelib.ClaudeConfigDir,
	agentDir claudelib.AgentDir,
	allowedTools claudelib.AllowedTools,
	model claudelib.ClaudeModel,
	env map[string]string,
	sessionID claudelib.SessionID,
) claudelib.ClaudeRunner {
	return claudelib.NewClaudeRunner(claudelib.ClaudeRunnerConfig{
		ClaudeConfigDir:  claudeConfigDir,
		AllowedTools:     allowedTools,
		Model:            model,
		SessionID:        sessionID,
		WorkingDirectory: agentDir,
		Env:              env,
	})
}

// CreateClaudeSessionFactory constructs the per-session factory the interactive
// service holds one conversation per session id with. It takes the same
// parameters as CreateClaudeRunner, plus the permission decider below, and
// configures the session's held process identically.
//
// The permissions parameter is the caller's PermissionRegistry, constructed once
// and handed to this factory and to the permission-enabled service together — one
// instance, so the endpoint and the sessions resolve through the same registry.
// That is what makes a paused turn observable outside the pod and answerable from
// it: the held process consults this decider, which blocks until a caller posts a
// verdict for it.
//
// A nil decider remains valid and means the session process is spawned without
// --permission-prompt-tool stdio, so a tool invocation outside the configured
// allowlist fails that turn loudly instead of blocking on a decider nobody
// answers.
//
// The config's SessionID is the only CLI session id: the library's
// sessionFactory.Create discards its id argument, so every conversation this
// factory serves shares one CLI identity and one transcript.
func CreateClaudeSessionFactory(
	claudeConfigDir claudelib.ClaudeConfigDir,
	agentDir claudelib.AgentDir,
	allowedTools claudelib.AllowedTools,
	model claudelib.ClaudeModel,
	env map[string]string,
	sessionID claudelib.SessionID,
	permissions claudelib.PermissionDecider,
) agentlib.SessionFactory {
	return claudelib.NewSessionFactory(claudelib.ClaudeRunnerConfig{
		ClaudeConfigDir:  claudeConfigDir,
		AllowedTools:     allowedTools,
		Model:            model,
		SessionID:        sessionID,
		WorkingDirectory: agentDir,
		Env:              env,
	}, permissions)
}

// CreateSyncProducer creates a Kafka sync producer.
func CreateSyncProducer(
	ctx context.Context,
	brokers libkafka.Brokers,
) (libkafka.SyncProducer, error) {
	return libkafka.NewSyncProducerWithName(ctx, brokers, serviceName)
}

// CreateKafkaResultDeliverer creates a ResultDeliverer that publishes task
// updates to Kafka via CQRS commands. Uses the passthrough content generator
// — the agent framework's StepRunner already produces the full marshaled
// task in result.Output; the deliverer publishes it as-is and overrides
// status/phase frontmatter based on the result Status.
func CreateKafkaResultDeliverer(
	syncProducer libkafka.SyncProducer,
	topicPrefix base.TopicPrefix,
	taskID agentlib.TaskIdentifier,
	originalContent string,
	currentDateTime libtime.CurrentDateTimeGetter,
) agentlib.ResultDeliverer {
	return delivery.NewKafkaResultDeliverer(
		syncProducer,
		topicPrefix,
		taskID,
		originalContent,
		delivery.NewPassthroughContentGenerator(),
		currentDateTime,
	)
}

// CreateFileResultDeliverer creates a ResultDeliverer that writes the agent's
// output back to a markdown file (local CLI mode). Uses the passthrough
// content generator (same rationale as Kafka).
func CreateFileResultDeliverer(filePath string) agentlib.ResultDeliverer {
	return delivery.NewFileResultDeliverer(
		delivery.NewPassthroughContentGenerator(),
		filePath,
	)
}

// CreateAgent assembles the full 3-phase claude agent. Single Claude step
// shared across planning / in_progress / ai_review preserves the existing
// CRD trigger.phases behavior — every phase runs Claude once and emits
// done.
func CreateAgent(
	claudeConfigDir claudelib.ClaudeConfigDir,
	agentDir claudelib.AgentDir,
	allowedTools claudelib.AllowedTools,
	model claudelib.ClaudeModel,
	claudeEnv map[string]string,
	sessionID claudelib.SessionID,
	envContext map[string]string,
) *agentlib.Agent {
	return CreateAgentFromRunner(
		CreateClaudeRunner(claudeConfigDir, agentDir, allowedTools, model, claudeEnv, sessionID),
		envContext,
	)
}

// CreateAgentFromRunner builds the 3-phase claude agent given a pre-constructed
// ClaudeRunner. Used by CreateAgentProvider to share one runner across the
// domain agent and the healthcheck-Claude liveness agent.
func CreateAgentFromRunner(
	runner claudelib.ClaudeRunner,
	envContext map[string]string,
) *agentlib.Agent {
	step := claudelib.NewAgentStep(claudelib.AgentStepConfig{
		Name:          "claude-task",
		Runner:        runner,
		Instructions:  prompts.BuildInstructions(),
		EnvContext:    envContext,
		OutputSection: "## Result",
		NextPhase:     "done",
	})
	return agentlib.NewAgent(
		agentlib.NewPhase("planning", step),
		agentlib.NewPhase(domain.TaskPhaseExecution, step),
		agentlib.NewPhase("ai_review", step),
	)
}

// CreateAgentProvider wires the per-task-type dispatch table for agent-claude.
// Returns lib.AgentProvider — main.go calls Get(ctx, taskType) to select the
// appropriate *Agent. Pure plumbing; no conditional, no error.
//
// TaskTypeLLM routes to the existing 3-phase domain agent. TaskTypeHealthcheck
// and TaskTypeOAuthProbe (transition alias) both route to the shared
// healthcheck-Claude liveness agent, reusing the same ClaudeRunner.
func CreateAgentProvider(
	claudeConfigDir claudelib.ClaudeConfigDir,
	agentDir claudelib.AgentDir,
	allowedTools claudelib.AllowedTools,
	model claudelib.ClaudeModel,
	claudeEnv map[string]string,
	sessionID claudelib.SessionID,
	envContext map[string]string,
) agentlib.AgentProvider {
	runner := CreateClaudeRunner(
		claudeConfigDir,
		agentDir,
		allowedTools,
		model,
		claudeEnv,
		sessionID,
	)
	domainAgent := CreateAgentFromRunner(runner, envContext)
	livenessAgent := healthcheck.NewAgent(healthcheck.NewClaudeStep(runner))
	return agentlib.NewAgentProvider(serviceName, map[agentlib.TaskType]*agentlib.Agent{
		agentlib.TaskTypeLLM:         domainAgent,
		agentlib.TaskTypeHealthcheck: livenessAgent,
		agentlib.TaskTypeOAuthProbe:  livenessAgent,
	})
}

// CreateWrapperClaudeRunner constructs a ClaudeRunner whose child is spawned and
// supervised by the claude-wrapper daemon at wrapperURL instead of being exec'd
// directly by this process.
//
// It is the migration seam for a job pod: the wrapper owns the child, so the
// job's Claude session is wrapper-hosted and its state is readable from the
// wrapper. The allowlist and model reach the child through the wrapper's spawn
// options, so a switched job keeps today's `--allowedTools` + `dontAsk`
// posture rather than silently running permissive.
//
// sessionID is not carried: the wrapper mints its own id, and a job's Claude
// session is a fresh conversation. A caller that needs to resume an existing
// conversation should not take this path.
func CreateWrapperClaudeRunner(
	wrapperURL string,
	claudeConfigDir claudelib.ClaudeConfigDir,
	agentDir claudelib.AgentDir,
	allowedTools claudelib.AllowedTools,
	model claudelib.ClaudeModel,
	env map[string]string,
) claudelib.ClaudeRunner {
	return claudelib.NewWrapperClaudeRunner(wrapperURL, claudelib.ClaudeRunnerConfig{
		ClaudeConfigDir:  claudeConfigDir,
		AllowedTools:     allowedTools,
		Model:            model,
		WorkingDirectory: agentDir,
		Env:              env,
	})
}

// CreateWrapperAgentProvider is CreateAgentProvider's wrapper-backed twin: the
// same dispatch table, with every agent sharing one wrapper-backed runner.
func CreateWrapperAgentProvider(
	wrapperURL string,
	claudeConfigDir claudelib.ClaudeConfigDir,
	agentDir claudelib.AgentDir,
	allowedTools claudelib.AllowedTools,
	model claudelib.ClaudeModel,
	claudeEnv map[string]string,
	envContext map[string]string,
) agentlib.AgentProvider {
	runner := CreateWrapperClaudeRunner(
		wrapperURL,
		claudeConfigDir,
		agentDir,
		allowedTools,
		model,
		claudeEnv,
	)
	domainAgent := CreateAgentFromRunner(runner, envContext)
	livenessAgent := healthcheck.NewAgent(healthcheck.NewClaudeStep(runner))
	return agentlib.NewAgentProvider(serviceName, map[agentlib.TaskType]*agentlib.Agent{
		agentlib.TaskTypeLLM:         domainAgent,
		agentlib.TaskTypeHealthcheck: livenessAgent,
		agentlib.TaskTypeOAuthProbe:  livenessAgent,
	})
}
