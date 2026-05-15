package sandbox

import (
	"testing"

	"github.com/Icex0/packjail/internal/config"
)

func TestBuildFilterDoesNotTrustNpmrcRegistries(t *testing.T) {
	filter := buildFilter(
		[]string{"registry.npmjs.org"},
		&config.Allowlist{},
		nil,
	)

	if ok, _ := filter.Allow("registry.npmjs.org", ""); !ok {
		t.Fatal("default registry should be allowed")
	}
	if ok, _ := filter.Allow("evil.example.com", ""); ok {
		t.Fatal("non-default registry should require .packjail-allow or --allow")
	}
}

func TestBuildFilterAllowsExplicitProjectHosts(t *testing.T) {
	filter := buildFilter(
		[]string{"registry.npmjs.org"},
		&config.Allowlist{Exact: []string{"registry.company.example"}},
		[]string{"download.example.com"},
	)

	for _, host := range []string{"registry.company.example", "download.example.com"} {
		if ok, _ := filter.Allow(host, ""); !ok {
			t.Fatalf("%s should be allowed explicitly", host)
		}
	}
}
