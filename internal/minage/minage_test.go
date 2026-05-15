package minage

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSpecsFromArgsAcrossPackageManagers(t *testing.T) {
	cases := []struct {
		argv []string
		want []packageSpec
	}{
		{
			argv: []string{"npm", "install", "left-pad@1.3.0", "--save-dev"},
			want: []packageSpec{{Name: "left-pad", Version: "1.3.0", Source: "command"}},
		},
		{
			argv: []string{"pnpm", "add", "@scope/pkg@2.0.0"},
			want: []packageSpec{{Name: "@scope/pkg", Version: "2.0.0", Source: "command"}},
		},
		{
			argv: []string{"yarn", "add", "react"},
			want: nil,
		},
		{
			argv: []string{"bun", "add", "alias@npm:real-pkg@1.2.3"},
			want: []packageSpec{{Name: "real-pkg", Version: "1.2.3", Source: "command"}},
		},
	}
	for _, c := range cases {
		got := specsFromArgs(c.argv, false)
		if len(got) != len(c.want) {
			t.Fatalf("specsFromArgs(%v) = %v, want %v", c.argv, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("specsFromArgs(%v)[%d] = %#v, want %#v", c.argv, i, got[i], c.want[i])
			}
		}
	}
}

func TestCollectSpecsFromManifestAndLocks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{
  "dependencies": {"left-pad": "1.3.0", "range-pkg": "^2.0.0"},
  "devDependencies": {"local": "file:../local"}
}`)
	write(t, root, "package-lock.json", `{
  "packages": {
    "": {"version": "1.0.0"},
    "node_modules/left-pad": {"version": "1.3.0"},
    "node_modules/@scope/pkg": {"version": "2.0.0"}
  }
}`)
	write(t, root, "yarn.lock", `"yarn-only@^1.0.0":
  version "1.2.3"
`)
	write(t, root, "pnpm-lock.yaml", `packages:
  /pnpm-only@3.4.5:
    resolution: {}
  /peer-suffix@1.2.3(react@18.2.0):
    resolution: {}
  '@openai/codex@0.125.0':
    dependencies:
      '@openai/codex-darwin-arm64': 0.125.0
`)
	write(t, root, "bun.lock", `{
  "lockfileVersion": 1,
  "packages": {
    "@bun/locked": ["@bun/locked@4.5.6", "", {}, "sha512-test"],
  },
}
`)

	got := collectSpecs(root, []string{"npm", "ci"}, false)
	for _, want := range []packageSpec{
		{Name: "left-pad", Version: "1.3.0"},
		{Name: "@scope/pkg", Version: "2.0.0"},
		{Name: "yarn-only", Version: "1.2.3"},
		{Name: "pnpm-only", Version: "3.4.5"},
		{Name: "peer-suffix", Version: "1.2.3"},
		{Name: "@openai/codex", Version: "0.125.0"},
		{Name: "@bun/locked", Version: "4.5.6"},
	} {
		if !containsSpec(got, want.Name, want.Version) {
			t.Fatalf("missing %s@%s in %v", want.Name, want.Version, got)
		}
	}
	if containsSpec(got, "local", "latest") {
		t.Fatalf("file dependency should be skipped: %v", got)
	}
	if containsSpec(got, "range-pkg", "latest") {
		t.Fatalf("range dependency should be left to native resolver gate: %v", got)
	}
	if containsSpec(got, "@openai/codex-darwin-arm64': '", "openai/codex") {
		t.Fatalf("pnpm dependency mapping should not be parsed as a package key: %v", got)
	}

	got = collectSpecs(root, []string{"yarn", "install"}, true)
	if !containsSpec(got, "range-pkg", "latest") {
		t.Fatalf("range dependency should be checked when native resolver gate is unavailable: %v", got)
	}
}

func TestIsInstallLike(t *testing.T) {
	for _, argv := range [][]string{
		{"npm", "ci"},
		{"pnpm", "install"},
		{"yarn", "add", "react"},
		{"bun", "upgrade"},
	} {
		if !isInstallLike(argv) {
			t.Fatalf("%v should be install-like", argv)
		}
	}
	for _, argv := range [][]string{
		{"npm", "run", "build"},
		{"bun", "test"},
		{"node", "script.js"},
	} {
		if isInstallLike(argv) {
			t.Fatalf("%v should not be install-like", argv)
		}
	}
}

func write(t *testing.T, root, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func containsSpec(specs []packageSpec, name, version string) bool {
	return slices.ContainsFunc(specs, func(spec packageSpec) bool {
		return spec.Name == name && spec.Version == version
	})
}
