// SPDX-License-Identifier: Apache-2.0
//go:build !linux

package actuator

import (
	"context"
	"fmt"
	"runtime"
	"strings"
)

func defaultCommandRunner(_ context.Context, name string, args ...string) (string, error) {
	return "", fmt.Errorf("live remediation command %q (%s) is only supported on linux (current os: %s)", name, strings.Join(args, " "), runtime.GOOS)
}
