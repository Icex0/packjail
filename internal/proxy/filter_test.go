package proxy

import "testing"

func TestFilter_ExactAllow(t *testing.T) {
	f := NewFilter()
	f.AddExact("registry.npmjs.org")

	cases := []struct {
		host    string
		allowed bool
	}{
		{"registry.npmjs.org", true},
		{"REGISTRY.npmjs.org", true},     // case-insensitive
		{"registry.npmjs.org:443", true}, // port stripped
		{"evil.example.com", false},
		{"npmjs.org", false},
		{"sub.registry.npmjs.org", false},
	}
	for _, c := range cases {
		got, _ := f.Allow(c.host, "")
		if got != c.allowed {
			t.Errorf("Allow(%q): got %v, want %v", c.host, got, c.allowed)
		}
	}
}

func TestFilter_Wildcard(t *testing.T) {
	f := NewFilter()
	f.AddWildcard("cypress.io")

	cases := []struct {
		host    string
		allowed bool
	}{
		{"download.cypress.io", true},
		{"a.b.cypress.io", true},
		{"cypress.io", false},    // bare suffix not matched
		{"notcypress.io", false}, // must be label boundary
	}
	for _, c := range cases {
		got, _ := f.Allow(c.host, "")
		if got != c.allowed {
			t.Errorf("Allow(%q): got %v, want %v", c.host, got, c.allowed)
		}
	}
}

func TestFilter_MethodRestriction(t *testing.T) {
	f := NewFilter()
	f.AddExact("github.com", "GET")

	if ok, _ := f.Allow("github.com", "GET"); !ok {
		t.Error("GET to github.com should be allowed")
	}
	if ok, _ := f.Allow("github.com", "POST"); ok {
		t.Error("POST to github.com should be blocked")
	}
	// Empty method (CONNECT path) checks host only.
	if ok, _ := f.Allow("github.com", ""); !ok {
		t.Error("CONNECT to github.com should be allowed")
	}
}

func TestFilter_EmptyHost(t *testing.T) {
	f := NewFilter()
	if ok, _ := f.Allow("", ""); ok {
		t.Error("empty host should be denied")
	}
}
