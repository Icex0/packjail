package driver

// Backend selects the enforcement backend.
type Backend string

const (
	BackendAuto      Backend = ""
	BackendHost      Backend = "host"
	BackendContainer Backend = "container"
)

// Select returns the requested driver. The host backend is the legacy
// platform sandbox: sandbox-exec on macOS, bubblewrap on Linux, WSL2
// re-exec on Windows. The container backend is runtime-selected at
// execution time (Docker-compatible CLI, Podman preferred where useful).
func Select(backend Backend) (Driver, error) {
	var d Driver
	switch backend {
	case BackendAuto, BackendHost:
		d = newPlatformDriver()
	case BackendContainer:
		d = newContainerDriver()
	default:
		return nil, ErrUnsupportedBackend
	}
	if d == nil {
		return nil, ErrUnsupportedPlatform
	}
	return d, nil
}
