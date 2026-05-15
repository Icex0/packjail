// Package agegate applies package-manager-native minimum release age
// controls so normal "latest" or range resolution can fall back to an
// older eligible version instead of hard failing.
package agegate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Icex0/packjail/internal/project"
)

type Result struct {
	Argv   []string
	Env    []string
	Native bool
}

func Apply(root, home string, argv, env []string, minAge time.Duration) (Result, error) {
	out := Result{
		Argv: append([]string{}, argv...),
		Env:  append([]string{}, env...),
	}
	if minAge <= 0 || len(argv) < 2 {
		return out, nil
	}
	switch project.FromCommand(filepath.Base(argv[0])) {
	case project.NPM:
		out.Argv = append(out.Argv, "--before="+time.Now().Add(-minAge).UTC().Format(time.RFC3339))
		out.Native = true
	case project.PNPM:
		minutes := ceilDuration(minAge, time.Minute)
		out.Argv = append(out.Argv, "--config.minimumReleaseAge="+strconv.FormatInt(minutes, 10))
		out.Env = overrideEnv(out.Env, map[string]string{
			"npm_config_minimum_release_age": strconv.FormatInt(minutes, 10),
			"NPM_CONFIG_MINIMUM_RELEASE_AGE": strconv.FormatInt(minutes, 10),
		})
		if home != "" {
			if err := appendConfigLine(filepath.Join(home, ".npmrc"), "minimumReleaseAge="+strconv.FormatInt(minutes, 10)); err != nil {
				return out, err
			}
		}
		out.Native = true
	case project.Yarn:
		minutes := ceilDuration(minAge, time.Minute)
		out.Env = overrideEnv(out.Env, map[string]string{
			"YARN_NPM_MINIMAL_AGE_GATE": strconv.FormatInt(minutes, 10),
		})
		out.Native = yarnSupportsNativeAgeGate(root)
	case project.Bun:
		seconds := ceilDuration(minAge, time.Second)
		out.Argv = append(out.Argv, "--minimum-release-age", strconv.FormatInt(seconds, 10))
		out.Native = true
	}
	return out, nil
}

func yarnSupportsNativeAgeGate(root string) bool {
	b, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return false
	}
	var doc struct {
		PackageManager string `json:"packageManager"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return false
	}
	name, version, ok := strings.Cut(doc.PackageManager, "@")
	if !ok || name != "yarn" {
		return false
	}
	major, minor, ok := parseMajorMinor(version)
	if !ok {
		return false
	}
	return major > 4 || (major == 4 && minor >= 10)
}

func parseMajorMinor(version string) (int, int, bool) {
	version = strings.TrimPrefix(version, "v")
	fields := strings.Split(version, ".")
	if len(fields) < 2 {
		return 0, 0, false
	}
	major, err := strconv.Atoi(trimNumericPrefix(fields[0]))
	if err != nil {
		return 0, 0, false
	}
	minor, err := strconv.Atoi(trimNumericPrefix(fields[1]))
	if err != nil {
		return 0, 0, false
	}
	return major, minor, true
}

func trimNumericPrefix(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

func ceilDuration(d, unit time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	n := d / unit
	if d%unit != 0 {
		n++
	}
	return int64(n)
}

func appendConfigLine(path, line string) error {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	body := strings.TrimRight(string(old), "\n")
	if body != "" {
		body += "\n"
	}
	body += line + "\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(body), 0o600)
}

func overrideEnv(env []string, overrides map[string]string) []string {
	out := make([]string, 0, len(env)+len(overrides))
	seen := make(map[string]bool, len(overrides))
	for _, kv := range env {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			out = append(out, kv)
			continue
		}
		key := kv[:eq]
		if v, ok := overrides[key]; ok {
			out = append(out, key+"="+v)
			seen[key] = true
		} else {
			out = append(out, kv)
		}
	}
	for k, v := range overrides {
		if !seen[k] {
			out = append(out, k+"="+v)
		}
	}
	return out
}
