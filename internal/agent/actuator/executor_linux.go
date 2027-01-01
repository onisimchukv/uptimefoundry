// SPDX-License-Identifier: Apache-2.0
//go:build linux

package actuator

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const defaultCommandTimeout = 30 * time.Second

func defaultCommandRunner(ctx context.Context, name string, args ...string) (string, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultCommandTimeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // G204: executing operator-approved remediation commands is the actuator's purpose
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		if trimmed != "" {
			return trimmed, fmt.Errorf("command %s %s failed: %w: %s", name, strings.Join(args, " "), err, trimmed)
		}
		return "", fmt.Errorf("command %s %s failed: %w", name, strings.Join(args, " "), err)
	}
	return trimmed, nil
}
