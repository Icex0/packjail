//go:build windows

package output

import (
	"os"
	"syscall"
)

// enableVirtualTerminalProcessing is the Win32 console mode flag that
// makes ANSI escape sequences (the kind we use for color) actually
// render instead of printing as literal "\x1b[96m" garbage. Modern
// Windows terminals support it once it's switched on; older ones
// (legacy cmd.exe, pre-1809 Windows 10) silently ignore SetConsoleMode
// and our color logic falls back to plain text via the TTY check.
const enableVirtualTerminalProcessing = 0x0004

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleMode = kernel32.NewProc("SetConsoleMode")
)

func init() {
	enableVT(os.Stdout)
	enableVT(os.Stderr)
}

func enableVT(f *os.File) {
	handle := syscall.Handle(f.Fd())
	var mode uint32
	if err := syscall.GetConsoleMode(handle, &mode); err != nil {
		return // not a console handle, nothing to enable
	}
	procSetConsoleMode.Call(uintptr(handle), uintptr(mode|enableVirtualTerminalProcessing))
}
