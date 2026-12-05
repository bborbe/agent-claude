// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package permission_test

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"time"

	claudelib "github.com/bborbe/agent/claude"
	interactive "github.com/bborbe/agent/interactive"
	agentmocks "github.com/bborbe/agent/mocks"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/bborbe/agent-claude/pkg/permission"
)

var _ = Describe("Decider", func() {
	var (
		ctx      context.Context
		registry *agentmocks.ClaudePermissionDecider
		decider  claudelib.PermissionDecider
	)

	BeforeEach(func() {
		ctx = context.Background()
		registry = &agentmocks.ClaudePermissionDecider{}
		decider = permission.NewDecider(registry)
	})

	It("returns the registry's decision for a /prompt request", func() {
		registry.DecidePermissionReturns(claudelib.PermissionDecision{Allow: true}, nil)

		decision, err := decider.DecidePermission(ctx, claudelib.PermissionRequest{
			ToolName: "Bash",
			Source:   claudelib.PromptPermissionSource,
		})

		Expect(err).To(BeNil())
		Expect(decision.Allow).To(BeTrue())
		Expect(registry.DecidePermissionCallCount()).To(Equal(1))
	})

	It("returns the registry's decision for an A2A request", func() {
		registry.DecidePermissionReturns(claudelib.PermissionDecision{Allow: true}, nil)

		decision, err := decider.DecidePermission(ctx, claudelib.PermissionRequest{
			ToolName: "Bash",
			Source:   claudelib.A2APermissionSource,
		})

		Expect(err).To(BeNil())
		Expect(decision.Allow).To(BeTrue())
		Expect(registry.DecidePermissionCallCount()).To(Equal(1))
	})

	It("treats a request with an empty Source as the compatibility path", func() {
		registry.DecidePermissionReturns(
			claudelib.PermissionDecision{Allow: false, Message: "no"},
			nil,
		)

		decision, err := decider.DecidePermission(ctx, claudelib.PermissionRequest{
			ToolName: "Bash",
		})

		Expect(err).To(BeNil())
		Expect(decision.Allow).To(BeFalse())
		Expect(decision.Message).To(Equal("no"))
		Expect(registry.DecidePermissionCallCount()).To(Equal(1))
	})

	It("hands the registry the request it was given, Source included", func() {
		request := claudelib.PermissionRequest{
			ToolName:     "Bash",
			Description:  "run a command",
			InputPreview: "rm -rf /",
			Source:       claudelib.A2APermissionSource,
		}

		_, err := decider.DecidePermission(ctx, request)

		Expect(err).To(BeNil())
		_, got := registry.DecidePermissionArgsForCall(0)
		Expect(got).To(Equal(request))
		Expect(got.Source).To(Equal(claudelib.A2APermissionSource))
	})

	It("returns a registry error unwrapped and unchanged", func() {
		sentinel := stderrors.New("registry failure")
		registry.DecidePermissionReturns(claudelib.PermissionDecision{}, sentinel)

		_, err := decider.DecidePermission(ctx, claudelib.PermissionRequest{
			ToolName: "Bash",
			Source:   claudelib.PromptPermissionSource,
		})

		Expect(err).To(BeIdenticalTo(sentinel))
	})
})

// The A2A path is driven through the production route rather than by calling the
// registry directly: the JSON body tags and the handler's status codes live in the
// library, and they are the boundary this change depends on.
var _ = Describe("A2A request through the /permission route", func() {
	var (
		registry interactive.PermissionRegistry
		decider  claudelib.PermissionDecider
		handler  http.Handler
	)

	BeforeEach(func() {
		registry = interactive.NewPermissionRegistry()
		decider = permission.NewDecider(registry)
		service := interactive.NewServiceWithPermissions(
			&agentmocks.SessionFactory{},
			":0",
			"",
			prometheus.NewRegistry(),
			interactive.AuthDisabled,
			interactive.CardConfig{Name: "test", PublicURL: "http://example.test"},
			registry,
			interactive.DefaultSessionIdleTimeout,
			interactive.DefaultMaxSessions,
		)
		handler = service.Handler()
	})

	listPending := func() []interactive.PendingPermission {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/permission", nil))
		var pending []interactive.PendingPermission
		_ = json.Unmarshal(recorder.Body.Bytes(), &pending)
		return pending
	}

	It("parks an A2A request and resolves it through POST /permission", func() {
		ctx, cancel := context.WithCancel(context.Background())
		DeferCleanup(cancel)

		type outcome struct {
			decision claudelib.PermissionDecision
			err      error
		}
		result := make(chan outcome, 1)
		go func() {
			decision, err := decider.DecidePermission(ctx, claudelib.PermissionRequest{
				ToolName: "Bash",
				Source:   claudelib.A2APermissionSource,
			})
			result <- outcome{decision: decision, err: err}
		}()

		Eventually(listPending).Should(HaveLen(1))
		pending := listPending()
		Expect(pending[0].ToolName).To(Equal("Bash"))
		id := pending[0].ID
		Expect(id).NotTo(BeEmpty())

		body, err := json.Marshal(map[string]any{"id": id, "allow": true})
		Expect(err).To(BeNil())
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(
			recorder,
			httptest.NewRequest(http.MethodPost, "/permission", bytes.NewReader(body)),
		)
		Expect(recorder.Code).To(Equal(http.StatusOK))

		var got outcome
		Eventually(result).Should(Receive(&got))
		Expect(got.err).To(BeNil())
		Expect(got.decision.Allow).To(BeTrue())
		Expect(listPending()).To(BeEmpty())
	})

	It("denies when the wait expires without a verdict", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		DeferCleanup(cancel)

		decision, err := decider.DecidePermission(ctx, claudelib.PermissionRequest{
			ToolName: "Bash",
			Source:   claudelib.A2APermissionSource,
		})

		Expect(err).To(BeNil())
		Expect(decision.Allow).To(BeFalse())
	})
})
