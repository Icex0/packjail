// Package errors formats user-facing failure messages. The goal is
// that every failure tells the user (a) what was blocked, (b) why,
// (c) the one-line fix or the link to file an issue.
//
// Error strings are written in the same voice as the spec section 8
// templates: lowercase first word, no stack traces, no jargon.
package errors

import (
	"fmt"
	"io"
	"strings"

	"github.com/Icex0/packjail/internal/output"
	"github.com/Icex0/packjail/internal/proxy"
)

// BlockedHosts formats a summary of proxy rejections. The writer is
// used only to decide whether to emit color (TTY) or plain text
// (piped); the returned string already includes the prefix on every
// line, in red, so the block is visually attributable to packjail
// rather than mistaken for npm output.
func BlockedHosts(w io.Writer, rs []proxy.Rejection) string {
	if len(rs) == 0 {
		return ""
	}
	p := output.ErrorPrefix(w)
	var b strings.Builder
	b.WriteByte('\n')
	fmt.Fprintf(&b, "%s Blocked network requests during this install\n", p)
	for _, r := range rs {
		method := r.Method
		if method == "" {
			method = "CONNECT"
		}
		fmt.Fprintf(&b, "%s   %s %s — %s", p, method, r.Host, r.Reason)
		if r.Count > 1 {
			fmt.Fprintf(&b, " (×%d)", r.Count)
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "%s\n", p)
	fmt.Fprintf(&b, "%s If you trust one of these hosts, allow it for this project:\n", p)
	fmt.Fprintf(&b, "%s   echo \"<hostname>\" >> .packjail-allow\n", p)
	return b.String()
}

// NoDriver formats the "your platform driver is missing dependencies"
// error. The writer is used only to decide whether to color the prefix.
func NoDriver(w io.Writer, driverName string, cause error) error {
	return fmt.Errorf("%s %s driver is unavailable: %w", output.ErrorPrefix(w), driverName, cause)
}

// NoProjectRoot formats the "couldn't find package.json" error.
func NoProjectRoot(w io.Writer, startDir string) error {
	return fmt.Errorf(
		"%s no package.json found in %s or any parent directory.\n"+
			"  Run packjail from inside a project containing package.json.",
		output.ErrorPrefix(w),
		startDir,
	)
}
