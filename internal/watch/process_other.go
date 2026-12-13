//go:build !windows && !darwin

package watch

import (
	"context"
	"os/exec"
)

func hideCommandWindow(*exec.Cmd) {}

func checkRequirements() string { return "" }

func cliCommand(ctx context.Context, args ...string) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "npx", append([]string{"--yes", cliPackage}, args...)...), nil
}
