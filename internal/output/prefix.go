// Package output centralizes the user-facing "[packjail]" prefix
// and ANSI coloring so every line we print to a terminal is visually
// attributable to this tool instead of being mistaken for npm/pnpm
// noise.
//
// Coloring rules:
//   - Honor the NO_COLOR convention (https://no-color.org).
//   - Only color when the writer is an actual character device (TTY).
//   - When piped to a file or another process, emit the plain prefix
//     so logs and tests stay grep-able.
//
// Cross-platform: ANSI escapes work on Unix and on modern Windows
// terminals (Windows Terminal, PowerShell 7+) once virtual-terminal
// processing is enabled on the stdout/stderr handle. The Windows-only
// init in init_windows.go enables it.
package output

import (
	"io"
	"os"
)

// Name is the program's name as it appears in the prefix.
const Name = "packjail"

const (
	ansiBrightCyan  = "\x1b[96m"
	ansiBrightGreen = "\x1b[92m"
	ansiBrightRed   = "\x1b[91m"
	ansiReset       = "\x1b[0m"
)

// Prefix returns the bracketed program name for normal info output,
// colored bright-cyan when w is a TTY (unless NO_COLOR is set).
//
// Typical use:
//
//	fmt.Fprintf(os.Stderr, "%s sandboxing %s via %s\n",
//	    output.Prefix(os.Stderr), pm, driver)
func Prefix(w io.Writer) string {
	return wrap(w, "["+Name+"]", ansiBrightCyan)
}

// ErrorPrefix is Prefix in bright red, for blocks/failures the user
// needs to act on. Same TTY/NO_COLOR rules.
func ErrorPrefix(w io.Writer) string {
	return wrap(w, "["+Name+"]", ansiBrightRed)
}

// SuccessPrefix is Prefix in bright green for successful security summaries.
func SuccessPrefix(w io.Writer) string {
	return wrap(w, "["+Name+"]", ansiBrightGreen)
}

func wrap(w io.Writer, plain, color string) string {
	if !useColor(w) {
		return plain
	}
	return color + plain + ansiReset
}

func useColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
