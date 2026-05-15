package driver

import (
	"slices"
	"strings"
	"testing"

	"github.com/Icex0/packjail/internal/policy"
)

func TestBuildContainerArgsHardenedShape(t *testing.T) {
	args, err := buildContainerArgs(containerRuntime{Binary: "docker", Kind: "docker"}, Spec{
		Argv:         []string{"npm", "ci"},
		ProjectRoot:  "/work/project",
		HomeOverride: "/tmp/packjail-home",
		ExtraReadOnlyMounts: []string{
			"/Users/alice/.npmrc",
		},
		Env: []string{
			"PATH=/usr/bin",
			"HOME=/Users/alice",
			"HTTP_PROXY=http://packjail-proxy:38080",
			"NPM_CONFIG_LOGLEVEL=warn",
		},
		Policy: policy.V1,
	}, "packjail-testnet")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"run",
		"--rm",
		"--read-only",
		"--cap-drop=ALL",
		"no-new-privileges",
		"packjail-testnet",
		"/work/project:/workspace:rw",
		"/tmp/packjail-home:/home/packjail:rw",
		"/Users/alice/.npmrc:/home/packjail/.npmrc:ro",
		"HOME=/home/packjail",
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"TMPDIR=/tmp",
		"HTTP_PROXY=http://packjail-proxy:38080",
		defaultContainerImage,
		"npm",
		"ci",
	} {
		if !slices.Contains(args, want) {
			t.Fatalf("container args missing %q: %v", want, args)
		}
	}
	joined := strings.Join(args, "\x00")
	for _, blocked := range []string{"HOME=/Users/alice", "PATH=/usr/bin"} {
		if strings.Contains(joined, blocked) {
			t.Fatalf("container args should not include host env %q: %v", blocked, args)
		}
	}
}

func TestBuildContainerArgsInsecureNetworkStripsProxyEnv(t *testing.T) {
	args, err := buildContainerArgs(containerRuntime{Binary: "docker", Kind: "docker"}, Spec{
		Argv:            []string{"npm", "ci"},
		ProjectRoot:     "/work/project",
		HomeOverride:    "/tmp/packjail-home",
		InsecureNetwork: true,
		Env: []string{
			"HTTP_PROXY=http://127.0.0.1:1234",
			"HTTPS_PROXY=http://127.0.0.1:1234",
		},
		Policy: policy.V1,
	}, "bridge")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, "\x00")
	if !slices.Contains(args, "bridge") {
		t.Fatalf("insecure container args should use bridge: %v", args)
	}
	if strings.Contains(joined, "HTTP_PROXY=http://127.0.0.1:1234") ||
		strings.Contains(joined, "HTTPS_PROXY=http://127.0.0.1:1234") {
		t.Fatalf("insecure container args should strip unusable host proxy env: %v", args)
	}
}

func TestBuildContainerArgsSelectsBunImage(t *testing.T) {
	args, err := buildContainerArgs(containerRuntime{Binary: "docker", Kind: "docker"}, Spec{
		Argv:         []string{"bun", "install"},
		ProjectRoot:  "/work/project",
		HomeOverride: "/tmp/packjail-home",
		Policy:       policy.V1,
	}, "packjail-testnet")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{defaultBunContainerImage, "bun", "install"} {
		if !slices.Contains(args, want) {
			t.Fatalf("container args missing %q: %v", want, args)
		}
	}
	if slices.Contains(args, defaultContainerImage) {
		t.Fatalf("bun command should not use the node image by default: %v", args)
	}
}

func TestBuildContainerArgsPublishesPortsOnLoopback(t *testing.T) {
	args, err := buildContainerArgs(containerRuntime{Binary: "docker", Kind: "docker"}, Spec{
		Argv:         []string{"bun", "run", "dev"},
		ProjectRoot:  "/work/project",
		HomeOverride: "/tmp/packjail-home",
		PortMappings: []string{"3000:3000"},
		Policy:       policy.V1,
	}, "packjail-testnet")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--publish", "127.0.0.1:3000:3000"} {
		if !slices.Contains(args, want) {
			t.Fatalf("container args missing %q: %v", want, args)
		}
	}
}

func TestBuildContainerArgsUsesKeepIDForPodman(t *testing.T) {
	args, err := buildContainerArgs(containerRuntime{Binary: "podman", Kind: "podman"}, Spec{
		Argv:         []string{"bun", "install"},
		ProjectRoot:  "/work/project",
		HomeOverride: "/tmp/packjail-home",
		Policy:       policy.V1,
	}, "packjail-testnet")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(args, "--userns=keep-id") {
		t.Fatalf("podman should use keep-id user namespace for bind mounts: %v", args)
	}
	for i, a := range args {
		if a == "--user" {
			t.Fatalf("podman should not force numeric host user, got %q in %v", args[i+1], args)
		}
	}
}

func TestContainerVolumeLabelOverride(t *testing.T) {
	t.Setenv("PACKJAIL_VOLUME_LABEL", "Z")
	got := containerVolume("/host/project", "/workspace", "rw", containerRuntime{Kind: "podman"})
	if got != "/host/project:/workspace:rw,Z" {
		t.Fatalf("volume = %q", got)
	}

	t.Setenv("PACKJAIL_VOLUME_LABEL", "z")
	got = containerVolume("/host/project", "/workspace", "ro", containerRuntime{Kind: "podman"})
	if got != "/host/project:/workspace:ro,z" {
		t.Fatalf("volume = %q", got)
	}

	t.Setenv("PACKJAIL_VOLUME_LABEL", "disable")
	got = containerVolume("/host/project", "/workspace", "rw", containerRuntime{Kind: "podman"})
	if got != "/host/project:/workspace:rw" {
		t.Fatalf("volume = %q", got)
	}
}

func TestContainerVolumeLabelDefaultDoesNotAffectDocker(t *testing.T) {
	t.Setenv("PACKJAIL_VOLUME_LABEL", "")
	got := containerVolume("/host/project", "/workspace", "rw", containerRuntime{Kind: "docker"})
	if strings.Contains(got, ",Z") || strings.Contains(got, ",z") {
		t.Fatalf("docker volume should not get SELinux label by default: %q", got)
	}
}

func TestBuildContainerArgsUsesCorepackForPnpmAndYarn(t *testing.T) {
	for _, tc := range []struct {
		name string
		argv []string
	}{
		{name: "pnpm", argv: []string{"pnpm", "install"}},
		{name: "yarn", argv: []string{"yarn", "install"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, err := buildContainerArgs(containerRuntime{Binary: "docker", Kind: "docker"}, Spec{
				Argv:         tc.argv,
				ProjectRoot:  "/work/project",
				HomeOverride: "/tmp/packjail-home",
				Policy:       policy.V1,
			}, "packjail-testnet")
			if err != nil {
				t.Fatal(err)
			}
			imageAt := slices.Index(args, defaultContainerImage)
			if imageAt < 0 || len(args) <= imageAt+2 {
				t.Fatalf("unexpected args: %v", args)
			}
			if args[imageAt+1] != "corepack" || args[imageAt+2] != tc.name {
				t.Fatalf("expected corepack %s after image, got: %v", tc.name, args[imageAt:])
			}
		})
	}
}

func TestSidecarSocatDebugOnlyVerbose(t *testing.T) {
	args := buildProxySidecarArgs(containerRuntime{Kind: "docker"}, "sidecar", "net", "docker.io/alpine/socat:latest", "host.docker.internal", "1234", false)
	imageAt := slices.Index(args, "docker.io/alpine/socat:latest")
	if imageAt < 0 {
		t.Fatalf("missing sidecar image: %v", args)
	}
	if slices.Contains(args[imageAt+1:], "-d") {
		t.Fatalf("normal sidecar should not enable socat debug logs: %v", args)
	}
	args = buildProxySidecarArgs(containerRuntime{Kind: "docker"}, "sidecar", "net", "docker.io/alpine/socat:latest", "host.docker.internal", "1234", true)
	imageAt = slices.Index(args, "docker.io/alpine/socat:latest")
	if imageAt < 0 {
		t.Fatalf("missing sidecar image: %v", args)
	}
	if count(args[imageAt+1:], "-d") != 2 {
		t.Fatalf("verbose sidecar should pass -d -d to socat: %v", args)
	}
}

func count(xs []string, needle string) int {
	n := 0
	for _, x := range xs {
		if x == needle {
			n++
		}
	}
	return n
}

func TestShortNameHint(t *testing.T) {
	got := shortNameHint(assertErr("short-name resolution enforced but cannot prompt without a TTY"))
	if !strings.Contains(got, "PACKJAIL_PROXY_IMAGE") {
		t.Fatalf("expected short-name hint, got %q", got)
	}
	if got := shortNameHint(assertErr("exit status 125")); got != "" {
		t.Fatalf("unexpected hint: %q", got)
	}
}

type assertErr string

func (e assertErr) Error() string { return string(e) }
