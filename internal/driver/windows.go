//go:build windows

package driver

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
)

// windowsDriver detects WSL2 and re-execs packjail inside it.
// Native AppContainer support is post-v1.
type windowsDriver struct{}

func newPlatformDriver() Driver { return &windowsDriver{} }

func (windowsDriver) Name() string { return "wsl2-reexec" }

func (windowsDriver) Available() error {
	if _, err := exec.LookPath("wsl"); err != nil {
		return errors.New("WSL2 is not available on this system; install it from https://learn.microsoft.com/windows/wsl/install")
	}
	return nil
}

func (d windowsDriver) Spawn(ctx context.Context, spec Spec) (int, error) {
	// v1 strategy: re-exec packjail inside the default WSL2
	// distro and let the Linux driver do the real work. We assume
	// packjail is installed inside the distro too.
	args := append([]string{"-e", "packjail"}, spec.Argv...)
	if spec.Verbose {
		fmt.Fprintln(spec.Stderr, "[packjail] re-executing inside WSL2")
	}
	cmd := exec.CommandContext(ctx, "wsl", args...)
	cmd.Env = spec.Env
	cmd.Stdin = spec.Stdin
	cmd.Stdout = spec.Stdout
	cmd.Stderr = spec.Stderr
	cmd.Dir = spec.ProjectRoot
	return runCmd(ctx, cmd)
}
