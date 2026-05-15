package shellsetup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupAndTeardown(t *testing.T) {
	home := t.TempDir()
	profiles := targetProfiles(home)
	rc := profiles[0].path
	if err := os.MkdirAll(filepath.Dir(rc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rc, []byte("export FOO=bar\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := Setup(home, "/usr/local/bin/packjail")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(profiles) {
		t.Fatalf("updated files = %v", files)
	}
	body := read(t, rc)
	for _, want := range []string{
		"export FOO=bar",
		beginMarker,
		"bun:install",
		endMarker,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf(".bashrc missing %q:\n%s", want, body)
		}
	}
	if !strings.Contains(body, "_packjail_bin='/usr/local/bin/packjail'") &&
		!strings.Contains(body, "$script:PackJailBin = '/usr/local/bin/packjail'") {
		t.Fatalf("profile missing packjail binary assignment:\n%s", body)
	}
	if !strings.Contains(body, "npm() { _packjail_wrap npm \"$@\"; }") &&
		!strings.Contains(body, "function npm { Invoke-PackJailWrap npm @args }") {
		t.Fatalf("profile missing npm wrapper:\n%s", body)
	}

	files, err = Setup(home, "/usr/local/bin/packjail")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Fatalf("second setup should be no-op, got %v", files)
	}

	files, err = Teardown(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(profiles) {
		t.Fatalf("teardown updated files = %v", files)
	}
	body = read(t, rc)
	if strings.Contains(body, beginMarker) || !strings.Contains(body, "export FOO=bar") {
		t.Fatalf("teardown body = %q", body)
	}
}

func TestShellQuote(t *testing.T) {
	got := shellQuote("/tmp/it's/packjail")
	if got != `'/tmp/it'\''s/packjail'` {
		t.Fatalf("quote = %q", got)
	}
}

func TestPowershellQuote(t *testing.T) {
	got := powershellQuote(`C:\Test Dir\packjail's bin\packjail.exe`)
	if got != `'C:\Test Dir\packjail''s bin\packjail.exe'` {
		t.Fatalf("quote = %q", got)
	}
}

func TestPowershellWrapperSyntax(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("pwsh not installed")
	}
	cmd := exec.Command(pwsh, "-NoProfile", "-Command", powershellWrapperBlock(`C:\Program Files\packjail\packjail.exe`))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("PowerShell wrapper did not parse: %v\n%s", err, out)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
