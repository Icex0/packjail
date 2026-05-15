package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Icex0/packjail/internal/driver"
)

// Parse splits args into packjail's own flags and the wrapped
// command's argv. We don't use the stdlib flag package because it
// reorders unknown flags, which would interfere with the wrapped
// command (e.g. "npm install --save-dev foo" must be passed through
// untouched).
//
// The rule is: flags before the first non-flag token are ours;
// everything from the first non-flag token onward is the wrapped
// command's argv.
func Parse(args []string) (Invocation, error) {
	var inv Invocation
	i := 0
	for ; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			break
		}
		switch {
		case a == "--":
			i++
			goto done
		case a == "--help" || a == "-h":
			inv.ShowHelp = true
		case a == "--version" || a == "-V":
			inv.ShowVersion = true
		case a == "--verbose" || a == "-v":
			inv.Verbose = true
		case a == "--dry-run":
			inv.DryRun = true
		case a == "--allow-user-npmrc":
			inv.AllowUserNpmrc = true
		case a == "--allow-registry-auth":
			inv.AllowRegistryAuth = true
		case a == "--allow-insecure-network":
			inv.AllowInsecureNetwork = true
		case a == "--allow-insecure-linux-network":
			inv.AllowInsecureNetwork = true
		case a == "--backend":
			i++
			if i >= len(args) {
				return inv, errors.New("--backend requires host, container, or auto")
			}
			b, err := parseBackend(args[i])
			if err != nil {
				return inv, err
			}
			inv.Backend = b
		case strings.HasPrefix(a, "--backend="):
			b, err := parseBackend(strings.TrimPrefix(a, "--backend="))
			if err != nil {
				return inv, err
			}
			inv.Backend = b
		case a == "--timeout":
			i++
			if i >= len(args) {
				return inv, errors.New("--timeout requires a duration")
			}
			d, err := time.ParseDuration(args[i])
			if err != nil || d <= 0 {
				return inv, errors.New("--timeout requires a positive duration like 30m or 90s")
			}
			inv.Timeout = d
		case strings.HasPrefix(a, "--timeout="):
			raw := strings.TrimPrefix(a, "--timeout=")
			d, err := time.ParseDuration(raw)
			if err != nil || d <= 0 {
				return inv, errors.New("--timeout= requires a positive duration like 30m or 90s")
			}
			inv.Timeout = d
		case a == "--min-package-age" || a == "--minimum-package-age":
			i++
			if i >= len(args) {
				return inv, errors.New("--min-package-age requires a duration")
			}
			d, err := parseNonNegativeDuration(args[i], "--min-package-age")
			if err != nil {
				return inv, err
			}
			inv.MinimumPackageAge = d
			inv.MinimumPackageAgeSet = true
		case strings.HasPrefix(a, "--min-package-age="):
			d, err := parseNonNegativeDuration(strings.TrimPrefix(a, "--min-package-age="), "--min-package-age=")
			if err != nil {
				return inv, err
			}
			inv.MinimumPackageAge = d
			inv.MinimumPackageAgeSet = true
		case strings.HasPrefix(a, "--minimum-package-age="):
			d, err := parseNonNegativeDuration(strings.TrimPrefix(a, "--minimum-package-age="), "--minimum-package-age=")
			if err != nil {
				return inv, err
			}
			inv.MinimumPackageAge = d
			inv.MinimumPackageAgeSet = true
		case a == "--skip-min-package-age" || a == "--skip-minimum-package-age":
			inv.SkipMinimumAge = true
		case a == "--allow":
			i++
			if i >= len(args) {
				return inv, errors.New("--allow requires a hostname argument")
			}
			inv.AllowHosts = append(inv.AllowHosts, args[i])
		case strings.HasPrefix(a, "--allow="):
			host := strings.TrimPrefix(a, "--allow=")
			if host == "" {
				return inv, errors.New("--allow= requires a hostname value")
			}
			inv.AllowHosts = append(inv.AllowHosts, host)
		default:
			return inv, fmt.Errorf("unknown flag: %s", a)
		}
	}
done:
	inv.Argv = args[i:]
	return inv, nil
}

func parseNonNegativeDuration(raw, flag string) (time.Duration, error) {
	if raw == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("%s requires a non-negative duration like 48h or 0", flag)
	}
	return d, nil
}

func parseBackend(raw string) (driver.Backend, error) {
	switch driver.Backend(raw) {
	case driver.BackendAuto, "auto":
		return driver.BackendAuto, nil
	case driver.BackendHost:
		return driver.BackendHost, nil
	case driver.BackendContainer:
		return driver.BackendContainer, nil
	default:
		return "", fmt.Errorf("--backend requires host, container, or auto, got %q", raw)
	}
}
