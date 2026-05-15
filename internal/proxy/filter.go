package proxy

import (
	"strings"
	"sync"
)

// MethodSet is the set of HTTP methods allowed for a given host. A nil
// or empty set means "any method".
type MethodSet map[string]struct{}

func (m MethodSet) allows(method string) bool {
	if len(m) == 0 {
		return true
	}
	_, ok := m[strings.ToUpper(method)]
	return ok
}

// Filter is the proxy's allowlist. It supports exact-host and
// wildcard-suffix matching, plus optional per-host method restriction.
type Filter struct {
	mu        sync.RWMutex
	exact     map[string]MethodSet
	wildcards []wildcardRule
}

type wildcardRule struct {
	suffix  string // e.g. "cypress.io" — matches "*.cypress.io"
	methods MethodSet
}

// NewFilter returns an empty filter. Callers should populate it via
// AddExact / AddWildcard before serving.
func NewFilter() *Filter {
	return &Filter{exact: make(map[string]MethodSet)}
}

// AddExact allows the given exact hostname. Methods may be empty
// (allow any) or a list of uppercase HTTP methods.
func (f *Filter) AddExact(host string, methods ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return
	}
	f.exact[host] = mergeMethods(f.exact[host], methods)
}

// AddWildcard allows hostnames matching "*.suffix". The bare suffix
// itself is not matched.
func (f *Filter) AddWildcard(suffix string, methods ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	suffix = strings.ToLower(strings.TrimSpace(suffix))
	if suffix == "" {
		return
	}
	for i, w := range f.wildcards {
		if w.suffix == suffix {
			f.wildcards[i].methods = mergeMethods(w.methods, methods)
			return
		}
	}
	f.wildcards = append(f.wildcards, wildcardRule{
		suffix:  suffix,
		methods: mergeMethods(nil, methods),
	})
}

func mergeMethods(existing MethodSet, add []string) MethodSet {
	if len(add) == 0 {
		// "any method" wins over more-restrictive.
		return nil
	}
	if existing != nil && len(existing) == 0 {
		return nil
	}
	out := existing
	if out == nil {
		out = MethodSet{}
	}
	for _, m := range add {
		out[strings.ToUpper(m)] = struct{}{}
	}
	return out
}

// Allow reports whether host+method passes the filter. method may be
// empty for HTTPS CONNECT — in that case only host is checked.
//
// reason is a short human-readable explanation when allowed=false,
// suitable for the error UX.
func (f *Filter) Allow(host, method string) (allowed bool, reason string) {
	host = normalizeHost(host)
	if host == "" {
		return false, "missing or unparseable host"
	}
	f.mu.RLock()
	defer f.mu.RUnlock()

	if ms, ok := f.exact[host]; ok {
		if method != "" && !ms.allows(method) {
			return false, "method " + strings.ToUpper(method) + " is not allowed for " + host
		}
		return true, ""
	}
	for _, w := range f.wildcards {
		if matchesWildcard(host, w.suffix) {
			if method != "" && !w.methods.allows(method) {
				return false, "method " + strings.ToUpper(method) + " is not allowed for *." + w.suffix
			}
			return true, ""
		}
	}
	return false, host + " is not in the allowlist"
}

// normalizeHost strips port and lowercases. Returns "" if the input
// is unusable (empty, IP-literal-bracket-only, etc.).
func normalizeHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return ""
	}
	// Strip port if present. Be careful with IPv6 ("[::1]:443").
	if strings.HasPrefix(host, "[") {
		end := strings.Index(host, "]")
		if end < 0 {
			return ""
		}
		return host[:end+1]
	}
	if i := strings.LastIndexByte(host, ':'); i >= 0 {
		return host[:i]
	}
	return host
}

// matchesWildcard reports whether host matches "*.suffix". The bare
// suffix is intentionally not matched.
func matchesWildcard(host, suffix string) bool {
	if len(host) <= len(suffix)+1 {
		return false
	}
	if !strings.HasSuffix(host, suffix) {
		return false
	}
	return host[len(host)-len(suffix)-1] == '.'
}
