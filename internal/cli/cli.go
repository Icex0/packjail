// Package cli is the user-facing argument parser. It separates
// packjail's own flags from the wrapped command's argv, then
// dispatches to the sandbox orchestrator.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Icex0/packjail/internal/driver"
	"github.com/Icex0/packjail/internal/project"
	"github.com/Icex0/packjail/internal/sandbox"
	"github.com/Icex0/packjail/internal/shellsetup"
	"github.com/Icex0/packjail/internal/version"
)

// Invocation captures one parsed command line. It's the input to Run.
type Invocation struct {
	AllowUserNpmrc       bool
	AllowRegistryAuth    bool
	AllowInsecureNetwork bool
	Backend              driver.Backend
	PortMappings         []string
	RuntimeCommand       bool
	AllowHosts           []string
	Timeout              time.Duration
	MinimumPackageAge    time.Duration
	MinimumPackageAgeSet bool
	SkipMinimumAge       bool
	Verbose              bool
	DryRun               bool
	ShowHelp             bool
	ShowVersion          bool

	// Argv is the wrapped command (e.g. ["npm", "ci"]). May be empty
	// if the user only asked for --help or --version.
	Argv []string
}

// Run is the program entrypoint. It parses os-level inputs, dispatches
// to the sandbox, and returns the desired process exit code.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	inv, err := Parse(args)
	if err != nil {
		fmt.Fprintln(stderr, "[packjail] "+err.Error())
		fmt.Fprintln(stderr, "Try 'packjail --help' for more information.")
		return 2
	}
	if inv.ShowVersion {
		fmt.Fprintln(stdout, "packjail "+version.String())
		return 0
	}
	if inv.ShowHelp || len(inv.Argv) == 0 {
		fmt.Fprint(stdout, helpText)
		if len(inv.Argv) == 0 && !inv.ShowHelp {
			return 2
		}
		return 0
	}
	if handled, code := handleMetaCommand(inv, stdout, stderr); handled {
		return code
	}
	if err := normalizeRuntimeCommand(&inv); err != nil {
		fmt.Fprintln(stderr, "[packjail] "+err.Error())
		fmt.Fprintln(stderr, "Try 'packjail --help' for more information.")
		return 2
	}

	mgr := project.FromCommand(inv.Argv[0])
	if !inv.RuntimeCommand && !mgr.IsKnown() {
		fmt.Fprintf(stderr, "[packjail] warning — %q is not a recognized package manager (supported: npm, pnpm, yarn, bun); continuing anyway\n", inv.Argv[0])
	}

	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "[packjail] cannot determine working directory: "+err.Error())
		return 1
	}
	home, _ := os.UserHomeDir()

	code, err := sandbox.Run(ctx, sandbox.Options{
		Argv:                 inv.Argv,
		WorkDir:              wd,
		HomeDir:              home,
		HostEnv:              os.Environ(),
		AllowUserNpmrc:       inv.AllowUserNpmrc,
		AllowRegistryAuth:    inv.AllowRegistryAuth,
		AllowInsecureNetwork: inv.AllowInsecureNetwork,
		Backend:              inv.Backend,
		PortMappings:         inv.PortMappings,
		ExtraAllowHosts:      inv.AllowHosts,
		Timeout:              inv.Timeout,
		MinimumPackageAge:    inv.MinimumPackageAge,
		MinimumPackageAgeSet: inv.MinimumPackageAgeSet,
		SkipMinimumAge:       inv.SkipMinimumAge,
		Verbose:              inv.Verbose,
		DryRun:               inv.DryRun,
		Stdin:                stdin,
		Stdout:               stdout,
		Stderr:               stderr,
	})
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		if code == 0 {
			code = 1
		}
	}
	return code
}

func handleMetaCommand(inv Invocation, stdout, stderr io.Writer) (bool, int) {
	if len(inv.Argv) == 0 {
		return false, 0
	}
	action := inv.Argv[0]
	if action != "setup" && action != "teardown" {
		return false, 0
	}
	if len(inv.Argv) != 1 {
		fmt.Fprintf(stderr, "[packjail] %s does not accept arguments\n", action)
		fmt.Fprintln(stderr, "Try 'packjail --help' for more information.")
		return true, 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(stderr, "[packjail] cannot determine home directory: "+err.Error())
		return true, 1
	}
	var files []string
	switch action {
	case "setup":
		files, err = shellsetup.Setup(home, "")
	case "teardown":
		files, err = shellsetup.Teardown(home)
	}
	if err != nil {
		fmt.Fprintf(stderr, "[packjail] shell %s failed: %v\n", action, err)
		return true, 1
	}
	fmt.Fprint(stdout, shellsetup.FormatResult(action, files))
	return true, 0
}

func normalizeRuntimeCommand(inv *Invocation) error {
	if len(inv.Argv) == 0 {
		return nil
	}
	switch inv.Argv[0] {
	case "run":
		if len(inv.Argv) < 2 {
			return errors.New("run requires a command")
		}
		inv.Argv = inv.Argv[1:]
		inv.RuntimeCommand = true
		if inv.Backend == driver.BackendAuto {
			inv.Backend = driver.BackendContainer
		}
	case "dev":
		argv, ports, err := parseDevArgs(inv.Argv[1:])
		if err != nil {
			return err
		}
		if len(argv) == 0 {
			return errors.New("dev requires a command")
		}
		if len(ports) == 0 {
			return errors.New("dev requires at least one --port mapping")
		}
		inv.Argv = argv
		inv.PortMappings = append(inv.PortMappings, ports...)
		inv.RuntimeCommand = true
		if inv.Backend == driver.BackendAuto {
			inv.Backend = driver.BackendContainer
		}
	case "shell":
		if len(inv.Argv) > 1 {
			return errors.New("shell does not accept a command yet")
		}
		inv.Argv = []string{"bash"}
		inv.RuntimeCommand = true
		if inv.Backend == driver.BackendAuto {
			inv.Backend = driver.BackendContainer
		}
	}
	return nil
}

func parseDevArgs(args []string) ([]string, []string, error) {
	var ports []string
	var argv []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			argv = append(argv, args[i+1:]...)
			return argv, ports, nil
		case a == "--port":
			i++
			if i >= len(args) {
				return nil, nil, errors.New("--port requires a value")
			}
			p, err := normalizePortMapping(args[i])
			if err != nil {
				return nil, nil, err
			}
			ports = append(ports, p)
		case strings.HasPrefix(a, "--port="):
			p, err := normalizePortMapping(strings.TrimPrefix(a, "--port="))
			if err != nil {
				return nil, nil, err
			}
			ports = append(ports, p)
		default:
			argv = append(argv, args[i:]...)
			return argv, ports, nil
		}
	}
	return argv, ports, nil
}

func normalizePortMapping(raw string) (string, error) {
	parts := strings.Split(raw, ":")
	if len(parts) == 1 {
		if err := validatePort(parts[0]); err != nil {
			return "", err
		}
		return parts[0] + ":" + parts[0], nil
	}
	if len(parts) == 2 {
		if err := validatePort(parts[0]); err != nil {
			return "", err
		}
		if err := validatePort(parts[1]); err != nil {
			return "", err
		}
		return raw, nil
	}
	return "", fmt.Errorf("invalid port mapping %q; use 3000 or 3000:3000", raw)
}

func validatePort(raw string) error {
	p, err := strconv.Atoi(raw)
	if err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("invalid port %q", raw)
	}
	return nil
}

const helpText = `packjail — run npm/pnpm/yarn/bun installs in a hardened sandbox

USAGE
  packjail [flags] <package-manager> [args...]
  packjail run <command> [args...]
  packjail dev --port <port> <command> [args...]
  packjail shell
  packjail setup
  packjail teardown

EXAMPLES
  packjail npm ci
  packjail npm install lodash
  packjail pnpm add react
  packjail --allow download.cypress.io npm install
  packjail run bun test
  packjail dev --port 3000 bun run dev
  packjail setup
  packjail --verbose npm ci

FLAGS
  --allow-user-npmrc      Mount ~/.npmrc into the sandbox (read-only).
                          Use this if your registry auth token lives
                          in your user-level npmrc.
  --allow-registry-auth   Pass NPM_TOKEN, NODE_AUTH_TOKEN, GITHUB_TOKEN,
                          and GH_TOKEN through to the sandbox. Required
                          for installs from a private npm registry or
                          private GitHub repo. Use a read-only granular
                          access token; if extracted by a malicious
                          postinstall, the token is a working credential
                          for the registry.
  --allow-insecure-network
                          Allow a backend whose network isolation is
                          incomplete. For the container backend, this skips
                          the internal proxy network and uses direct bridge
                          networking.
  --backend <name>         Execution backend: host, container, or auto.
                          auto currently means host. container is an
                          experimental OCI backend.
  --allow <hostname>      Add a hostname to the proxy allowlist for
                          this invocation only. Repeatable.
  --timeout <duration>    Kill the install after this duration. Examples:
                          30m, 10m, 90s. Defaults to 30m.
  --min-package-age <duration>
                          Avoid public npm registry package versions newer
                          than this age. Examples: 48h, 24h, 0. Defaults
                          to 48h. Range/latest installs fall back where the
                          package manager supports native age gating.
  --skip-min-package-age  Disable minimum package age checks.
  --verbose               Print sandbox setup details.
  --dry-run               Print the planned sandbox invocation, exit 0.
  --version               Print the packjail version.
  --help                  Show this message.

PROJECT-LOCAL CONFIG
  .packjail-allow     One hostname per line. Wildcards: *.example.com.
                          Comments with #.
`
