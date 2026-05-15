// Package driver wraps the OS-specific sandbox launcher. There is one
// implementation per supported OS, gated by build tags. Select returns
// the appropriate driver for the current platform.
package driver

import (
	"context"
	"errors"
	"io"

	"github.com/Icex0/packjail/internal/policy"
)

// Spec is the per-invocation input to a Driver. It captures everything
// the launcher needs to construct a sandbox.
type Spec struct {
	// Argv is the command and arguments to run inside the sandbox.
	// Argv[0] is resolved against PATH inside the sandbox.
	Argv []string

	// Env is the already-filtered set of "KEY=VALUE" strings to pass
	// through.
	Env []string

	// ProjectRoot is the absolute path to the package.json directory.
	// Mounted read-write into the sandbox.
	ProjectRoot string

	// HomeOverride is an absolute path to a fresh, empty directory
	// that should be presented as $HOME inside the sandbox. The
	// caller creates and removes it.
	HomeOverride string

	// ExtraReadOnlyMounts are additional host paths to expose
	// read-only (e.g. ~/.npmrc when --allow-user-npmrc is set).
	ExtraReadOnlyMounts []string

	// ToolReadOnlyPaths are resolved toolchain paths needed to run
	// the selected package manager without exposing entire prefixes.
	ToolReadOnlyPaths []string

	// ProxyAddr is the "127.0.0.1:NNNN" the sandbox must reach for
	// network access. The caller has already plumbed it into Env.
	ProxyAddr string

	// ProxyTargetAddr is the host-side proxy address a trusted
	// container sidecar should forward to. It differs from ProxyAddr
	// because the workload sees the sidecar alias, not the host.
	ProxyTargetAddr string

	// ProxySocketPath is a host Unix socket for the Linux network
	// namespace relay. Empty on platforms that can directly restrict
	// TCP egress to ProxyAddr.
	ProxySocketPath string

	// HelperPath is the current packjail executable, mounted into
	// Linux bwrap when the namespace relay is needed.
	HelperPath string

	// InsecureNetwork permits legacy Linux behavior without a network
	// namespace. It should stay false for the default secure path.
	InsecureNetwork bool

	// PortMappings are explicit runtime/dev server ports to publish.
	// Drivers should bind host ports to loopback only.
	PortMappings []string

	// Policy is the active policy. Drivers consult it for path lists
	// and timeouts.
	Policy policy.Policy

	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	// Verbose enables driver-level diagnostic output to Stderr.
	Verbose bool
}

// Driver is implemented per OS. Implementations live in files with
// build tags so each OS only compiles what it can run.
type Driver interface {
	// Name returns a stable identifier for diagnostics ("bubblewrap",
	// "sandbox-exec", "wsl2-reexec", "stub").
	Name() string

	// Available reports whether the host has the dependencies the
	// driver needs (e.g. bwrap on Linux). Returns nil when usable.
	Available() error

	// Spawn runs Spec.Argv inside the sandbox and returns the child's
	// exit code. The error is non-nil only for setup failures, not
	// for non-zero child exits.
	Spawn(ctx context.Context, spec Spec) (exitCode int, err error)
}

// ErrUnsupportedPlatform is returned by Select on platforms with no
// usable driver.
var ErrUnsupportedPlatform = errors.New("packjail does not support this platform")

// ErrUnsupportedBackend is returned when the user names an unknown
// backend.
var ErrUnsupportedBackend = errors.New("packjail does not support this backend")
