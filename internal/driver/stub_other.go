//go:build !linux && !darwin && !windows

package driver

// newPlatformDriver returns nil on platforms we don't support, which
// causes Select to return ErrUnsupportedPlatform. The build still
// succeeds so cross-compilation tooling can report the gap cleanly.
func newPlatformDriver() Driver { return nil }
