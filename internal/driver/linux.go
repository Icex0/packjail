//go:build linux

package driver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// linuxDriver runs the install inside bubblewrap (bwrap). bwrap gives
// us cheap user-namespace sandboxing without requiring root.
type linuxDriver struct{}

func newPlatformDriver() Driver { return &linuxDriver{} }

func (linuxDriver) Name() string { return "bubblewrap" }

func (linuxDriver) Available() error {
	if _, err := exec.LookPath("bwrap"); err != nil {
		return errors.New("bubblewrap (bwrap) is not installed; install it with your package manager (e.g. apt install bubblewrap)")
	}
	return nil
}

func (d linuxDriver) Spawn(ctx context.Context, spec Spec) (int, error) {
	args := buildBwrapArgs(spec)
	if spec.Verbose {
		fmt.Fprintln(spec.Stderr, "[packjail] bwrap "+strings.Join(args, " "))
	}
	cmd := exec.CommandContext(ctx, "bwrap", args...)
	cmd.Env = spec.Env
	cmd.Stdin = spec.Stdin
	cmd.Stdout = spec.Stdout
	cmd.Stderr = spec.Stderr
	cmd.Dir = "/" // sandbox cwd is set via --chdir below
	return runCmd(ctx, cmd)
}

// buildBwrapArgs assembles the bwrap argument vector. We keep this in
// its own function so it can be unit-tested without invoking bwrap.
func buildBwrapArgs(spec Spec) []string {
	a := []string{
		"--die-with-parent",
		"--new-session",
		"--unshare-user",
		"--unshare-pid",
		"--unshare-ipc",
		"--unshare-uts",
		"--unshare-cgroup-try",
		"--cap-drop", "ALL",
		"--proc", "/proc",
		"--dev", "/dev",
		"--tmpfs", "/tmp",
	}
	if !spec.InsecureNetwork {
		a = append(a, "--unshare-net")
	}

	for _, p := range spec.Policy.ReadOnlyPaths {
		if _, err := os.Stat(p); err == nil {
			a = append(a, "--ro-bind", p, p)
		}
	}

	// Fresh empty $HOME on a tmpfs.
	if spec.HomeOverride != "" {
		a = append(a, "--bind", spec.HomeOverride, spec.HomeOverride)
	}

	// Project root, read-write.
	a = append(a, "--bind", spec.ProjectRoot, spec.ProjectRoot)

	for _, p := range spec.ExtraReadOnlyMounts {
		if _, err := os.Stat(p); err == nil {
			a = append(a, "--ro-bind", p, p)
		}
	}
	for _, p := range spec.ToolReadOnlyPaths {
		if _, err := os.Stat(p); err == nil {
			if pathCoveredByPolicy(p, spec.Policy.ReadOnlyPaths) {
				continue
			}
			for _, dir := range parentDirs(p) {
				a = append(a, "--dir", dir)
			}
			a = append(a, "--ro-bind", p, p)
		}
	}

	argv := spec.Argv
	if spec.ProxySocketPath != "" {
		if spec.HelperPath != "" {
			exe := spec.HelperPath
			if resolved, err := filepath.EvalSymlinks(exe); err == nil {
				exe = resolved
			}
			const helperPath = "/packjail-helper"
			a = append(a, "--ro-bind", exe, helperPath)
			argv = append([]string{helperPath, "__packjail-relay", spec.ProxySocketPath, spec.ProxyAddr, "--"}, spec.Argv...)
		}
	}

	a = append(a,
		"--chdir", spec.ProjectRoot,
		"--clearenv",
	)
	for _, kv := range spec.Env {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		a = append(a, "--setenv", kv[:eq], kv[eq+1:])
	}

	a = append(a, "--")
	a = append(a, argv...)
	return a
}

func parentDirs(p string) []string {
	p = filepath.Clean(p)
	var dirs []string
	for {
		p = filepath.Dir(p)
		if p == "." || p == "/" || p == "" {
			break
		}
		dirs = append(dirs, p)
	}
	for i, j := 0, len(dirs)-1; i < j; i, j = i+1, j-1 {
		dirs[i], dirs[j] = dirs[j], dirs[i]
	}
	return dirs
}

func pathCoveredByPolicy(p string, roots []string) bool {
	p = filepath.Clean(p)
	for _, root := range roots {
		root = filepath.Clean(root)
		if p == root || strings.HasPrefix(p, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
