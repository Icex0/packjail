package agegate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestApplyNPMUsesBeforeCutoff(t *testing.T) {
	got, err := Apply("", "", []string{"npm", "install", "@types/node"}, nil, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(got.Argv, func(arg string) bool {
		return strings.HasPrefix(arg, "--before=")
	}) {
		t.Fatalf("npm argv missing --before: %v", got.Argv)
	}
	if !got.Native {
		t.Fatal("npm should have native age gate")
	}
}

func TestApplyBunUsesMinimumReleaseAgeSeconds(t *testing.T) {
	got, err := Apply("", "", []string{"bun", "install"}, nil, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got.Argv, "--minimum-release-age") || !slices.Contains(got.Argv, "172800") {
		t.Fatalf("bun argv missing minimum age: %v", got.Argv)
	}
	if !got.Native {
		t.Fatal("bun should have native age gate")
	}
}

func TestApplyPNPMUsesConfig(t *testing.T) {
	home := t.TempDir()
	got, err := Apply("", home, []string{"pnpm", "install"}, nil, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got.Argv, "--config.minimumReleaseAge=2880") {
		t.Fatalf("pnpm argv missing minimum age config: %v", got.Argv)
	}
	if !slices.Contains(got.Env, "npm_config_minimum_release_age=2880") {
		t.Fatalf("pnpm env missing minimum age: %v", got.Env)
	}
	body, err := os.ReadFile(filepath.Join(home, ".npmrc"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "minimumReleaseAge=2880") {
		t.Fatalf(".npmrc missing minimum age: %s", body)
	}
	if !got.Native {
		t.Fatal("pnpm should have native age gate")
	}
}

func TestApplyYarnUsesEnv(t *testing.T) {
	root := t.TempDir()
	writePackageJSON(t, root, `{"packageManager":"yarn@4.10.0"}`)
	got, err := Apply(root, "", []string{"yarn", "install"}, nil, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got.Env, "YARN_NPM_MINIMAL_AGE_GATE=2880") {
		t.Fatalf("yarn env missing minimum age: %v", got.Env)
	}
	if !got.Native {
		t.Fatal("yarn >=4.10 should have native age gate")
	}
}

func TestApplyYarnClassicIsNotNative(t *testing.T) {
	root := t.TempDir()
	writePackageJSON(t, root, `{"packageManager":"yarn@1.22.22"}`)
	got, err := Apply(root, "", []string{"yarn", "install"}, nil, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got.Native {
		t.Fatal("yarn classic should not be treated as native age gate")
	}
}

func writePackageJSON(t *testing.T, root, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
