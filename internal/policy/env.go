package policy

import (
	"strings"
)

// FilterEnv applies the policy's allowlist + deny regexes to a slice of
// "KEY=VALUE" entries (as returned by os.Environ) and returns the
// surviving subset, suitable for passing to a child process.
func (p Policy) FilterEnv(env []string) []string {
	allow := make(map[string]struct{}, len(p.EnvAllowlist))
	for _, k := range p.EnvAllowlist {
		allow[k] = struct{}{}
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		name := kv[:eq]
		if !p.envAllowed(name, allow) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func (p Policy) envAllowed(name string, allow map[string]struct{}) bool {
	// Auth-token exact-allow runs before deny patterns so that
	// standardized names like NPM_TOKEN (which match the *TOKEN* deny
	// regex) can pass through when the user opts in via
	// --allow-registry-auth. Without the flag this loop is a no-op.
	if p.AllowRegistryAuth {
		for _, n := range p.EnvAllowExactWithAuth {
			if n == name {
				return true
			}
		}
	}
	for _, re := range p.EnvDenyPatterns {
		if re.MatchString(name) {
			return false
		}
	}
	if _, ok := allow[name]; ok {
		return true
	}
	for _, pfx := range p.EnvAllowPrefixes {
		if strings.HasPrefix(name, pfx) {
			return true
		}
	}
	return false
}
