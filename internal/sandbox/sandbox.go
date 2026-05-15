// Package sandbox is the orchestrator: it wires the project resolver,
// the policy, the proxy, and the platform driver together for one
// invocation. The CLI calls Run; everything else is internal.
package sandbox

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Icex0/packjail/internal/agegate"
	"github.com/Icex0/packjail/internal/config"
	"github.com/Icex0/packjail/internal/driver"
	sferr "github.com/Icex0/packjail/internal/errors"
	"github.com/Icex0/packjail/internal/minage"
	"github.com/Icex0/packjail/internal/output"
	"github.com/Icex0/packjail/internal/policy"
	"github.com/Icex0/packjail/internal/project"
	"github.com/Icex0/packjail/internal/proxy"
)

// Options is the parameter object Run takes. The CLI populates it
// from flags and argv; tests can construct it directly.
type Options struct {
	Argv                 []string
	WorkDir              string
	HomeDir              string
	HostEnv              []string
	AllowUserNpmrc       bool
	AllowRegistryAuth    bool
	AllowInsecureNetwork bool
	Backend              driver.Backend
	PortMappings         []string
	ExtraAllowHosts      []string
	Timeout              time.Duration
	MinimumPackageAge    time.Duration
	MinimumPackageAgeSet bool
	SkipMinimumAge       bool
	Verbose              bool
	DryRun               bool
	Stdin                io.Reader
	Stdout               io.Writer
	Stderr               io.Writer
}

// Run executes one packjail invocation end-to-end and returns the
// exit code that should be propagated to the OS.
func Run(ctx context.Context, opts Options) (int, error) {
	root, err := project.Resolve(opts.WorkDir)
	if err != nil {
		return 1, sferr.NoProjectRoot(opts.Stderr, opts.WorkDir)
	}

	pol := policy.V1
	pol.AllowUserNpmrc = opts.AllowUserNpmrc
	pol.AllowRegistryAuth = opts.AllowRegistryAuth

	allow, err := config.LoadAllowlist(filepath.Join(root, ".packjail-allow"))
	if err != nil {
		return 1, fmt.Errorf("[packjail] reading .packjail-allow: %w", err)
	}

	filter := buildFilter(pol.DefaultAllowedHosts, allow, opts.ExtraAllowHosts)

	minAge := opts.MinimumPackageAge
	if !opts.MinimumPackageAgeSet {
		minAge = pol.MinimumPackageAge
	}
	minAgeDisabled := opts.MinimumPackageAgeSet && opts.MinimumPackageAge == 0
	minAgeSkipped := opts.SkipMinimumAge
	if opts.SkipMinimumAge {
		minAge = 0
	}
	d, err := driver.Select(opts.Backend)
	if err != nil {
		return 1, err
	}
	if err := d.Available(); err != nil {
		return 1, sferr.NoDriver(opts.Stderr, d.Name(), err)
	}

	home, err := os.MkdirTemp("", "packjail-home-")
	if err != nil {
		return 1, fmt.Errorf("[packjail] creating temp home: %w", err)
	}
	defer os.RemoveAll(home)
	// On macOS the system tmpdir is a symlink (/var/folders -> /private/var/folders).
	// Sandbox profiles match against the canonical path, so resolve before use.
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	tmpDir := filepath.Join(home, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return 1, fmt.Errorf("[packjail] creating temp directory: %w", err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return 1, fmt.Errorf("[packjail] resolving project root: %w", err)
	}

	pxy := proxy.New(filter)
	addr := ""
	proxyTargetAddr := ""
	proxySocketPath := ""
	helperPath := ""
	proxyReadOnlyMounts := []string{}
	if d.Name() == "bubblewrap" && !opts.AllowInsecureNetwork {
		var err error
		helperPath, err = os.Executable()
		if err != nil {
			return 1, fmt.Errorf("[packjail] resolving relay helper: %w", err)
		}
		proxyDir, err := os.MkdirTemp("", "packjail-proxy-")
		if err != nil {
			return 1, fmt.Errorf("[packjail] creating proxy socket directory: %w", err)
		}
		defer os.RemoveAll(proxyDir)
		if resolved, err := filepath.EvalSymlinks(proxyDir); err == nil {
			proxyDir = resolved
		}
		proxySocketPath = filepath.Join(proxyDir, "proxy.sock")
		if err := pxy.StartUnix(ctx, proxySocketPath); err != nil {
			return 1, fmt.Errorf("[packjail] starting proxy: %w", err)
		}
		proxyReadOnlyMounts = append(proxyReadOnlyMounts, proxyDir)
		addr = "127.0.0.1:38080"
	} else {
		var err error
		if d.Name() == "oci-container" && !opts.AllowInsecureNetwork && runtime.GOOS == "linux" {
			addr, err = pxy.StartTCP(ctx, "0.0.0.0:0")
		} else {
			addr, err = pxy.Start(ctx)
		}
		if err != nil {
			return 1, fmt.Errorf("[packjail] starting proxy: %w", err)
		}
		if d.Name() == "oci-container" && !opts.AllowInsecureNetwork {
			proxyTargetAddr = addr
			addr = "packjail-proxy:38080"
		}
	}
	defer pxy.Stop()

	env := pol.FilterEnv(opts.HostEnv)
	proxyURL := "http://" + addr
	envOverrides := map[string]string{
		"HOME":   home,
		"TMPDIR": tmpDir,
		"TMP":    tmpDir,
		"TEMP":   tmpDir,

		// Standard convention — Node's built-in fetch, npm, pnpm,
		// curl, git, and most CLI tools honor these. Both cases
		// because some tools only check one.
		"HTTP_PROXY":  proxyURL,
		"HTTPS_PROXY": proxyURL,
		"http_proxy":  proxyURL,
		"https_proxy": proxyURL,

		// Yarn Berry doesn't reliably honor the standard HTTPS_PROXY
		// convention — without these, large yarn-Berry monorepos
		// hang or TLS-reset. Verified necessary against jest /
		// storybook / prettier / facebook-jest.
		"YARN_HTTP_PROXY":  proxyURL,
		"YARN_HTTPS_PROXY": proxyURL,

		// Many tools refuse to use a proxy for "localhost"; we want
		// the sandbox to talk only via the proxy, but the proxy
		// itself runs on 127.0.0.1 — the env var just tells the
		// child where to send egress, not what to bypass.
		"NO_PROXY": "",
		"no_proxy": "",
	}
	if path := sandboxPath(opts.Argv); path != "" {
		envOverrides["PATH"] = path
	}
	env = overrideEnv(env, envOverrides)
	runArgv := opts.Argv
	var ageSummary minage.ResolutionSummary
	if minAge > 0 && !opts.DryRun {
		gated, err := agegate.Apply(root, home, opts.Argv, env, minAge)
		if err != nil {
			return 1, fmt.Errorf("[packjail] applying minimum package age settings: %w", err)
		}
		if gated.Native {
			ageSummary, err = minage.AnalyzeResolution(ctx, root, opts.Argv, minAge)
			if err != nil {
				return 1, fmt.Errorf("%s %w", output.ErrorPrefix(opts.Stderr), err)
			}
		}
		if err := minage.Check(ctx, minage.Options{
			ProjectRoot:   root,
			Argv:          opts.Argv,
			MinAge:        minAge,
			IncludeRanges: !gated.Native,
			Stderr:        opts.Stderr,
			Verbose:       opts.Verbose,
		}); err != nil {
			return 1, err
		}
		runArgv = gated.Argv
		env = gated.Env
	}

	extraReadOnly := append([]string{}, proxyReadOnlyMounts...)
	if pol.AllowUserNpmrc && opts.HomeDir != "" {
		extraReadOnly = append(extraReadOnly, filepath.Join(opts.HomeDir, ".npmrc"))
	}

	spec := driver.Spec{
		Argv:                runArgv,
		Env:                 env,
		ProjectRoot:         root,
		HomeOverride:        home,
		ExtraReadOnlyMounts: extraReadOnly,
		ToolReadOnlyPaths:   toolReadOnlyPaths(opts.Argv),
		ProxyAddr:           addr,
		ProxyTargetAddr:     proxyTargetAddr,
		ProxySocketPath:     proxySocketPath,
		HelperPath:          helperPath,
		InsecureNetwork:     opts.AllowInsecureNetwork,
		PortMappings:        opts.PortMappings,
		Policy:              pol,
		Stdin:               opts.Stdin,
		Stdout:              opts.Stdout,
		Stderr:              opts.Stderr,
		Verbose:             opts.Verbose,
	}

	if opts.DryRun {
		p := output.Prefix(opts.Stdout)
		fmt.Fprintf(opts.Stdout, "%s would run with driver=%s\n", p, d.Name())
		fmt.Fprintf(opts.Stdout, "  project root: %s\n", root)
		fmt.Fprintf(opts.Stdout, "  proxy: %s\n", addr)
		if len(opts.PortMappings) > 0 {
			fmt.Fprintf(opts.Stdout, "  ports: %v\n", opts.PortMappings)
		}
		fmt.Fprintf(opts.Stdout, "  argv: %v\n", opts.Argv)
		if minAge > 0 {
			fmt.Fprintf(opts.Stdout, "  minimum package age: %s\n", minAge)
		}
		return 0, nil
	}

	// One-line "we ran" signal so the user can tell packjail
	// actually wrapped the install, even on a clean exit. --verbose
	// gets the fuller breakdown.
	pmName := "command"
	if len(opts.Argv) > 0 {
		pmName = opts.Argv[0]
	}
	fmt.Fprintf(opts.Stderr, "%s sandboxing %s via %s\n", output.Prefix(opts.Stderr), pmName, d.Name())
	if opts.Verbose {
		fmt.Fprintf(opts.Stderr, "  root=%s proxy=%s\n", root, addr)
	}

	runCtx := ctx
	cancel := func() {}
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = pol.Timeout
	}
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	code, err := d.Spawn(runCtx, spec)
	if err != nil {
		return 1, err
	}

	if rs := pxy.Rejections(); len(rs) > 0 {
		fmt.Fprint(opts.Stderr, sferr.BlockedHosts(opts.Stderr, rs))
	}
	if code == 0 && minage.HasResolutionSummary(ageSummary) {
		minage.FillInstalledVersions(root, &ageSummary)
		installedSummary, err := minage.AnalyzeInstalledFallbacks(ctx, root, minAge)
		if err != nil {
			return 1, fmt.Errorf("%s %w", output.ErrorPrefix(opts.Stderr), err)
		}
		ageSummary.ResolvedFallbacks = installedSummary.ResolvedFallbacks
		ageSummary.Checked += installedSummary.Checked
		fmt.Fprint(opts.Stderr, minage.FormatResolutionSummary(opts.Stderr, ageSummary))
	} else if code == 0 && minAgeSkipped {
		fmt.Fprintf(opts.Stderr, "%s minimum package age: skipped for this install\n", output.SuccessPrefix(opts.Stderr))
	} else if code == 0 && minAgeDisabled {
		fmt.Fprintf(opts.Stderr, "%s minimum package age: disabled for this install\n", output.SuccessPrefix(opts.Stderr))
	}
	return code, nil
}

// buildFilter assembles the proxy filter from the three allowlist
// sources. Order doesn't matter for correctness — the filter dedups
// internally — but it matters for the mental model:
//   - policy defaults (registry.npmjs.org + ecosystem mirrors) are
//     always allowed
//   - per-project .packjail-allow adds to that
//   - --allow flags add for this invocation only
func buildFilter(defaults []string, allow *config.Allowlist, extra []string) *proxy.Filter {
	f := proxy.NewFilter()

	for _, h := range defaults {
		f.AddExact(h)
	}
	for _, h := range allow.Exact {
		f.AddExact(h)
	}
	for _, suffix := range allow.Wildcards {
		f.AddWildcard(suffix)
	}
	for _, h := range extra {
		f.AddExact(h)
	}
	return f
}

// overrideEnv merges overrides into env. Existing entries with the
// same key are replaced; new keys are appended.
func overrideEnv(env []string, overrides map[string]string) []string {
	out := make([]string, 0, len(env)+len(overrides))
	seen := make(map[string]bool, len(overrides))
	for _, kv := range env {
		eq := indexByte(kv, '=')
		if eq <= 0 {
			out = append(out, kv)
			continue
		}
		key := kv[:eq]
		if v, ok := overrides[key]; ok {
			out = append(out, key+"="+v)
			seen[key] = true
		} else {
			out = append(out, kv)
		}
	}
	for k, v := range overrides {
		if !seen[k] {
			out = append(out, k+"="+v)
		}
	}
	return out
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}
