package policy

import (
	"sort"
	"testing"
)

// commonInput is the shared fixture for both filter tests. Keeping it
// at package scope keeps the per-test bodies focused on the assertion
// rather than the data.
var commonInput = []string{
	"PATH=/usr/bin",
	"HOME=/home/x",
	"NODE_ENV=production",
	"npm_config_registry=https://r",
	"NPM_CONFIG_LOGLEVEL=info",
	"GITHUB_TOKEN=secret",
	"AWS_SECRET_ACCESS_KEY=hunter2",
	"FOO=bar",
	"CI=true",
	"GITHUB_ACTIONS=true",
	"NODE_AUTH_TOKEN=abc",
	"NPM_TOKEN=npm_xxxx",
	"GH_TOKEN=ghp_xxxx",
}

func TestFilterEnv_Default(t *testing.T) {
	// Default V1 policy: AllowRegistryAuth is false. All four
	// standardized auth tokens are stripped along with any other name
	// matching the deny patterns.
	out := V1.FilterEnv(commonInput)
	sort.Strings(out)

	want := map[string]bool{
		"PATH=/usr/bin":                 true,
		"HOME=/home/x":                  true,
		"NODE_ENV=production":           true,
		"npm_config_registry=https://r": true,
		"NPM_CONFIG_LOGLEVEL=info":      true,
		"CI=true":                       true,
		"GITHUB_ACTIONS=true":           true,
	}
	if len(out) != len(want) {
		t.Fatalf("got %d entries, want %d: %v", len(out), len(want), out)
	}
	for _, kv := range out {
		if !want[kv] {
			t.Errorf("unexpected env entry %q", kv)
		}
	}
}

func TestFilterEnv_AllowRegistryAuth(t *testing.T) {
	// With AllowRegistryAuth set, the four standardized auth tokens
	// pass through. Other secret-named vars (AWS_SECRET_ACCESS_KEY)
	// remain denied — the bypass is exact-match only, not a regex
	// loosening.
	pol := V1
	pol.AllowRegistryAuth = true
	out := pol.FilterEnv(commonInput)
	sort.Strings(out)

	want := map[string]bool{
		"PATH=/usr/bin":                 true,
		"HOME=/home/x":                  true,
		"NODE_ENV=production":           true,
		"npm_config_registry=https://r": true,
		"NPM_CONFIG_LOGLEVEL=info":      true,
		"CI=true":                       true,
		"GITHUB_ACTIONS=true":           true,
		"GITHUB_TOKEN=secret":           true,
		"NODE_AUTH_TOKEN=abc":           true,
		"NPM_TOKEN=npm_xxxx":            true,
		"GH_TOKEN=ghp_xxxx":             true,
	}
	if len(out) != len(want) {
		t.Fatalf("got %d entries, want %d: %v", len(out), len(want), out)
	}
	for _, kv := range out {
		if !want[kv] {
			t.Errorf("unexpected env entry %q", kv)
		}
	}

	for _, kv := range out {
		if kv == "AWS_SECRET_ACCESS_KEY=hunter2" {
			t.Error("AWS_SECRET_ACCESS_KEY must remain denied even with AllowRegistryAuth — bypass is exact-match only")
		}
	}
}
