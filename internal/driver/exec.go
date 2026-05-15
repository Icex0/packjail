package driver

import (
	"context"
	"errors"
	"os/exec"
)

// runCmd runs the prepared *exec.Cmd and returns the child's exit code
// (0 on clean exit, non-zero per the OS). A non-nil error indicates a
// setup failure (binary not found, fork failed) rather than child
// non-zero exit.
func runCmd(ctx context.Context, cmd *exec.Cmd) (int, error) {
	if err := cmd.Start(); err != nil {
		return -1, err
	}

	doneCh := make(chan error, 1)
	go func() { doneCh <- cmd.Wait() }()

	select {
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		<-doneCh
		return -1, ctx.Err()
	case err := <-doneCh:
		if err == nil {
			return 0, nil
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), nil
		}
		return -1, err
	}
}
