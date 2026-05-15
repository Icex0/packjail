// Package policy holds the hardcoded v1 sandbox policy. There is no
// user-facing policy file — the Policy struct is a constant. Drivers
// translate this struct into platform-specific sandbox invocations.
package policy

import (
	"regexp"
	"time"
)

type Policy struct {
	// ReadOnlyPaths are mounted read-only into the sandbox if they
	// exist on the host. Missing entries are skipped silently.
	ReadOnlyPaths []string

	// EnvAllowlist is the exact-match set of env var names that pass
	// through to the sandbox.
	EnvAllowlist []string

	// EnvAllowPrefixes lets through any env var whose name starts with
	// one of these prefixes (e.g. NODE_, npm_config_).
	EnvAllowPrefixes []string

	// EnvDenyPatterns are applied as defense-in-depth: even if a name
	// matches the allowlist, if it also matches any of these it is
	// dropped. Used for *TOKEN*, *SECRET*, *KEY*, *PASSWORD* names.
	EnvDenyPatterns []*regexp.Regexp

	// EnvAllowExactWithAuth is the exact-match set of env names that
	// override the deny patterns when AllowRegistryAuth is true. Used
	// for the small list of standardized npm/GitHub auth tokens that
	// real CI workflows depend on (NPM_TOKEN, NODE_AUTH_TOKEN, etc.).
	EnvAllowExactWithAuth []string

	// DefaultAllowedHosts is the set of network hosts permitted by
	// default, before per-project allowlist (.packjail-allow) or
	// per-invocation --allow hosts are merged in.
	// It contains the canonical npm registry plus the de-facto
	// equivalents that the broader npm/yarn/pnpm ecosystem expects:
	// yarn's registries and GitHub's tarball endpoint. All entries
	// are intended for package fetches; registry writes still require
	// auth, and api.github.com is intentionally not in this list.
	DefaultAllowedHosts []string

	// AllowUserNpmrc controls whether ~/.npmrc is mounted read-only.
	// Set per-invocation by --allow-user-npmrc; the V1 default is false.
	AllowUserNpmrc bool

	// AllowRegistryAuth permits the EnvAllowExactWithAuth names to
	// reach the sandbox. Required for private-registry installs.
	// Default is false. See docs/flag rationale: a leaked token still
	// authenticates to the registry, so users should pair this with a
	// read-only granular access token at the registry side.
	AllowRegistryAuth bool

	// MaxProcs is the rlimit on child processes inside the sandbox.
	MaxProcs int

	// Timeout is the wall-clock kill switch. 0 disables.
	Timeout time.Duration

	// MinimumPackageAge avoids public npm registry package versions
	// published more recently than this age. Package-manager native
	// age gates are preferred; exact versions are blocked when too
	// new because there is no older fallback. 0 disables.
	MinimumPackageAge time.Duration
}

// V1 is the only policy that ships in v1. Build it via a function so
// regex compilation happens once at init and panics surface early.
var V1 = func() Policy {
	deny := []*regexp.Regexp{
		regexp.MustCompile(`(?i)TOKEN`),
		regexp.MustCompile(`(?i)SECRET`),
		regexp.MustCompile(`(?i)PASSWORD`),
		regexp.MustCompile(`(?i)PASSWD`),
		regexp.MustCompile(`(?i)PRIVATE.?KEY`),
		regexp.MustCompile(`(?i)API.?KEY`),
		regexp.MustCompile(`(?i)ACCESS.?KEY`),
		regexp.MustCompile(`(?i)CREDENTIAL`),
	}
	return Policy{
		ReadOnlyPaths: []string{
			"/usr", "/bin", "/sbin", "/lib", "/lib64", "/etc",
		},
		EnvAllowlist: []string{
			"PATH", "HOME", "USER", "LOGNAME",
			"LANG", "TERM", "TZ",
			"CI", "NODE_ENV",
			// Conservative CI provider list.
			"GITHUB_ACTIONS", "GITHUB_WORKSPACE", "GITHUB_REF", "GITHUB_SHA",
			"GITHUB_RUN_ID", "GITHUB_REPOSITORY", "GITHUB_EVENT_NAME",
			"VERCEL", "NETLIFY", "CIRCLECI", "TRAVIS", "GITLAB_CI",
			"BUILDKITE", "JENKINS_HOME",
		},
		EnvAllowPrefixes: []string{
			"NODE_", "npm_config_", "NPM_CONFIG_",
			"LC_",
			"CI_", // GitLab/CircleCI
		},
		EnvDenyPatterns: deny,
		EnvAllowExactWithAuth: []string{
			"NPM_TOKEN",       // standard npm convention; substituted into .npmrc
			"NODE_AUTH_TOKEN", // standard actions/setup-node convention
			"GITHUB_TOKEN",    // git+https private-repo deps in CI
			"GH_TOKEN",        // gh CLI alias for GITHUB_TOKEN
		},
		DefaultAllowedHosts: []string{
			// The canonical npm registry — used by npm, pnpm, and
			// yarn Berry by default.
			"registry.npmjs.org",
			// Yarn 1's default registry — Facebook-operated mirror of npm.
			"registry.yarnpkg.com",
			// Yarn Berry's default registry.
			"repo.yarnpkg.com",
			// GitHub's tarball download endpoint, used by npm and
			// pnpm when resolving git+https or "github:org/repo"
			// deps. Read-only; does not accept POST/PUT (repo
			// creation lives elsewhere on api.github.com, which is
			// NOT in this list).
			"codeload.github.com",
		},
		AllowUserNpmrc:    false,
		AllowRegistryAuth: false,
		MaxProcs:          1024,
		Timeout:           30 * time.Minute,
		MinimumPackageAge: 48 * time.Hour,
	}
}()
