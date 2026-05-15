//go:build darwin

package driver

import (
	"fmt"
	"strings"
)

// portOf extracts the port from a "host:port" string. Returns the
// input unchanged if no colon is found (defensive — Spec.ProxyAddr
// always has a port in practice).
func portOf(addr string) string {
	if i := strings.LastIndexByte(addr, ':'); i >= 0 {
		return addr[i+1:]
	}
	return addr
}

// buildMacOSProfile generates an SBPL (Sandbox Profile Language)
// profile for the given Spec. SBPL is a Scheme-flavored DSL; we keep
// the generated profile small and human-readable so failures can be
// diagnosed by reading it.
//
// Default-deny: only the explicit allow-rules let traffic through.
func buildMacOSProfile(spec Spec) string {
	var b strings.Builder
	b.WriteString("(version 1)\n(deny default)\n\n")

	b.WriteString("(allow process-fork)\n")
	b.WriteString("(allow process-exec)\n")
	b.WriteString("(allow signal (target self))\n")
	b.WriteString("(allow sysctl-read)\n")
	b.WriteString("\n")

	b.WriteString("(allow file-read*\n")
	for _, p := range spec.Policy.ReadOnlyPaths {
		fmt.Fprintf(&b, "  (subpath %q)\n", p)
	}
	// macOS-specific essentials.
	for _, p := range []string{
		"/System",
		// /etc is a symlink to /private/etc on macOS. Expose the
		// target read-only without exposing all of /private, which
		// contains host tmp/run sockets such as Docker and launchd.
		"/private/etc",
	} {
		fmt.Fprintf(&b, "  (subpath %q)\n", p)
	}
	fmt.Fprintf(&b, "  (subpath %q)\n", spec.ProjectRoot)
	if spec.HomeOverride != "" {
		fmt.Fprintf(&b, "  (subpath %q)\n", spec.HomeOverride)
	}
	for _, p := range spec.ExtraReadOnlyMounts {
		fmt.Fprintf(&b, "  (subpath %q)\n", p)
	}
	for _, p := range spec.ToolReadOnlyPaths {
		for _, a := range ancestors(p) {
			fmt.Fprintf(&b, "  (literal %q)\n", a)
		}
		fmt.Fprintf(&b, "  (subpath %q)\n", p)
	}
	// dyld and the loader stat the filesystem root during process
	// startup — without an explicit literal "/" rule the process is
	// killed with SIGABRT before main().
	fmt.Fprintf(&b, "  (literal %q)\n", "/")
	for _, p := range []string{
		"/opt", "/opt/homebrew", "/opt/homebrew/bin", "/opt/homebrew/sbin",
		"/opt/homebrew/Cellar", "/opt/homebrew/opt", "/opt/homebrew/lib",
		"/opt/homebrew/lib/node_modules", "/opt/homebrew/etc",
		"/usr/local", "/usr/local/bin", "/usr/local/sbin", "/usr/local/Cellar",
		"/usr/local/opt", "/usr/local/lib", "/usr/local/lib/node_modules",
		"/usr/local/etc",
	} {
		fmt.Fprintf(&b, "  (literal %q)\n", p)
	}
	for _, p := range []string{"/dev/null", "/dev/zero", "/dev/urandom", "/dev/random", "/dev/tty"} {
		fmt.Fprintf(&b, "  (literal %q)\n", p)
	}
	// /var/select is the macOS-managed symlink that points at the
	// active Command Line Tools install. Packages whose prepare /
	// postinstall scripts probe Xcode tooling (husky-using projects
	// like preact, many node-gyp builds) call `xcode-select`, which
	// in turn reads /var/select/developer_dir. Read-only access is
	// the minimum needed for those probes to succeed; it doesn't
	// expand attacker capability beyond what /usr already gives.
	fmt.Fprintf(&b, "  (subpath %q)\n", "/var/select")
	fmt.Fprintf(&b, "  (subpath %q)\n", "/private/var/select")
	// /tmp is a symlink to /private/tmp on macOS. We already allow
	// tools to read /tmp itself, but TMPDIR/TMP/TEMP point at the
	// sandbox home so host tmp contents and sockets are not exposed.
	fmt.Fprintf(&b, "  (literal %q)\n", "/tmp")
	b.WriteString(")\n\n")

	b.WriteString("(allow file-read-metadata\n")
	for _, p := range append(ancestors(spec.ProjectRoot), spec.ProjectRoot) {
		fmt.Fprintf(&b, "  (literal %q)\n", p)
	}
	if spec.HomeOverride != "" {
		for _, p := range append(ancestors(spec.HomeOverride), spec.HomeOverride) {
			fmt.Fprintf(&b, "  (literal %q)\n", p)
		}
	}
	b.WriteString(")\n\n")

	b.WriteString("(allow file-write*\n")
	fmt.Fprintf(&b, "  (subpath %q)\n", spec.ProjectRoot)
	if spec.HomeOverride != "" {
		fmt.Fprintf(&b, "  (subpath %q)\n", spec.HomeOverride)
	}
	fmt.Fprintf(&b, "  (literal %q)\n", "/dev/null")
	fmt.Fprintf(&b, "  (literal %q)\n", "/dev/tty")
	b.WriteString(")\n\n")

	// Network: only the loopback proxy is reachable. The proxy
	// enforces the actual hostname allowlist. SBPL only accepts
	// "localhost" or "*" as the host in (remote ip ...) — IP
	// literals are rejected — so we restrict by port instead.
	if spec.ProxyAddr != "" {
		port := portOf(spec.ProxyAddr)
		fmt.Fprintf(&b, "(allow network-outbound (remote ip \"localhost:%s\"))\n", port)
	}
	b.WriteString("(allow network-bind (local ip))\n")

	return b.String()
}

func ancestors(p string) []string {
	p = strings.TrimRight(p, "/")
	var out []string
	for {
		i := strings.LastIndexByte(p, '/')
		if i <= 0 {
			return out
		}
		p = p[:i]
		if p == "" || p == "/" {
			return out
		}
		out = append(out, p)
	}
}
