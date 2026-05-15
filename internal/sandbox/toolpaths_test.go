package sandbox

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSafeToolPathRootHomebrewCellar(t *testing.T) {
	got := safeToolPathRoot("/opt/homebrew/Cellar/node/24.3.0/bin/node")
	want := "/opt/homebrew/Cellar/node/24.3.0"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSafeToolPathRootDeniesSecretBearingPrefixes(t *testing.T) {
	for _, p := range []string{
		"/opt/homebrew/etc/wireguard/intern.conf",
		"/opt/homebrew/var/homebrew/locks/x",
		"/usr/local/etc/token.conf",
		"/Library/Keychains/System.keychain",
		"/Library/Preferences/SystemConfiguration/preferences.plist",
		"/Library/Application Support/Google/CloudManagement",
	} {
		if got := safeToolPathRoot(p); got != "" {
			t.Fatalf("safeToolPathRoot(%q) = %q, want empty", p, got)
		}
	}
}

func TestPathIsWithin(t *testing.T) {
	if !pathIsWithin("/opt/homebrew/etc/wireguard/x", "/opt/homebrew/etc") {
		t.Fatal("expected child path to be within root")
	}
	if pathIsWithin("/opt/homebrew/etc2/x", "/opt/homebrew/etc") {
		t.Fatal("expected sibling prefix not to match root")
	}
}

func TestAddPathDirRejectsSecretBearingDirs(t *testing.T) {
	dirs := []string{"/usr/bin"}
	addPathDir(&dirs, "/Users/alice/bin")
	addPathDir(&dirs, "/opt/homebrew/etc")
	addPathDir(&dirs, "/Library/Application Support/tool/bin")
	if len(dirs) != 1 || dirs[0] != "/usr/bin" {
		t.Fatalf("dirs = %v", dirs)
	}
}

func TestExistingOpenSSLCertPaths(t *testing.T) {
	root := t.TempDir()
	configDir := filepath.Join(root, "etc", "openssl@3")
	caDir := filepath.Join(root, "etc", "ca-certificates")
	certsDir := filepath.Join(configDir, "certs")
	if err := os.MkdirAll(caDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(certsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	caFile := filepath.Join(caDir, "cert.pem")
	if err := os.WriteFile(caFile, []byte("certs"), 0o644); err != nil {
		t.Fatal(err)
	}
	opensslConfig := filepath.Join(configDir, "openssl.cnf")
	if err := os.WriteFile(opensslConfig, []byte("openssl_conf = default_conf\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolvedCAFile, err := filepath.EvalSymlinks(caFile)
	if err != nil {
		t.Fatal(err)
	}
	resolvedCADir := filepath.Dir(resolvedCAFile)
	if err := os.Symlink("../ca-certificates/cert.pem", filepath.Join(configDir, "cert.pem")); err != nil {
		t.Fatal(err)
	}

	got := existingOpenSSLCertPaths(configDir)
	for _, want := range []string{
		opensslConfig,
		filepath.Join(configDir, "cert.pem"),
		resolvedCAFile,
		resolvedCADir,
		certsDir,
	} {
		if !slices.Contains(got, want) {
			t.Fatalf("cert paths missing %q: %v", want, got)
		}
	}
}
