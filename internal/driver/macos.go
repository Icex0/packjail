//go:build darwin

package driver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// macosDriver runs the install inside sandbox-exec with a generated
// SBPL profile.
//
// sandbox-exec is publicly deprecated by Apple but still functional
// as of macOS 14/15 and used by Apple's own tooling. We document this
// risk in the README; if it stops working, the fallback is Docker.
type macosDriver struct{}

func newPlatformDriver() Driver { return &macosDriver{} }

func (macosDriver) Name() string { return "sandbox-exec" }

func (macosDriver) Available() error {
	if _, err := exec.LookPath("sandbox-exec"); err != nil {
		return errors.New("sandbox-exec is not available; packjail requires macOS with sandbox-exec installed")
	}
	return nil
}

func (d macosDriver) Spawn(ctx context.Context, spec Spec) (int, error) {
	profile := buildMacOSProfile(spec)

	tmp, err := os.CreateTemp("", "packjail-*.sb")
	if err != nil {
		return -1, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(profile); err != nil {
		tmp.Close()
		return -1, err
	}
	tmp.Close()

	if spec.Verbose {
		fmt.Fprintln(spec.Stderr, "[packjail] sandbox-exec profile at "+tmp.Name())
		fmt.Fprintln(spec.Stderr, profile)
	}

	args := append([]string{"-f", tmp.Name()}, spec.Argv...)
	cmd := exec.CommandContext(ctx, "sandbox-exec", args...)
	cmd.Env = spec.Env
	cmd.Stdin = spec.Stdin
	cmd.Stdout = spec.Stdout
	cmd.Stderr = spec.Stderr
	cmd.Dir = spec.ProjectRoot
	return runCmd(ctx, cmd)
}
