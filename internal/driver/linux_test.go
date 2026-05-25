//go:build linux

package driver

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Icex0/packjail/internal/policy"
)

func TestBuildBwrapArgsSecureNetworkRelay(t *testing.T) {
	args := buildBwrapArgs(Spec{
		Argv:            []string{"npm", "ci"},
		ProjectRoot:     "/work/project",
		HomeOverride:    "/tmp/packjail-home",
		ProxyAddr:       "127.0.0.1:38080",
		ProxySocketPath: "/tmp/packjail-home/proxy.sock",
		HelperPath:      "/usr/local/bin/packjail",
		Policy:          policy.V1,
	})

	for _, want := range []string{
		"--die-with-parent",
		"--new-session",
		"--unshare-user",
		"--unshare-pid",
		"--unshare-ipc",
		"--unshare-uts",
		"--unshare-cgroup-try",
		"--cap-drop",
		"ALL",
		"--unshare-net",
		"--clearenv",
		"--ro-bind",
		"/usr/local/bin/packjail",
		"/packjail-helper",
		"__packjail-relay",
		"/tmp/packjail-home/proxy.sock",
		"127.0.0.1:38080",
	} {
		if !slices.Contains(args, want) {
			t.Fatalf("bwrap args missing %q: %v", want, args)
		}
	}
}

func TestBuildBwrapArgsInsecureNetworkOmitsNetns(t *testing.T) {
	args := buildBwrapArgs(Spec{
		Argv:            []string{"npm", "ci"},
		ProjectRoot:     "/work/project",
		HomeOverride:    "/tmp/packjail-home",
		InsecureNetwork: true,
		Policy:          policy.V1,
	})
	if slices.Contains(args, "--unshare-net") {
		t.Fatalf("insecure network args should omit --unshare-net: %v", args)
	}
	if slices.Contains(args, "__packjail-relay") {
		t.Fatalf("insecure network args should not use relay: %v", args)
	}
}

func TestBuildBwrapArgsBindsHomeInstalledTool(t *testing.T) {
	bunPath := filepath.Join(t.TempDir(), ".bun", "bin", "bun")
	if err := os.MkdirAll(filepath.Dir(bunPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bunPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	args := buildBwrapArgs(Spec{
		Argv:              []string{"bun", "install"},
		ProjectRoot:       "/work/project",
		HomeOverride:      "/tmp/packjail-home",
		ToolReadOnlyPaths: []string{bunPath},
		Policy:            policy.V1,
	})
	for _, want := range []string{
		"--dir",
		"--ro-bind",
		filepath.Dir(bunPath),
		bunPath,
	} {
		if !slices.Contains(args, want) {
			t.Fatalf("bwrap args missing %q: %v", want, args)
		}
	}
}

func TestBuildBwrapArgsSkipsToolAlreadyCoveredByPolicy(t *testing.T) {
	args := buildBwrapArgs(Spec{
		Argv:              []string{"npm", "ci"},
		ProjectRoot:       "/work/project",
		HomeOverride:      "/tmp/packjail-home",
		ToolReadOnlyPaths: []string{"/usr/bin/npm"},
		Policy:            policy.V1,
	})
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "--ro-bind" && args[i+1] == "/usr/bin/npm" {
			t.Fatalf("tool under /usr should already be covered by policy: %v", args)
		}
	}
}
