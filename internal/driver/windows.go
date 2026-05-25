//go:build windows

package driver

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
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
	if err := wslSh("true"); err != nil {
		return errors.New("WSL2 is installed, but no usable Linux distro is ready; install one with `wsl --install Ubuntu`, finish its first-run setup, then rerun the packjail installer")
	}
	if err := wslSh("command -v packjail >/dev/null 2>&1"); err != nil {
		return errors.New("packjail is not installed inside the default WSL2 distro; rerun the Windows installer or install the Linux packjail binary inside WSL")
	}
	if err := wslSh("command -v bwrap >/dev/null 2>&1"); err != nil {
		return errors.New("bubblewrap is not installed inside the default WSL2 distro; rerun the Windows installer or install bubblewrap inside WSL")
	}
	return nil
}

func wslSh(script string) error {
	return wslRun("-e", "sh", "-lc", script)
}

func wslRun(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "wsl", args...).Run()
}

func (d windowsDriver) Spawn(ctx context.Context, spec Spec) (int, error) {
	// v1 strategy: re-exec packjail inside the default WSL2
	// distro and let the Linux driver do the real work. We assume
	// packjail is installed inside the distro too.
	args := append([]string{"-e", "sh", "-lc", `exec packjail "$@"`, "packjail"}, spec.Argv...)
	if spec.Verbose {
		fmt.Fprintln(spec.Stderr, "[packjail] re-executing inside WSL2")
	}
	cmd := exec.CommandContext(ctx, "wsl", args...)
	// The inner Linux packjail recomputes the sandbox env; WSL needs
	// its normal Linux PATH here to find packjail and package tools.
	cmd.Stdin = spec.Stdin
	cmd.Stdout = spec.Stdout
	cmd.Stderr = spec.Stderr
	cmd.Dir = spec.ProjectRoot
	return runCmd(ctx, cmd)
}
