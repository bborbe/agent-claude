// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// This file is package main (not main_test) because the application struct is
// unexported and an external test cannot reach it. Ginkgo registers specs in one
// global suite per test binary, so the RunSpecs already in main_test.go runs them.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"time"

	a2a "github.com/a2aproject/a2a-go/v2/a2a"
	agentlib "github.com/bborbe/agent"
	claudelib "github.com/bborbe/agent/claude"
	interactive "github.com/bborbe/agent/interactive"
	agentmocks "github.com/bborbe/agent/mocks"
	"github.com/bborbe/argument/v2"
	"github.com/bborbe/errors"
	"github.com/bborbe/k8s"
	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/bborbe/agent-claude/pkg/heartbeat"
)

// fakeK8sInterface is the zero-value clientset the heartbeat specs pass in.
// It replaces k8smocks.K8sInterface, whose generated package no longer compiles
// against k8s.io/client-go v0.38.0-alpha.2 (the typed interfaces gained
// DeleteWithResult and bborbe/k8s v1.14.23's mocks predate it). The helper only
// wraps the clientset, so embedding the interface is enough — no method is
// called on it.
type fakeK8sInterface struct {
	k8s.Interface
}

var _ = Describe("application argument parsing", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
		// argument.Parse registers flags on the global flag.CommandLine, so a
		// second Parse in the same process panics with "flag redefined" unless
		// the flag set is reset first. Same reset the argument package's own
		// argument_parse_test.go performs.
		flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
		os.Args = []string{"agent-claude"}
	})

	Context("with a service-agent environment", func() {
		BeforeEach(func() {
			Expect(os.Setenv("AGENT_TYPE", "service")).To(Succeed())
			DeferCleanup(func() { _ = os.Unsetenv("AGENT_TYPE") })
			Expect(os.Unsetenv("TASK_CONTENT")).To(Succeed())
			Expect(os.Unsetenv("TASK_ID")).To(Succeed())
		})

		It(
			"parses with no error, with the service agent type and the default listen address",
			func() {
				app := &application{}
				err := argument.Parse(ctx, app)
				Expect(err).NotTo(HaveOccurred())
				Expect(app.AgentType).To(Equal("service"))
				Expect(app.Listen).To(Equal(":9090"))
			},
		)
	})

	Context("with a task-agent environment", func() {
		BeforeEach(func() {
			Expect(os.Setenv("TASK_CONTENT", "# a task")).To(Succeed())
			DeferCleanup(func() { _ = os.Unsetenv("TASK_CONTENT") })
			Expect(os.Unsetenv("AGENT_TYPE")).To(Succeed())
		})

		It("parses with no error and leaves the agent type empty", func() {
			app := &application{}
			err := argument.Parse(ctx, app)
			Expect(err).NotTo(HaveOccurred())
			Expect(app.AgentType).To(Equal(""))
		})
	})

	It("binds INTERACTIVE_AUTH_TOKEN into the struct field", func() {
		Expect(os.Setenv("INTERACTIVE_AUTH_TOKEN", "test-token")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("INTERACTIVE_AUTH_TOKEN") })
		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())
		Expect(app.InteractiveAuthToken).To(Equal("test-token"))
	})

	It("binds A2A_PUBLIC_URL into the struct field", func() {
		Expect(os.Setenv("A2A_PUBLIC_URL", "https://agent.example.test/a2a")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("A2A_PUBLIC_URL") })
		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())
		Expect(app.A2APublicURL).To(Equal("https://agent.example.test/a2a"))
	})

	It("binds A2A_AGENT_NAME into the struct field", func() {
		Expect(os.Setenv("A2A_AGENT_NAME", "test-agent-name")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("A2A_AGENT_NAME") })
		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())
		Expect(app.A2AAgentName).To(Equal("test-agent-name"))
	})

	// The whole key-names-only fix rests on the argument parser filling a named
	// string type from the env var unchanged. A struct-field assertion would not
	// prove that, so this parses the real env var and reads the pairs back.
	It("binds CLAUDE_ENV into the struct field as parsed pairs", func() {
		Expect(os.Setenv("CLAUDE_ENV", "A=1,B=2")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("CLAUDE_ENV") })
		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())
		Expect(app.ClaudeEnvRaw.Pairs()).To(Equal(map[string]string{"A": "1", "B": "2"}))
	})

	It("binds ENV_CONTEXT into the struct field as parsed pairs", func() {
		Expect(os.Setenv("ENV_CONTEXT", "A=1,B=2")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("ENV_CONTEXT") })
		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())
		Expect(app.EnvContextRaw.Pairs()).To(Equal(map[string]string{"A": "1", "B": "2"}))
	})

	// A struct-field assertion alone would not catch a typo in the env tag, so
	// this parses the real variable the executor writes.
	It("binds CLAUDE_SESSION_ID into the struct field", func() {
		Expect(os.Setenv("CLAUDE_SESSION_ID", "sess-executor")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("CLAUDE_SESSION_ID") })
		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())
		Expect(app.SessionID).To(Equal(claudelib.SessionID("sess-executor")))
	})

	It("leaves CLAUDE_SESSION_ID empty when unset", func() {
		Expect(os.Unsetenv("CLAUDE_SESSION_ID")).To(Succeed())
		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())
		Expect(app.SessionID).To(BeEmpty())
	})
})

// The startup configuration log is written by a library
// (github.com/bborbe/argument/v2), which honours only display:"hidden" and
// display:"length" — every other display value falls through to the branch that
// logs the field verbatim. A struct-tag assertion would prove only that a string
// was typed, not that the library redacts it, so this spec captures what the
// printer actually writes.
var _ = Describe("application startup argument log", func() {
	It("reports the Anthropic auth token as a length, never its value", func() {
		const sentinel = "sentinel-anthropic-auth-token-8f3a"

		var buffer bytes.Buffer
		log.SetOutput(&buffer)
		DeferCleanup(func() { log.SetOutput(os.Stderr) })

		app := &application{AnthropicAuthToken: sentinel}
		Expect(argument.Print(context.Background(), app)).To(Succeed())

		output := buffer.String()
		Expect(output).To(ContainSubstring("AnthropicAuthToken"))
		Expect(output).To(ContainSubstring(
			fmt.Sprintf("AnthropicAuthToken length %d", len(sentinel)),
		))
		Expect(output).NotTo(ContainSubstring(sentinel))
	})

	It("reports the attention token as a length, never its value", func() {
		const sentinel = "sentinel-pod-attention-token-4d19"

		var buffer bytes.Buffer
		log.SetOutput(&buffer)
		DeferCleanup(func() { log.SetOutput(os.Stderr) })

		app := &application{AttentionToken: sentinel}
		Expect(argument.Print(context.Background(), app)).To(Succeed())

		output := buffer.String()
		Expect(output).To(ContainSubstring("AttentionToken"))
		Expect(output).To(ContainSubstring(
			fmt.Sprintf("AttentionToken length %d", len(sentinel)),
		))
		Expect(output).NotTo(ContainSubstring(sentinel))
	})

	It("renders GatewaySecret as a length, never its value", func() {
		const sentinel = "sentinel-gateway-secret-4f18"

		var buffer bytes.Buffer
		log.SetOutput(&buffer)
		DeferCleanup(func() { log.SetOutput(os.Stderr) })

		app := &application{GatewaySecret: sentinel}
		Expect(argument.Print(context.Background(), app)).To(Succeed())

		output := buffer.String()
		Expect(output).To(ContainSubstring("GatewaySecret"))
		Expect(output).To(ContainSubstring(
			fmt.Sprintf("GatewaySecret length %d", len(sentinel)),
		))
		Expect(output).NotTo(ContainSubstring(sentinel))
	})

	// GITHUB_APP_PEM is private key material, so it takes the same display:"length"
	// treatment as the two credentials above: the startup log names the field and
	// reports its length, and the key itself never reaches the log.
	It("reports the GitHub App PEM as a length, never its value", func() {
		const sentinel = "sentinel-github-app-pem-7c53"

		var buffer bytes.Buffer
		log.SetOutput(&buffer)
		DeferCleanup(func() { log.SetOutput(os.Stderr) })

		app := &application{GitHubAppPEM: sentinel}
		Expect(argument.Print(context.Background(), app)).To(Succeed())

		output := buffer.String()
		Expect(output).To(ContainSubstring("GitHubAppPEM"))
		Expect(output).To(ContainSubstring(
			fmt.Sprintf("GitHubAppPEM length %d", len(sentinel)),
		))
		Expect(output).NotTo(ContainSubstring(sentinel))
	})

	It("reports the GitHub CLI token as a length, never its value", func() {
		const sentinel = "sentinel-gh-token-4d18"

		var buffer bytes.Buffer
		log.SetOutput(&buffer)
		DeferCleanup(func() { log.SetOutput(os.Stderr) })

		app := &application{GHToken: sentinel}
		Expect(argument.Print(context.Background(), app)).To(Succeed())

		output := buffer.String()
		Expect(output).To(ContainSubstring("GHToken"))
		Expect(output).To(ContainSubstring(
			fmt.Sprintf("GHToken length %d", len(sentinel)),
		))
		Expect(output).NotTo(ContainSubstring(sentinel))
	})

	// Either bag can carry a credential: buildClaudeEnv sources
	// ANTHROPIC_AUTH_TOKEN from CLAUDE_ENV when its dedicated field is empty.	// The second bag deliberately uses a key name no marker heuristic would
	// flag, so this spec distinguishes key-names-only from a
	// marker-based redaction that would leave an innocuously named secret in
	// the log.
	It("renders the CLAUDE_ENV and ENV_CONTEXT bags as key names only, never their values", func() {
		const claudeEnvSentinel = "sentinel-claude-env-2c71"
		const envContextSentinel = "sentinel-env-context-9b04"

		var buffer bytes.Buffer
		log.SetOutput(&buffer)
		DeferCleanup(func() { log.SetOutput(os.Stderr) })

		app := &application{
			ClaudeEnvRaw:  "ANTHROPIC_AUTH_TOKEN=" + claudeEnvSentinel + ",FOO=bar",
			EnvContextRaw: "INNOCUOUS_NAME=" + envContextSentinel,
		}
		Expect(argument.Print(context.Background(), app)).To(Succeed())

		output := buffer.String()
		Expect(output).To(ContainSubstring("Argument: ClaudeEnvRaw 'ANTHROPIC_AUTH_TOKEN,FOO'"))
		Expect(output).To(ContainSubstring("Argument: EnvContextRaw 'INNOCUOUS_NAME'"))
		Expect(output).NotTo(ContainSubstring(claudeEnvSentinel))
		Expect(output).NotTo(ContainSubstring(envContextSentinel))
	})
})

var _ = Describe("application.buildClaudeEnv", func() {
	It("returns an empty map when no env source is configured", func() {
		app := &application{}
		Expect(app.buildClaudeEnv()).To(BeEmpty())
	})

	It("parses the ad-hoc CLAUDE_ENV pairs", func() {
		app := &application{ClaudeEnvRaw: "GH_TOKEN=abc,FOO=bar"}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{
			"GH_TOKEN": "abc",
			"FOO":      "bar",
		}))
	})

	It("lets the dedicated Anthropic fields override the same keys from CLAUDE_ENV", func() {
		app := &application{
			ClaudeEnvRaw:       "ANTHROPIC_MODEL=from-claude-env,FOO=bar",
			AnthropicBaseURL:   "https://api.minimax.io/anthropic",
			AnthropicAuthToken: "secret",
			AnthropicModel:     "sonnet",
		}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{
			"ANTHROPIC_BASE_URL":   "https://api.minimax.io/anthropic",
			"ANTHROPIC_AUTH_TOKEN": "secret",
			"ANTHROPIC_MODEL":      "sonnet",
			"FOO":                  "bar",
		}))
	})

	It("forwards the dedicated GitHub CLI token to the child", func() {
		// Without this the pod's exported GH_TOKEN stops at the library's allowlist
		// and `gh` runs unauthenticated — a 401 on every call, from a pod whose own
		// environment plainly carries the token.
		app := &application{GHToken: "ghs_token"}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{
			"GH_TOKEN": "ghs_token",
		}))
	})

	// The library replaces the child environment with a fixed allowlist, so a pod
	// whose own env carries the attention store still leaves its Claude child
	// unable to reach it — the poster falls back to localhost:18080, where nothing
	// listens. These two names ride the map that becomes the library's final env
	// layer, which is what closes that gap.
	It("forwards the attention-store vars to the Claude child", func() {
		app := &application{
			AttentionStoreURL: "http://attention-controller:18081",
			AttentionToken:    "pod-attention-token",
		}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{
			"POD_ATTENTION_STORE_URL": "http://attention-controller:18081",
			"POD_ATTENTION_TOKEN":     "pod-attention-token",
		}))
	})

	It("omits the attention-store vars when unset, leaving a laptop run unchanged", func() {
		app := &application{ClaudeEnvRaw: "FOO=bar"}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{"FOO": "bar"}))
	})

	// The same allowlist gap as the attention-store pair above, with a sharper
	// symptom: the vault service refuses every /api/v1/* request without
	// X-Gateway-Secret, so a pod whose own env carries the secret still leaves its
	// Claude child unable to read a vault file — and the refusal is a 401, which
	// reads like a wrong secret rather than a missing forwarding.
	It("forwards GATEWAY_SECRET to the Claude child", func() {
		app := &application{GatewaySecret: "vault-gateway-secret"}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{
			"GATEWAY_SECRET": "vault-gateway-secret",
		}))
	})

	// The host half of the same allowlist gap, and the more deceptive one: a pod
	// whose env points the helpers at its own cluster's git-rest still runs them
	// against the built-in default, so the request is addressed to a host that
	// cluster does not have. Measured on sun 2026-11-13 — the Job read
	// `git-rest-openclaw.agent:9090` while every helper call reached the egress
	// proxy addressed to `vault-obsidian-personal:9090`.
	It("forwards VAULT_API_URL to the Claude child", func() {
		app := &application{VaultAPIURL: "http://git-rest-openclaw.agent:9090"}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{
			"VAULT_API_URL": "http://git-rest-openclaw.agent:9090",
		}))
	})

	It("lets the dedicated GatewaySecret field override the same key from CLAUDE_ENV", func() {
		app := &application{
			ClaudeEnvRaw:  "GATEWAY_SECRET=from-claude-env,FOO=bar",
			GatewaySecret: "from-field",
		}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{
			"GATEWAY_SECRET": "from-field",
			"FOO":            "bar",
		}))
	})

	// The same allowlist gap, with a symptom that reads like a network fault rather
	// than a config one: a worker whose pod env carries HTTP_PROXY still runs its
	// Bash tool without it, so `git clone` and `go mod download` go direct and are
	// refused by the worker's own NetworkPolicy. NO_PROXY is the other half —
	// without it the in-cluster router is sent to the proxy and the worker loses its
	// own model rather than degrading.
	It("forwards the proxy triple to the Claude child", func() {
		app := &application{
			HTTPProxy:  "http://egress-proxy:3128",
			HTTPSProxy: "http://egress-proxy:3128",
			NoProxy:    "localhost,127.0.0.1,.svc,claude-code-router-dev",
		}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{
			"HTTP_PROXY":  "http://egress-proxy:3128",
			"HTTPS_PROXY": "http://egress-proxy:3128",
			"NO_PROXY":    "localhost,127.0.0.1,.svc,claude-code-router-dev",
		}))
	})

	It("omits the proxy triple when unset, leaving a laptop run unchanged", func() {
		app := &application{ClaudeEnvRaw: "FOO=bar"}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{"FOO": "bar"}))
	})

	// NO_PROXY is itself a comma-separated list, so it cannot ride the CLAUDE_ENV
	// bag — envparse splits that on commas and would keep only the first entry,
	// silently dropping every in-cluster bypass after it. This is why the triple
	// has dedicated fields rather than being packed into the bag.
	It("keeps a comma-separated NO_PROXY intact where CLAUDE_ENV would truncate it", func() {
		app := &application{NoProxy: "a.example,b.example,c.example"}
		Expect(app.buildClaudeEnv()["NO_PROXY"]).To(Equal("a.example,b.example,c.example"))
	})

	// The same gap, closed the same way. The pod's own environment carries the
	// GitHub App triple, but the library's allowlist drops it before the child
	// starts, so the `git` a worker runs would invoke the credential helper
	// against an environment holding none of the three — and the helper fails
	// loudly with "GITHUB_APP_ID is unset or empty". A pod that holds a credential
	// is not yet a pod that can use it.
	It("forwards the GitHub App vars to the Claude child", func() {
		app := &application{
			GitHubAppID:             "5252311",
			GitHubAppInstallationID: "169648268",
			GitHubAppPEM:            "sentinel-github-app-pem-7c53",
		}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{
			"GITHUB_APP_ID":              "5252311",
			"GITHUB_APP_INSTALLATION_ID": "169648268",
			"GITHUB_APP_PEM":             "sentinel-github-app-pem-7c53",
		}))
	})

	It("omits the GitHub App vars when unset, leaving a laptop run unchanged", func() {
		app := &application{ClaudeEnvRaw: "FOO=bar"}
		Expect(app.buildClaudeEnv()).To(Equal(map[string]string{"FOO": "bar"}))
	})
})

var _ = Describe("application.runService", func() {
	// The service agent's whole point is that it outlives a task and answers when
	// addressed. Run blocks until the context is cancelled and then returns nil,
	// which is what makes returning it directly from Run correct. Listen is port 0
	// so the spec never contends for the :9090 the executor's probe targets.
	//
	// With the heartbeat wiring this also exercises the degrade path: the test
	// process has no in-cluster service-account mount, so k8s.CreateClientset("")
	// fails at the call site and buildHeartbeatPublisher is never reached.
	// runService logs and serves anyway, and this spec passing is the evidence
	// that a broken liveness path does not stop prompt serving.
	It("serves until the context is cancelled, then returns nil", func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		app := &application{
			Listen:               "127.0.0.1:0",
			InteractiveAuthToken: "test-token",
			A2APublicURL:         "https://agent.example.test/a2a",
			A2AAgentName:         "claude-interactive",
		}
		done := make(chan error, 1)
		go func() {
			done <- app.runService(ctx, prometheus.NewRegistry(), map[string]string{})
		}()

		Consistently(done, 100*time.Millisecond).ShouldNot(Receive())
		cancel()
		Eventually(done, 10*time.Second).Should(Receive(BeNil()))
	})

	// Regression guard for the shape-scoped enforcement: the check lives in runService
	// (where the agent shape is known) rather than in a required:"true" struct tag,
	// because the tag is evaluated for every agent shape and would also reject
	// task-routed jobs. This is the boundary the new code crosses — a struct-equality or
	// constant-value assertion would not exercise it.
	It("fails to start when no interactive auth token is configured", func() {
		app := &application{Listen: "127.0.0.1:0"}
		err := app.runService(context.Background(), prometheus.NewRegistry(), map[string]string{})
		Expect(err).To(MatchError(ContainSubstring("INTERACTIVE_AUTH_TOKEN")))
	})

	// The guard is exercised in a goroutine on purpose: if the check were missing, the
	// synchronous call would start serving and block until the suite timeout instead of
	// failing fast, so the failure mode would be a hang rather than a clear assertion.
	It("fails to start when no A2A public URL is configured", func() {
		ctx, cancel := context.WithCancel(context.Background())
		DeferCleanup(cancel)

		app := &application{
			Listen:               "127.0.0.1:0",
			InteractiveAuthToken: "test-token",
			A2AAgentName:         "claude-interactive",
		}
		done := make(chan error, 1)
		go func() {
			done <- app.runService(ctx, prometheus.NewRegistry(), map[string]string{})
		}()

		Eventually(
			done,
			5*time.Second,
		).Should(Receive(MatchError(ContainSubstring("A2A_PUBLIC_URL"))))
	})

	// Same goroutine shape as the missing-URL spec, for the same reason: without the
	// guard the synchronous call would serve and block until the suite timeout.
	It("fails to start when no A2A agent name is configured", func() {
		ctx, cancel := context.WithCancel(context.Background())
		DeferCleanup(cancel)

		app := &application{
			Listen:               "127.0.0.1:0",
			InteractiveAuthToken: "test-token",
			A2APublicURL:         "https://agent.example.test/a2a",
		}
		done := make(chan error, 1)
		go func() {
			done <- app.runService(ctx, prometheus.NewRegistry(), map[string]string{})
		}()

		Eventually(
			done,
			5*time.Second,
		).Should(Receive(MatchError(ContainSubstring("A2A_AGENT_NAME"))))
	})
})

// The public URL now travels inside interactive.CardConfig rather than as a positional
// string argument, so this spec guards which application values fill the card's Name and
// PublicURL fields (PublicURL from A2APublicURL, never from Listen). It serves the real
// Agent Card route and asserts the advertised name and URL.
var _ = Describe("application.newInteractiveService", func() {
	It("advertises the configured A2A public URL in the Agent Card", func() {
		app := &application{
			Listen:               "127.0.0.1:0",
			ProviderBaseURL:      "http://provider.example.test",
			InteractiveAuthToken: "test-token",
			A2APublicURL:         "https://agent.example.test/a2a",
			A2AAgentName:         "claude-interactive",
		}
		service := app.newInteractiveService(
			&agentmocks.SessionFactory{},
			prometheus.NewRegistry(),
			interactive.NewPermissionRegistry(),
		)

		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/.well-known/agent-card.json", nil)
		service.Handler().ServeHTTP(recorder, request)

		Expect(recorder.Code).To(Equal(http.StatusOK))
		Expect(recorder.Body.String()).To(ContainSubstring("https://agent.example.test/a2a"))
		Expect(recorder.Body.String()).NotTo(ContainSubstring("provider.example.test"))
		Expect(recorder.Body.String()).NotTo(ContainSubstring("127.0.0.1"))

		// The capability is asserted as a parsed field, not as a substring: the
		// field's zero value marshals into the body as "pushNotifications":false,
		// so a substring check would pass on a service whose push is unwired.
		var card struct {
			Name         string `json:"name"`
			Capabilities struct {
				PushNotifications bool `json:"pushNotifications"`
			} `json:"capabilities"`
		}
		Expect(json.Unmarshal(recorder.Body.Bytes(), &card)).To(Succeed())
		Expect(card.Name).To(Equal("claude-interactive"))
		Expect(card.Capabilities.PushNotifications).To(BeTrue())
	})

	// The capability follows the wiring rather than being configured separately, so a
	// service built with the push configuration left unset — no option at all, which is
	// the state this repository was in before the wiring landed — must both advertise
	// nothing and refuse a registration. Asserting only the card would let a hardcoded
	// capability pass; asserting only the refusal would let a service that refuses
	// everything pass. The refusal must carry the SDK's own push-not-supported reason:
	// a registration naming an unknown task is refused anyway, with TASK_NOT_FOUND
	// (-32001), so "an error came back" is not the property under test.
	It("advertises no push and refuses a registration when built without the wiring", func() {
		service := interactive.NewServiceWithPermissions(
			&agentmocks.SessionFactory{},
			"127.0.0.1:0",
			"http://provider.example.test",
			prometheus.NewRegistry(),
			interactive.NewAuthToken("test-token"),
			interactive.CardConfig{
				Name:      "claude-interactive",
				PublicURL: "https://agent.example.test/a2a",
			},
			interactive.NewPermissionRegistry(),
			interactive.DefaultSessionIdleTimeout,
			interactive.DefaultMaxSessions,
		)

		cardRecorder := httptest.NewRecorder()
		service.Handler().ServeHTTP(
			cardRecorder,
			httptest.NewRequest(http.MethodGet, "/.well-known/agent-card.json", nil),
		)
		Expect(cardRecorder.Code).To(Equal(http.StatusOK))
		var card struct {
			Capabilities struct {
				PushNotifications bool `json:"pushNotifications"`
			} `json:"capabilities"`
		}
		Expect(json.Unmarshal(cardRecorder.Body.Bytes(), &card)).To(Succeed())
		Expect(card.Capabilities.PushNotifications).To(BeFalse())

		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodPost,
			"/a2a",
			bytes.NewBufferString(
				`{"jsonrpc":"2.0","id":1,"method":"CreateTaskPushNotificationConfig",`+
					`"params":{"taskId":"unknown-task","url":"http://127.0.0.1:1/push",`+
					`"token":"tok"}}`,
			),
		)
		request.Header.Set("Content-Type", "application/json")
		// /a2a is gated: without the bearer token the gate answers 401 before the
		// handler runs, and the assertion below would pass for the wrong reason.
		request.Header.Set("Authorization", "Bearer test-token")
		// a2a-go v2.7.0 rejects a call whose A2A-Version does not match the version
		// the transport serves; an absent header is treated as "0.3".
		request.Header.Set(a2a.SvcParamVersion, string(a2a.Version))
		service.Handler().ServeHTTP(recorder, request)

		Expect(recorder.Code).To(Equal(http.StatusOK))
		var response struct {
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int             `json:"code"`
				Message string          `json:"message"`
				Data    json.RawMessage `json:"data"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(recorder.Body.Bytes(), &response)).To(Succeed())
		GinkgoWriter.Printf("refused registration body: %s", recorder.Body.String())
		Expect(response.Result).To(BeEmpty())
		Expect(response.Error).NotTo(BeNil())
		Expect(response.Error.Code).To(Equal(-32003))
		// -32003 is the SDK's push-not-supported code; the reason string it carries
		// alongside it is what distinguishes this refusal from the task-not-found one.
		Expect(string(response.Error.Data)).To(ContainSubstring("PUSH_NOTIFICATION_NOT_SUPPORTED"))
	})

	// The interactive path's own route, served end to end. The A2A gate routes a
	// request raised by an /a2a turn to the store; a request raised by a /prompt
	// turn must still appear here and be answerable here. This spec drives the real
	// registry the service was built with, so it fails if the service stops serving
	// the route or starts reading a gate off the store instead.
	It("serves a /prompt-raised gate on GET /permission", func() {
		app := &application{
			Listen:               "127.0.0.1:0",
			ProviderBaseURL:      "http://provider.example.test",
			InteractiveAuthToken: "test-token",
			A2APublicURL:         "https://agent.example.test/a2a",
			A2AAgentName:         "claude-interactive",
			// Set so the "body carries no store URL" assertion below has teeth: with
			// the field left empty, a body that leaked the store URL would leak an
			// empty string and the assertion could never fail.
			AttentionStoreURL: "https://store.example.test",
		}
		registry := interactive.NewPermissionRegistry()
		service := app.newInteractiveService(
			&agentmocks.SessionFactory{},
			prometheus.NewRegistry(),
			registry,
		)

		ctx, cancel := context.WithCancel(context.Background())
		DeferCleanup(cancel)
		go func() {
			_, _ = registry.DecidePermission(ctx, claudelib.PermissionRequest{
				ToolName:    "Bash",
				Description: "run a command",
				Source:      claudelib.PromptPermissionSource,
			})
		}()

		Eventually(registry.List).Should(HaveLen(1))
		pendingID := registry.List()[0].ID

		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/permission", nil)
		// /permission is gated: readiness, metrics and the Agent Card are the only
		// exempt routes, so this spec sends the token the service was built with.
		request.Header.Set("Authorization", "Bearer test-token")
		service.Handler().ServeHTTP(recorder, request)

		Expect(recorder.Code).To(Equal(http.StatusOK))
		var pending []interactive.PendingPermission
		Expect(json.Unmarshal(recorder.Body.Bytes(), &pending)).To(Succeed())
		Expect(pending).To(HaveLen(1))
		Expect(pending[0].ID).To(Equal(pendingID))
		Expect(pending[0].ToolName).To(Equal("Bash"))
		// The route answers from the registry, not the store: a body naming the store
		// would mean the pod had gone looking for a gate somewhere it cannot reach.
		Expect(recorder.Body.String()).NotTo(ContainSubstring("store.example.test"))
	})
})

// The agent provider is a package-level seam, so this spec stubs it for the
// duration of the spec and restores the original afterwards — the same pattern
// the inClusterNamespacePath specs use. The call under test is application.Run
// itself: a test against a helper beside it would pass while the production
// dereference stayed unguarded.
var _ = Describe("application.Run nil result", func() {
	var ctx context.Context
	var originalCreateAgentProvider func(
		claudelib.ClaudeConfigDir,
		claudelib.AgentDir,
		claudelib.AllowedTools,
		claudelib.ClaudeModel,
		map[string]string,
		claudelib.SessionID,
		map[string]string,
	) agentlib.AgentProvider

	BeforeEach(func() {
		ctx = context.Background()
		originalCreateAgentProvider = createAgentProvider
		DeferCleanup(func() { createAgentProvider = originalCreateAgentProvider })
	})

	// A step whose ShouldRun is false makes StepRunner.Run return (nil, nil),
	// which Agent.Run propagates as its own (nil, nil) — the exact library
	// behaviour that reached the unguarded result.Status dereference.
	It("returns a named error instead of panicking when the agent returns no result", func() {
		step := &agentmocks.AgentStep{}
		step.NameReturns("skipped")
		step.ShouldRunReturns(false, nil)
		provider := &agentmocks.AgentAgentProvider{}
		provider.GetReturns(
			agentlib.NewAgent(agentlib.NewPhase("execution", step)),
			nil,
		)
		createAgentProvider = func(
			_ claudelib.ClaudeConfigDir,
			_ claudelib.AgentDir,
			_ claudelib.AllowedTools,
			_ claudelib.ClaudeModel,
			_ map[string]string,
			_ claudelib.SessionID,
			_ map[string]string,
		) agentlib.AgentProvider {
			return provider
		}

		app := &application{
			Phase:          "execution",
			TaskContent:    "# a task",
			TaskType:       string(agentlib.TaskTypeLLM),
			PushgatewayURL: "http://127.0.0.1:1",
		}

		// A panic here fails the spec through Ginkgo's own recovery, so one call
		// proves both halves: no panic, and a named error instead of a result.
		err := app.Run(ctx, nil)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("agent run returned no result"))
	})

	// The success path moved into recordAgentResult with the rest of the tail,
	// so it needs a spec of its own now that Run no longer contains it.
	It("returns nil and records the result when the agent run succeeds", func() {
		step := &agentmocks.AgentStep{}
		step.NameReturns("finish")
		step.ShouldRunReturns(true, nil)
		step.RunReturns(&agentlib.Result{
			Status:    agentlib.AgentStatusDone,
			NextPhase: "done",
		}, nil)
		provider := &agentmocks.AgentAgentProvider{}
		provider.GetReturns(
			agentlib.NewAgent(agentlib.NewPhase("execution", step)),
			nil,
		)
		createAgentProvider = func(
			_ claudelib.ClaudeConfigDir,
			_ claudelib.AgentDir,
			_ claudelib.AllowedTools,
			_ claudelib.ClaudeModel,
			_ map[string]string,
			_ claudelib.SessionID,
			_ map[string]string,
		) agentlib.AgentProvider {
			return provider
		}

		app := &application{
			Phase:          "execution",
			TaskContent:    "# a task",
			TaskType:       string(agentlib.TaskTypeLLM),
			PushgatewayURL: "http://127.0.0.1:1",
		}

		Expect(app.Run(ctx, nil)).To(Succeed())
	})

	// The runErr != nil branch moved out of Run into recordAgentResult, so it
	// needs its own spec now that it no longer sits in the covered function.
	It("returns a wrapped agent error when the agent run fails", func() {
		step := &agentmocks.AgentStep{}
		step.NameReturns("boom")
		step.ShouldRunReturns(true, nil)
		step.RunReturns(nil, errors.New(ctx, "boom"))
		provider := &agentmocks.AgentAgentProvider{}
		provider.GetReturns(
			agentlib.NewAgent(agentlib.NewPhase("execution", step)),
			nil,
		)
		createAgentProvider = func(
			_ claudelib.ClaudeConfigDir,
			_ claudelib.AgentDir,
			_ claudelib.AllowedTools,
			_ claudelib.ClaudeModel,
			_ map[string]string,
			_ claudelib.SessionID,
			_ map[string]string,
		) agentlib.AgentProvider {
			return provider
		}

		app := &application{
			Phase:          "execution",
			TaskContent:    "# a task",
			TaskType:       string(agentlib.TaskTypeLLM),
			PushgatewayURL: "http://127.0.0.1:1",
		}

		err := app.Run(ctx, nil)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("agent run failed"))
	})

	// The library's own shape check admits a leading '-', so a value beginning
	// with "--" would otherwise reach the argv as a flag. Run must reject it
	// before the provider is built.
	It("rejects a session id starting with -- without building an agent", func() {
		createAgentProvider = func(
			_ claudelib.ClaudeConfigDir,
			_ claudelib.AgentDir,
			_ claudelib.AllowedTools,
			_ claudelib.ClaudeModel,
			_ map[string]string,
			_ claudelib.SessionID,
			_ map[string]string,
		) agentlib.AgentProvider {
			Fail("createAgentProvider must not be called for an invalid session id")
			return nil
		}

		app := &application{
			SessionID:      claudelib.SessionID("--evil"),
			Phase:          "execution",
			TaskContent:    "# a task",
			TaskType:       string(agentlib.TaskTypeLLM),
			PushgatewayURL: "http://127.0.0.1:1",
		}

		err := app.Run(ctx, nil)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("invalid session id"))
	})
})

// The provider choice is the whole point of the CLAUDE_WRAPPER_URL switch, and it
// is a config-based seam, so both arms are asserted here rather than left to the
// image. Each spec stubs BOTH package-level seams: stubbing only the expected one
// would let the other arm pass silently.
var _ = Describe("application.newAgentProvider", func() {
	var originalCreateAgentProvider func(
		claudelib.ClaudeConfigDir,
		claudelib.AgentDir,
		claudelib.AllowedTools,
		claudelib.ClaudeModel,
		map[string]string,
		claudelib.SessionID,
		map[string]string,
	) agentlib.AgentProvider
	var originalCreateWrapperAgentProvider func(
		string,
		claudelib.ClaudeConfigDir,
		claudelib.AgentDir,
		claudelib.AllowedTools,
		claudelib.ClaudeModel,
		map[string]string,
		map[string]string,
	) agentlib.AgentProvider

	BeforeEach(func() {
		originalCreateAgentProvider = createAgentProvider
		originalCreateWrapperAgentProvider = createWrapperAgentProvider
		DeferCleanup(func() {
			createAgentProvider = originalCreateAgentProvider
			createWrapperAgentProvider = originalCreateWrapperAgentProvider
		})
	})

	It("keeps the direct provider when no wrapper URL is configured", func() {
		direct := &agentmocks.AgentAgentProvider{}
		createAgentProvider = func(
			_ claudelib.ClaudeConfigDir,
			_ claudelib.AgentDir,
			_ claudelib.AllowedTools,
			_ claudelib.ClaudeModel,
			_ map[string]string,
			_ claudelib.SessionID,
			_ map[string]string,
		) agentlib.AgentProvider {
			return direct
		}
		createWrapperAgentProvider = func(
			_ string,
			_ claudelib.ClaudeConfigDir,
			_ claudelib.AgentDir,
			_ claudelib.AllowedTools,
			_ claudelib.ClaudeModel,
			_ map[string]string,
			_ map[string]string,
		) agentlib.AgentProvider {
			Fail("the wrapper provider must not be built when CLAUDE_WRAPPER_URL is empty")
			return nil
		}

		app := &application{}

		Expect(app.newAgentProvider(nil)).To(BeIdenticalTo(direct))
	})

	It("builds the wrapper provider, at the configured URL, when one is set", func() {
		wrapped := &agentmocks.AgentAgentProvider{}
		var gotURL string
		createAgentProvider = func(
			_ claudelib.ClaudeConfigDir,
			_ claudelib.AgentDir,
			_ claudelib.AllowedTools,
			_ claudelib.ClaudeModel,
			_ map[string]string,
			_ claudelib.SessionID,
			_ map[string]string,
		) agentlib.AgentProvider {
			Fail("the direct provider must not be built when CLAUDE_WRAPPER_URL is set")
			return nil
		}
		createWrapperAgentProvider = func(
			wrapperURL string,
			_ claudelib.ClaudeConfigDir,
			_ claudelib.AgentDir,
			_ claudelib.AllowedTools,
			_ claudelib.ClaudeModel,
			_ map[string]string,
			_ map[string]string,
		) agentlib.AgentProvider {
			gotURL = wrapperURL
			return wrapped
		}

		app := &application{ClaudeWrapperURL: "http://127.0.0.1:18090"}

		Expect(app.newAgentProvider(nil)).To(BeIdenticalTo(wrapped))
		Expect(gotURL).To(Equal("http://127.0.0.1:18090"))
	})
})

var _ = Describe("inClusterNamespace", func() {
	It("reads the namespace and trims the trailing newline", func() {
		path := filepath.Join(GinkgoT().TempDir(), "namespace")
		Expect(os.WriteFile(path, []byte("dev\n"), 0600)).To(Succeed())

		namespace, err := inClusterNamespace(context.Background(), path)

		Expect(err).NotTo(HaveOccurred())
		Expect(namespace).To(Equal(k8s.Namespace("dev")))
	})

	It("returns an error when the file is absent", func() {
		path := filepath.Join(GinkgoT().TempDir(), "missing")

		_, err := inClusterNamespace(context.Background(), path)

		Expect(err).To(HaveOccurred())
	})

	It("returns an error when the file holds only whitespace", func() {
		path := filepath.Join(GinkgoT().TempDir(), "namespace")
		Expect(os.WriteFile(path, []byte("  \n"), 0600)).To(Succeed())

		_, err := inClusterNamespace(context.Background(), path)

		Expect(err).To(HaveOccurred())
	})
})

// buildHeartbeatPublisher takes the clientset as a parameter so these specs can
// exercise both of its paths. The only runService spec takes the degrade branch
// (no in-cluster mount), so without these the helper would be untested.
var _ = Describe("buildHeartbeatPublisher", func() {
	// inClusterNamespacePath is a package-level seam: the helper reads the constant
	// path, so each spec points it at a temp file for the duration of the spec and
	// restores the original afterwards.
	It("builds a publisher when the pod namespace resolves", func() {
		path := filepath.Join(GinkgoT().TempDir(), "namespace")
		Expect(os.WriteFile(path, []byte("dev\n"), 0600)).To(Succeed())
		original := inClusterNamespacePath
		inClusterNamespacePath = path
		DeferCleanup(func() { inClusterNamespacePath = original })

		publisher, err := buildHeartbeatPublisher(
			context.Background(),
			&fakeK8sInterface{},
			heartbeat.NewActivityRecorder(libtime.NewCurrentDateTime()),
			libtime.NewCurrentDateTime(),
		)

		Expect(err).NotTo(HaveOccurred())
		Expect(publisher).NotTo(BeNil())
	})

	It("returns an error when the pod namespace cannot be resolved", func() {
		original := inClusterNamespacePath
		inClusterNamespacePath = filepath.Join(GinkgoT().TempDir(), "missing")
		DeferCleanup(func() { inClusterNamespacePath = original })

		publisher, err := buildHeartbeatPublisher(
			context.Background(),
			&fakeK8sInterface{},
			heartbeat.NewActivityRecorder(libtime.NewCurrentDateTime()),
			libtime.NewCurrentDateTime(),
		)

		Expect(err).To(HaveOccurred())
		Expect(publisher).To(BeNil())
	})
})

var _ = Describe("github_api metrics registration", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
		flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
		os.Args = []string{"agent-claude"}
	})

	gather := func(registry *prometheus.Registry) map[string]*dto.MetricFamily {
		families, err := registry.Gather()
		Expect(err).NotTo(HaveOccurred())
		result := make(map[string]*dto.MetricFamily, len(families))
		for _, family := range families {
			result[family.GetName()] = family
		}
		return result
	}

	labelsOf := func(metric *dto.Metric) map[string]string {
		labels := map[string]string{}
		for _, label := range metric.GetLabel() {
			labels[label.GetName()] = label.GetValue()
		}
		return labels
	}

	It("registers the series with service name, App id and cluster labels", func() {
		registry := prometheus.NewRegistry()
		_, err := registerGitHubAPIMetrics(
			ctx, registry, "svc-name", "a2a-name", "12345", "cluster-a",
		)
		Expect(err).NotTo(HaveOccurred())

		families := gather(registry)
		Expect(families).To(HaveKey("github_api_calls_total"))
		Expect(families).To(HaveKey("github_api_rate_limited_total"))
		for _, name := range []string{
			"github_api_calls_total",
			"github_api_rate_limited_total",
		} {
			for _, metric := range families[name].GetMetric() {
				labels := labelsOf(metric)
				Expect(labels["service"]).To(Equal("svc-name"))
				Expect(labels["credential"]).To(Equal("12345"))
				Expect(labels["cluster"]).To(Equal("cluster-a"))
			}
		}
	})

	It("falls back to A2A_AGENT_NAME when SERVICE_NAME is empty", func() {
		registry := prometheus.NewRegistry()
		_, err := registerGitHubAPIMetrics(
			ctx, registry, "", "a2a-name", "12345", "cluster-a",
		)
		Expect(err).NotTo(HaveOccurred())

		families := gather(registry)
		Expect(families).To(HaveKey("github_api_calls_total"))
		for _, metric := range families["github_api_calls_total"].GetMetric() {
			Expect(labelsOf(metric)["service"]).To(Equal("a2a-name"))
		}
	})

	It("registers nothing when no service name is available", func() {
		registry := prometheus.NewRegistry()
		_, err := registerGitHubAPIMetrics(
			ctx, registry, "", "", "12345", "cluster-a",
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(gather(registry)).To(BeEmpty())
	})

	It("registers nothing when the App id is empty", func() {
		registry := prometheus.NewRegistry()
		_, err := registerGitHubAPIMetrics(
			ctx, registry, "svc-name", "a2a-name", "", "cluster-a",
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(gather(registry)).To(BeEmpty())
	})

	It("binds SERVICE_NAME into the struct field", func() {
		Expect(os.Setenv("SERVICE_NAME", "test-service-name")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("SERVICE_NAME") })
		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())
		Expect(app.ServiceName).To(Equal("test-service-name"))
	})

	It("binds CLUSTER into the struct field", func() {
		Expect(os.Setenv("CLUSTER", "test-cluster")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("CLUSTER") })
		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())
		Expect(app.Cluster).To(Equal("test-cluster"))
	})

	It("defaults CLUSTER to unknown when unset", func() {
		Expect(os.Unsetenv("CLUSTER")).To(Succeed())
		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())
		Expect(app.Cluster).To(Equal("unknown"))
	})

	It("stamps the credential label with the App id and never GH_TOKEN", func() {
		Expect(os.Setenv("SERVICE_NAME", "svc")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("SERVICE_NAME") })
		Expect(os.Setenv("GITHUB_APP_ID", "123")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("GITHUB_APP_ID") })
		Expect(os.Setenv("GH_TOKEN", "secret-token-value")).To(Succeed())
		DeferCleanup(func() { _ = os.Unsetenv("GH_TOKEN") })

		app := &application{}
		Expect(argument.Parse(ctx, app)).To(Succeed())

		registry := prometheus.NewRegistry()
		_, err := registerGitHubAPIMetrics(
			ctx, registry, app.ServiceName, app.A2AAgentName, app.GitHubAppID, app.Cluster,
		)
		Expect(err).NotTo(HaveOccurred())

		families := gather(registry)
		Expect(families).To(HaveKey("github_api_calls_total"))
		for _, metric := range families["github_api_calls_total"].GetMetric() {
			labels := labelsOf(metric)
			Expect(labels["credential"]).To(Equal("123"))
			Expect(labels["credential"]).NotTo(Equal("secret-token-value"))
			Expect(labels["service"]).To(Equal("svc"))
		}
	})
})
