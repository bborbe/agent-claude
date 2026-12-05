// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package permission routes a turn's permission requests to the pod's own
// permission registry: every request is registered as pending and answered
// through the service's /permission endpoint, whatever source raised it.
package permission

import (
	"context"
	stderrors "errors"
	"time"

	claudelib "github.com/bborbe/agent/claude"
)

// decisionTimeout bounds how long a request may wait for a verdict. An
// unanswered request fails closed at this deadline instead of hanging until the
// client disconnects.
const decisionTimeout = 900 * time.Second

// decider routes every permission request to the pod's in-process registry.
type decider struct {
	registry claudelib.PermissionDecider
}

// NewDecider returns a PermissionDecider that registers every request with
// registry, which is the decider the pod's own /permission endpoint serves. The
// request's Source is not consulted: an A2A turn and a /prompt turn both park in
// the same registry and are answered by the same route.
func NewDecider(registry claudelib.PermissionDecider) claudelib.PermissionDecider {
	return &decider{
		registry: registry,
	}
}

// DecidePermission registers request with the registry and blocks until a
// verdict arrives or the turn context ends. An unanswered request is denied at
// decisionTimeout; any other registry error is returned unchanged.
func (d *decider) DecidePermission(
	ctx context.Context,
	request claudelib.PermissionRequest,
) (claudelib.PermissionDecision, error) {
	waitCtx, cancel := context.WithTimeout(ctx, decisionTimeout)
	defer cancel()

	decision, err := d.registry.DecidePermission(waitCtx, request)
	if err != nil {
		if stderrors.Is(err, context.DeadlineExceeded) {
			return claudelib.PermissionDecision{
				Allow:   false,
				Message: "permission request timed out",
			}, nil
		}
		return decision, err
	}
	return decision, nil
}
