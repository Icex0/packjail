//go:build darwin

package driver

import (
	"strings"
	"testing"

	"github.com/Icex0/packjail/internal/policy"
)

func TestMacOSProfileDoesNotExposeHostPrivateOrUnixSockets(t *testing.T) {
	profile := buildMacOSProfile(Spec{
		ProjectRoot:  "/private/tmp/project",
		HomeOverride: "/private/var/folders/packjail-home",
		ProxyAddr:    "127.0.0.1:12345",
		Policy:       policy.V1,
	})

	for _, forbidden := range []string{
		`(subpath "/private")`,
		`(subpath "/private/tmp")`,
		`(subpath "/private/var/run")`,
		`(literal "/private/var/run")`,
		`(subpath "/opt/homebrew")`,
		`(subpath "/usr/local")`,
		`(subpath "/opt")`,
		`(subpath "/")`,
		`(subpath "/Library")`,
		`remote unix-socket`,
		`(allow process-exec*)`,
	} {
		if strings.Contains(profile, forbidden) {
			t.Fatalf("macOS profile contains forbidden rule %q:\n%s", forbidden, profile)
		}
	}

	for _, required := range []string{
		`(subpath "/private/etc")`,
		`(subpath "/private/tmp/project")`,
		`(subpath "/private/var/folders/packjail-home")`,
		`(allow process-exec)`,
		`(allow file-read-metadata`,
		`(literal "/private")`,
		`(literal "/private/tmp")`,
		`(allow network-outbound (remote ip "localhost:12345"))`,
	} {
		if !strings.Contains(profile, required) {
			t.Fatalf("macOS profile missing required rule %q:\n%s", required, profile)
		}
	}
}
