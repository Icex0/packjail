package driver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const defaultContainerImage = "docker.io/library/node:22-bookworm"
const defaultBunContainerImage = "docker.io/oven/bun:1"
const defaultProxySidecarImage = "docker.io/alpine/socat:latest"
const containerProxyListenAddr = "packjail-proxy:38080"

// containerDriver runs commands in an OCI-compatible container runtime.
// Secure mode places the workload on an internal-only network and exposes
// exactly one egress path: a trusted socat sidecar that forwards TCP proxy
// traffic to the host-side filtering proxy over a mounted Unix socket.
type containerDriver struct{}

func newContainerDriver() Driver { return &containerDriver{} }

func (containerDriver) Name() string { return "oci-container" }

func (containerDriver) Available() error {
	_, err := selectContainerRuntime()
	return err
}

func (d containerDriver) Spawn(ctx context.Context, spec Spec) (int, error) {
	rt, err := selectContainerRuntime()
	if err != nil {
		return -1, err
	}
	fmt.Fprintln(spec.Stderr, "[packjail] container runtime: "+rt.Binary)

	cleanup := func() {}
	networkName := "bridge"
	if !spec.InsecureNetwork {
		var err error
		networkName, cleanup, err = d.startProxyNetwork(ctx, rt, spec)
		if err != nil {
			return -1, err
		}
		defer cleanup()
	}

	args, err := buildContainerArgs(rt, spec, networkName)
	if err != nil {
		return -1, err
	}
	if spec.Verbose {
		fmt.Fprintln(spec.Stderr, "[packjail] "+rt.Binary+" "+strings.Join(args, " "))
	}
	cmd := exec.CommandContext(ctx, rt.Binary, args...)
	cmd.Env = os.Environ()
	cmd.Stdin = spec.Stdin
	cmd.Stdout = spec.Stdout
	cmd.Stderr = spec.Stderr
	cmd.Dir = spec.ProjectRoot
	return runCmd(ctx, cmd)
}

func (containerDriver) startProxyNetwork(ctx context.Context, rt containerRuntime, spec Spec) (string, func(), error) {
	if spec.ProxyTargetAddr == "" {
		return "", nil, errors.New("[packjail] container backend needs a host proxy target")
	}
	id := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	networkName := "packjail-" + id
	sidecarName := "packjail-proxy-" + id
	sidecarImage := os.Getenv("PACKJAIL_PROXY_IMAGE")
	if sidecarImage == "" {
		sidecarImage = defaultProxySidecarImage
	}
	hostProxyHost, hostProxyPort := splitHostPort(spec.ProxyTargetAddr)
	if hostProxyHost == "127.0.0.1" || hostProxyHost == "0.0.0.0" ||
		hostProxyHost == "::1" || hostProxyHost == "[::]" || hostProxyHost == "localhost" {
		hostProxyHost = rt.HostGatewayName()
	}

	// Docker's `--internal` networks block inbound from `--publish` as
	// well as outbound. When the caller wants ports published (i.e.,
	// `dev` mode) we have to omit `--internal` — otherwise the host's
	// curl/browser hits the daemon's DNAT rule, gets dropped, and
	// reports connection refused even though `docker ps` shows the
	// mapping. The proxy is still enforced via HTTP_PROXY for
	// compliant tools; this is documented as a dev-mode tradeoff.
	netCreateArgs := []string{"network", "create"}
	if len(spec.PortMappings) == 0 {
		netCreateArgs = append(netCreateArgs, "--internal")
	} else if spec.Stderr != nil {
		fmt.Fprintf(spec.Stderr,
			"[packjail] dev mode: published ports require a non-internal network; direct egress is no longer blocked at the network layer (HTTP_PROXY is still set for compliant tools)\n")
	}
	netCreateArgs = append(netCreateArgs, networkName)
	if err := runRuntimeCommand(ctx, rt.Binary, netCreateArgs, spec); err != nil {
		return "", nil, fmt.Errorf("[packjail] creating container network: %w", err)
	}
	cleanup := func() {
		_ = runRuntimeCommand(context.Background(), rt.Binary, []string{"rm", "-f", sidecarName}, spec)
		_ = runRuntimeCommand(context.Background(), rt.Binary, []string{"network", "rm", networkName}, spec)
	}

	sidecarArgs := buildProxySidecarArgs(rt, sidecarName, networkName, sidecarImage, hostProxyHost, hostProxyPort, spec.Verbose)
	if err := runRuntimeCommand(ctx, rt.Binary, sidecarArgs, spec); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("[packjail] starting proxy sidecar: %w%s", err, shortNameHint(err))
	}
	if err := runRuntimeCommand(ctx, rt.Binary, []string{"network", "connect", rt.ExternalNetwork(), sidecarName}, spec); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("[packjail] attaching proxy sidecar to external network: %w", err)
	}
	return networkName, cleanup, nil
}

func buildProxySidecarArgs(rt containerRuntime, sidecarName, networkName, sidecarImage, hostProxyHost, hostProxyPort string, verbose bool) []string {
	sidecarArgs := []string{
		"run", "-d", "--rm",
		"--name", sidecarName,
		"--network", networkName,
		"--network-alias", "packjail-proxy",
		"--cap-drop=ALL",
		"--security-opt", "no-new-privileges",
		"--read-only",
	}
	if rt.Kind == "docker" {
		sidecarArgs = append(sidecarArgs, "--add-host", "host.docker.internal:host-gateway")
	}
	sidecarArgs = append(sidecarArgs, sidecarImage)
	if verbose {
		sidecarArgs = append(sidecarArgs, "-d", "-d")
	}
	sidecarArgs = append(sidecarArgs,
		"TCP-LISTEN:38080,fork,reuseaddr,bind=0.0.0.0",
		"TCP:"+hostProxyHost+":"+hostProxyPort,
	)
	return sidecarArgs
}

func splitHostPort(addr string) (string, string) {
	i := strings.LastIndexByte(addr, ':')
	if i <= 0 || i == len(addr)-1 {
		return addr, ""
	}
	return addr[:i], addr[i+1:]
}

type containerRuntime struct {
	Binary string
	Kind   string
}

func (r containerRuntime) ExternalNetwork() string {
	if r.Kind == "podman" {
		return "podman"
	}
	return "bridge"
}

func (r containerRuntime) HostGatewayName() string {
	if r.Kind == "podman" {
		return "host.containers.internal"
	}
	return "host.docker.internal"
}

func selectContainerRuntime() (containerRuntime, error) {
	if forced := os.Getenv("PACKJAIL_RUNTIME"); forced != "" {
		if _, err := exec.LookPath(forced); err != nil {
			return containerRuntime{}, fmt.Errorf("%s is not available in PATH", forced)
		}
		return containerRuntime{Binary: forced, Kind: filepath.Base(forced)}, nil
	}

	candidates := []string{"docker", "podman"}
	if runtime.GOOS == "linux" {
		candidates = []string{"podman", "docker"}
	}
	for _, name := range candidates {
		if _, err := exec.LookPath(name); err == nil {
			return containerRuntime{Binary: name, Kind: name}, nil
		}
	}
	return containerRuntime{}, errors.New("no OCI container runtime found; install Docker or Podman, or use --backend=host")
}

func buildContainerArgs(rt containerRuntime, spec Spec, networkName string) ([]string, error) {
	if len(spec.Argv) == 0 {
		return nil, errors.New("empty command")
	}
	projectRoot, err := filepath.Abs(spec.ProjectRoot)
	if err != nil {
		return nil, err
	}
	home := spec.HomeOverride
	if home == "" {
		home, err = os.MkdirTemp("", "packjail-container-home-")
		if err != nil {
			return nil, err
		}
	}
	image := containerImage(spec.Argv)
	argv := containerArgv(spec.Argv, image)

	args := []string{
		"run",
		"--rm",
		"--read-only",
		"--cap-drop=ALL",
		"--security-opt", "no-new-privileges",
		"--tmpfs", "/tmp:rw,nosuid,nodev",
		"--tmpfs", "/var/tmp:rw,nosuid,nodev",
		"--workdir", "/workspace",
		"--volume", containerVolume(projectRoot, "/workspace", "rw", rt),
		"--volume", containerVolume(home, "/home/packjail", "rw", rt),
		"--env", "HOME=/home/packjail",
		"--env", "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"--env", "TMPDIR=/tmp",
		"--env", "TMP=/tmp",
		"--env", "TEMP=/tmp",
	}
	for _, p := range spec.ExtraReadOnlyMounts {
		if filepath.Base(p) == ".npmrc" {
			args = append(args, "--volume", containerVolume(p, "/home/packjail/.npmrc", "ro", rt))
		}
	}
	args = append(args, containerUserArgs(rt)...)
	if user := containerUser(rt); user != "" {
		args = append(args, "--user", user)
	}
	args = append(args, "--network", networkName)
	for _, mapping := range spec.PortMappings {
		args = append(args, "--publish", "127.0.0.1:"+mapping)
	}

	for _, kv := range containerEnv(spec.Env, spec.InsecureNetwork) {
		args = append(args, "--env", kv)
	}
	args = append(args, image)
	args = append(args, argv...)
	return args, nil
}

func containerImage(argv []string) string {
	if image := os.Getenv("PACKJAIL_IMAGE"); image != "" {
		return image
	}
	if len(argv) > 0 && filepath.Base(argv[0]) == "bun" {
		return defaultBunContainerImage
	}
	return defaultContainerImage
}

func containerArgv(argv []string, image string) []string {
	if len(argv) == 0 {
		return argv
	}
	switch filepath.Base(argv[0]) {
	case "pnpm":
		return append([]string{"corepack", "pnpm"}, argv[1:]...)
	case "yarn":
		return append([]string{"corepack", "yarn"}, argv[1:]...)
	case "bun":
		if image != defaultBunContainerImage {
			return argv
		}
		return append([]string{"bun"}, argv[1:]...)
	default:
		return argv
	}
}

func containerVolume(host, guest, mode string, rt containerRuntime) string {
	v := host + ":" + guest + ":" + mode
	if label := containerVolumeLabel(rt); label != "" {
		v += "," + label
	}
	return v
}

func containerVolumeLabel(rt containerRuntime) string {
	raw := strings.TrimSpace(os.Getenv("PACKJAIL_VOLUME_LABEL"))
	switch raw {
	case "disable", "none", "off", "0":
		return ""
	case "z", "Z":
		return raw
	}
	if rt.Kind == "podman" && selinuxEnforcing() {
		return "Z"
	}
	return ""
}

func selinuxEnforcing() bool {
	b, err := os.ReadFile("/sys/fs/selinux/enforce")
	return err == nil && strings.TrimSpace(string(b)) == "1"
}

func runRuntimeCommand(ctx context.Context, binary string, args []string, spec Spec) error {
	if spec.Verbose {
		fmt.Fprintln(spec.Stderr, "[packjail] "+binary+" "+strings.Join(args, " "))
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	if spec.Verbose {
		cmd.Stdout = spec.Stderr
	} else {
		cmd.Stdout = io.Discard
	}
	cmd.Stderr = spec.Stderr
	return cmd.Run()
}

func shortNameHint(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if strings.Contains(msg, "short-name resolution") {
		return "\n  Podman refused an unqualified image name. Set PACKJAIL_IMAGE and PACKJAIL_PROXY_IMAGE to fully qualified names such as docker.io/library/node:22-bookworm and docker.io/alpine/socat:latest, or rebuild packjail from the latest source."
	}
	return ""
}

func containerEnv(env []string, insecureNetwork bool) []string {
	deny := map[string]bool{
		"HOME": true, "TMPDIR": true, "TMP": true, "TEMP": true,
		"PATH": true,
	}
	if insecureNetwork {
		for _, k := range []string{
			"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy",
			"npm_config_proxy", "npm_config_https_proxy",
			"YARN_HTTP_PROXY", "YARN_HTTPS_PROXY",
			"NO_PROXY", "no_proxy",
		} {
			deny[k] = true
		}
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		if deny[kv[:eq]] {
			continue
		}
		out = append(out, kv)
	}
	return out
}
