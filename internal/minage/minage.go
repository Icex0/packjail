// Package minage implements PackJail's pre-install exact-version minimum
// package age check. Range and tag resolution is handled by package-manager
// native age gates so "latest" can fall back to an older eligible version.
package minage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Icex0/packjail/internal/output"
	"github.com/Icex0/packjail/internal/project"
)

type Options struct {
	ProjectRoot   string
	Argv          []string
	MinAge        time.Duration
	IncludeRanges bool
	Stderr        io.Writer
	Verbose       bool
}

type packageSpec struct {
	Name    string
	Version string
	Source  string
}

type finding struct {
	Name      string
	Version   string
	Published time.Time
	Source    string
}

type ResolutionSummary struct {
	Checked           int
	DirectFallbacks   []Fallback
	ResolvedFallbacks []Fallback
}

type Fallback struct {
	Name            string
	Source          string
	Latest          string
	LatestPublished time.Time
	Eligible        string
	Installed       string
}

var exactVersionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?$`)

func Check(ctx context.Context, opts Options) error {
	if opts.MinAge <= 0 || len(opts.Argv) < 2 {
		return nil
	}
	if !isInstallLike(opts.Argv) {
		return nil
	}

	specs := collectSpecs(opts.ProjectRoot, opts.Argv, opts.IncludeRanges)
	if len(specs) == 0 {
		return nil
	}
	if opts.Verbose {
		fmt.Fprintf(opts.Stderr, "%s checking minimum package age (%s) for %d exact package versions\n", output.Prefix(opts.Stderr), opts.MinAge, len(specs))
	}

	client := &http.Client{Timeout: 15 * time.Second}
	cutoff := time.Now().Add(-opts.MinAge)
	var findings []finding
	for _, spec := range specs {
		published, version, ok, err := publishedAt(ctx, client, spec)
		if err != nil {
			return fmt.Errorf("%s %w", output.ErrorPrefix(opts.Stderr), err)
		}
		if !ok {
			continue
		}
		if published.After(cutoff) {
			findings = append(findings, finding{
				Name:      spec.Name,
				Version:   version,
				Published: published,
				Source:    spec.Source,
			})
		}
	}
	if len(findings) == 0 {
		return nil
	}
	return formatFindings(opts.Stderr, opts.MinAge, findings)
}

func AnalyzeResolution(ctx context.Context, root string, argv []string, minAge time.Duration) (ResolutionSummary, error) {
	var summary ResolutionSummary
	if minAge <= 0 || len(argv) < 2 || !isInstallLike(argv) {
		return summary, nil
	}
	specs := collectRangeSpecs(root, argv)
	if len(specs) == 0 {
		return summary, nil
	}
	client := &http.Client{Timeout: 15 * time.Second}
	cutoff := time.Now().Add(-minAge)
	for _, spec := range specs {
		doc, ok, err := fetchRegistryDoc(ctx, client, spec.Name)
		if err != nil {
			return summary, err
		}
		if !ok {
			continue
		}
		latest := doc.DistTags["latest"]
		if latest == "" {
			continue
		}
		latestPublished, ok := parseRegistryTime(doc.Time[latest])
		if !ok {
			continue
		}
		summary.Checked++
		if !latestPublished.After(cutoff) {
			continue
		}
		eligible := newestEligibleVersion(doc.Time, cutoff)
		summary.DirectFallbacks = append(summary.DirectFallbacks, Fallback{
			Name:            spec.Name,
			Source:          spec.Source,
			Latest:          latest,
			LatestPublished: latestPublished,
			Eligible:        eligible,
		})
	}
	return summary, nil
}

func AnalyzeInstalledFallbacks(ctx context.Context, root string, minAge time.Duration) (ResolutionSummary, error) {
	var summary ResolutionSummary
	if minAge <= 0 {
		return summary, nil
	}
	specs := dedupe(append(append(append(
		specsFromPackageLock(filepath.Join(root, "package-lock.json")),
		specsFromPnpmLock(filepath.Join(root, "pnpm-lock.yaml"))...),
		specsFromYarnLock(filepath.Join(root, "yarn.lock"))...),
		specsFromBunLock(filepath.Join(root, "bun.lock"))...))
	if len(specs) == 0 {
		return summary, nil
	}
	client := &http.Client{Timeout: 15 * time.Second}
	cutoff := time.Now().Add(-minAge)
	for _, spec := range specs {
		doc, ok, err := fetchRegistryDoc(ctx, client, spec.Name)
		if err != nil {
			return summary, err
		}
		if !ok {
			continue
		}
		latest := doc.DistTags["latest"]
		if latest == "" || latest == spec.Version {
			continue
		}
		latestPublished, ok := parseRegistryTime(doc.Time[latest])
		if !ok || !latestPublished.After(cutoff) {
			continue
		}
		summary.Checked++
		summary.ResolvedFallbacks = append(summary.ResolvedFallbacks, Fallback{
			Name:            spec.Name,
			Source:          spec.Source,
			Latest:          latest,
			LatestPublished: latestPublished,
			Installed:       spec.Version,
		})
	}
	return summary, nil
}

func collectRangeSpecs(root string, argv []string) []packageSpec {
	all := append(specsFromArgs(argv, true), specsFromPackageJSON(filepath.Join(root, "package.json"), true)...)
	exact := collectSpecs(root, argv, false)
	exactKeys := map[string]bool{}
	for _, spec := range exact {
		exactKeys[spec.Name] = true
	}
	var ranges []packageSpec
	for _, spec := range all {
		if exactKeys[spec.Name] {
			continue
		}
		ranges = append(ranges, spec)
	}
	return dedupe(ranges)
}

func FillInstalledVersions(root string, summary *ResolutionSummary) {
	if summary == nil {
		return
	}
	for i := range summary.DirectFallbacks {
		summary.DirectFallbacks[i].Installed = installedVersion(root, summary.DirectFallbacks[i].Name)
	}
}

func FormatResolutionSummary(w io.Writer, summary ResolutionSummary) string {
	if summary.Checked == 0 && len(summary.DirectFallbacks) == 0 && len(summary.ResolvedFallbacks) == 0 {
		return ""
	}
	var b strings.Builder
	p := output.SuccessPrefix(w)
	if len(summary.DirectFallbacks) == 0 && len(summary.ResolvedFallbacks) == 0 {
		fmt.Fprintf(&b, "%s minimum package age: no newer-than-policy versions were selected\n", p)
		return b.String()
	}
	if len(summary.DirectFallbacks) > 0 {
		fmt.Fprintf(&b, "%s minimum package age: used older eligible versions for %d direct package(s)\n", p, len(summary.DirectFallbacks))
		formatFallbackLines(&b, p, summary.DirectFallbacks)
	}
	if len(summary.ResolvedFallbacks) > 0 {
		fmt.Fprintf(&b, "%s minimum package age: registry latest was too new for %d installed package(s)\n", p, len(summary.ResolvedFallbacks))
		formatInstalledLatestLines(&b, p, summary.ResolvedFallbacks)
	}
	return b.String()
}

func formatFallbackLines(b *strings.Builder, p string, fallbacks []Fallback) {
	for _, f := range fallbacks {
		age := time.Since(f.LatestPublished).Round(time.Minute)
		installed := f.Installed
		if installed == "" {
			installed = f.Eligible
		}
		if installed != "" {
			fmt.Fprintf(b, "%s   %s: installed %s instead of latest %s (published %s ago)", p, f.Name, installed, f.Latest, age)
		} else {
			fmt.Fprintf(b, "%s   %s: avoided latest %s (published %s ago)", p, f.Name, f.Latest, age)
		}
		if f.Source != "" {
			fmt.Fprintf(b, " (%s)", f.Source)
		}
		b.WriteByte('\n')
	}
}

func formatInstalledLatestLines(b *strings.Builder, p string, fallbacks []Fallback) {
	for _, f := range fallbacks {
		age := time.Since(f.LatestPublished).Round(time.Minute)
		fmt.Fprintf(b, "%s   %s: installed %s; registry latest is %s (published %s ago)", p, f.Name, f.Installed, f.Latest, age)
		if f.Source != "" {
			fmt.Fprintf(b, " (%s)", f.Source)
		}
		b.WriteByte('\n')
	}
}

func HasResolutionSummary(summary ResolutionSummary) bool {
	return summary.Checked > 0 || len(summary.DirectFallbacks) > 0 || len(summary.ResolvedFallbacks) > 0
}

func isInstallLike(argv []string) bool {
	if len(argv) < 2 {
		return false
	}
	cmd := project.FromCommand(filepath.Base(argv[0]))
	sub := argv[1]
	switch cmd {
	case project.NPM:
		switch sub {
		case "install", "i", "ci", "add", "update", "up", "rebuild", "dedupe":
			return true
		}
	case project.PNPM:
		switch sub {
		case "install", "i", "add", "update", "up", "ci":
			return true
		}
	case project.Yarn:
		switch sub {
		case "install", "add", "upgrade":
			return true
		}
	case project.Bun:
		switch sub {
		case "install", "i", "add", "update", "upgrade":
			return true
		}
	}
	return false
}

func collectSpecs(root string, argv []string, includeRanges bool) []packageSpec {
	var specs []packageSpec
	specs = append(specs, specsFromArgs(argv, includeRanges)...)
	specs = append(specs, specsFromPackageJSON(filepath.Join(root, "package.json"), includeRanges)...)
	specs = append(specs, specsFromPackageLock(filepath.Join(root, "package-lock.json"))...)
	specs = append(specs, specsFromYarnLock(filepath.Join(root, "yarn.lock"))...)
	specs = append(specs, specsFromPnpmLock(filepath.Join(root, "pnpm-lock.yaml"))...)
	specs = append(specs, specsFromBunLock(filepath.Join(root, "bun.lock"))...)
	return dedupe(specs)
}

func specsFromArgs(argv []string, includeRanges bool) []packageSpec {
	if len(argv) < 2 {
		return nil
	}
	cmd := project.FromCommand(filepath.Base(argv[0]))
	sub := argv[1]
	start := 2
	switch cmd {
	case project.NPM:
		if sub != "install" && sub != "i" && sub != "add" && sub != "update" && sub != "up" {
			return nil
		}
	case project.PNPM:
		if sub != "add" && sub != "install" && sub != "i" && sub != "update" && sub != "up" {
			return nil
		}
	case project.Yarn:
		if sub != "add" && sub != "upgrade" {
			return nil
		}
	case project.Bun:
		if sub != "add" && sub != "install" && sub != "i" && sub != "update" && sub != "upgrade" {
			return nil
		}
	default:
		return nil
	}
	var out []packageSpec
	for _, arg := range stripFlags(argv[start:]) {
		if spec, ok := parsePackageSpec(arg, "command", includeRanges); ok {
			out = append(out, spec)
		}
	}
	return out
}

func stripFlags(args []string) []string {
	var out []string
	skipNext := false
	for _, arg := range args {
		if skipNext {
			skipNext = false
			continue
		}
		if arg == "--" {
			continue
		}
		if strings.HasPrefix(arg, "-") {
			if !strings.Contains(arg, "=") && flagTakesValue(arg) {
				skipNext = true
			}
			continue
		}
		out = append(out, arg)
	}
	return out
}

func flagTakesValue(flag string) bool {
	switch flag {
	case "--registry", "--tag", "--workspace", "-w", "--filter", "--scope", "--cache", "--prefix", "--cwd", "-C":
		return true
	}
	return false
}

func specsFromPackageJSON(path string, includeRanges bool) []packageSpec {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc struct {
		Dependencies         map[string]string `json:"dependencies"`
		DevDependencies      map[string]string `json:"devDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
		PeerDependencies     map[string]string `json:"peerDependencies"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil
	}
	var out []packageSpec
	for section, deps := range map[string]map[string]string{
		"dependencies":         doc.Dependencies,
		"devDependencies":      doc.DevDependencies,
		"optionalDependencies": doc.OptionalDependencies,
		"peerDependencies":     doc.PeerDependencies,
	} {
		for name, version := range deps {
			if spec, ok := normalizeSpec(name, version, "package.json "+section, includeRanges); ok {
				out = append(out, spec)
			}
		}
	}
	return out
}

func specsFromPackageLock(path string) []packageSpec {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc struct {
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
		Dependencies map[string]struct {
			Version string `json:"version"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil
	}
	var out []packageSpec
	for p, meta := range doc.Packages {
		name := nameFromNodeModulesPath(p)
		if name == "" || !exactVersionRE.MatchString(meta.Version) {
			continue
		}
		out = append(out, packageSpec{Name: name, Version: meta.Version, Source: "package-lock.json"})
	}
	for name, meta := range doc.Dependencies {
		if !exactVersionRE.MatchString(meta.Version) {
			continue
		}
		out = append(out, packageSpec{Name: name, Version: meta.Version, Source: "package-lock.json"})
	}
	return out
}

func specsFromYarnLock(path string) []packageSpec {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []packageSpec
	var pending []string
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && strings.HasSuffix(line, ":") {
			pending = yarnNamesFromKey(strings.TrimSuffix(strings.TrimSpace(line), ":"))
			continue
		}
		if len(pending) > 0 && strings.HasPrefix(strings.TrimSpace(line), "version ") {
			version := strings.Trim(strings.TrimPrefix(strings.TrimSpace(line), "version "), `"'`)
			if exactVersionRE.MatchString(version) {
				for _, name := range pending {
					out = append(out, packageSpec{Name: name, Version: version, Source: "yarn.lock"})
				}
			}
			pending = nil
		}
	}
	return out
}

func specsFromPnpmLock(path string) []packageSpec {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []packageSpec
	for _, line := range strings.Split(string(b), "\n") {
		raw := strings.TrimSpace(strings.TrimSuffix(line, ":"))
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		raw = strings.Trim(raw, `"'`)
		raw = strings.TrimPrefix(raw, "/")
		if strings.Contains(raw, ":") {
			continue
		}
		if i := strings.Index(raw, "("); i >= 0 {
			raw = raw[:i]
		}
		name, version, ok := splitNameVersion(raw)
		if !ok || !exactVersionRE.MatchString(version) {
			continue
		}
		out = append(out, packageSpec{Name: name, Version: version, Source: "pnpm-lock.yaml"})
	}
	return out
}

func specsFromBunLock(path string) []packageSpec {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []packageSpec
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, ":[") && !strings.Contains(line, ": [") {
			continue
		}
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name := strings.Trim(strings.TrimSpace(key), `"'`)
		rest = strings.TrimSpace(rest)
		if !strings.HasPrefix(rest, "[") {
			continue
		}
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "["))
		if rest == "" {
			continue
		}
		first, _, _ := strings.Cut(rest, ",")
		resolved := strings.Trim(strings.TrimSpace(first), `"'`)
		spec, ok := parsePackageSpec(resolved, "bun.lock", false)
		if !ok {
			continue
		}
		if spec.Name == "" {
			spec.Name = name
		}
		out = append(out, spec)
	}
	return out
}

func parsePackageSpec(raw, source string, includeRanges bool) (packageSpec, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, ".") || strings.Contains(raw, "://") {
		return packageSpec{}, false
	}
	if strings.HasPrefix(raw, "npm:") {
		raw = strings.TrimPrefix(raw, "npm:")
	}
	if i := strings.Index(raw, "@npm:"); i >= 0 {
		raw = raw[i+5:]
	}
	name, version, ok := splitNameVersion(raw)
	if !ok {
		name = raw
		version = "latest"
	}
	return normalizeSpec(name, version, source, includeRanges)
}

func normalizeSpec(name, version, source string, includeRanges bool) (packageSpec, bool) {
	name = strings.TrimSpace(name)
	version = strings.TrimSpace(version)
	if name == "" || strings.HasPrefix(version, "file:") || strings.HasPrefix(version, "link:") ||
		strings.HasPrefix(version, "workspace:") || strings.HasPrefix(version, "git") ||
		strings.HasPrefix(version, "catalog:") || strings.Contains(version, "://") {
		return packageSpec{}, false
	}
	if !exactVersionRE.MatchString(version) {
		if !includeRanges {
			return packageSpec{}, false
		}
		version = "latest"
	}
	return packageSpec{Name: name, Version: version, Source: source}, true
}

func splitNameVersion(raw string) (string, string, bool) {
	raw = strings.Trim(raw, `"'`)
	if strings.HasPrefix(raw, "@") {
		i := strings.LastIndex(raw, "@")
		if i <= 0 {
			return "", "", false
		}
		return raw[:i], raw[i+1:], true
	}
	i := strings.LastIndex(raw, "@")
	if i <= 0 {
		return "", "", false
	}
	return raw[:i], raw[i+1:], true
}

func nameFromNodeModulesPath(p string) string {
	const marker = "node_modules/"
	i := strings.LastIndex(p, marker)
	if i < 0 {
		return ""
	}
	rest := p[i+len(marker):]
	parts := strings.Split(rest, "/")
	if len(parts) == 0 {
		return ""
	}
	if strings.HasPrefix(parts[0], "@") && len(parts) >= 2 {
		return parts[0] + "/" + parts[1]
	}
	return parts[0]
}

func yarnNamesFromKey(key string) []string {
	var out []string
	for _, part := range strings.Split(key, ",") {
		part = strings.Trim(strings.TrimSpace(part), `"'`)
		name, _, ok := splitNameVersion(part)
		if ok {
			out = append(out, name)
		}
	}
	return out
}

func dedupe(in []packageSpec) []packageSpec {
	seen := map[string]packageSpec{}
	for _, spec := range in {
		if spec.Name == "" || spec.Version == "" {
			continue
		}
		key := spec.Name + "@" + spec.Version
		if _, ok := seen[key]; !ok || spec.Source != "package.json dependencies" {
			seen[key] = spec
		}
	}
	out := make([]packageSpec, 0, len(seen))
	for _, spec := range seen {
		out = append(out, spec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].Version < out[j].Version
		}
		return out[i].Name < out[j].Name
	})
	return out
}

type registryDoc struct {
	DistTags map[string]string `json:"dist-tags"`
	Time     map[string]string `json:"time"`
}

func publishedAt(ctx context.Context, client *http.Client, spec packageSpec) (time.Time, string, bool, error) {
	doc, ok, err := fetchRegistryDoc(ctx, client, spec.Name)
	if err != nil || !ok {
		return time.Time{}, "", false, err
	}
	version := spec.Version
	if !exactVersionRE.MatchString(version) {
		version = doc.DistTags[version]
	}
	if version == "" {
		version = doc.DistTags["latest"]
	}
	t, ok := parseRegistryTime(doc.Time[version])
	if !ok {
		return time.Time{}, "", false, fmt.Errorf("minimum package age check failed for %s@%s: registry metadata did not include a publish time", spec.Name, version)
	}
	return t, version, true, nil
}

func fetchRegistryDoc(ctx context.Context, client *http.Client, name string) (registryDoc, bool, error) {
	u := "https://registry.npmjs.org/" + url.PathEscape(name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return registryDoc{}, false, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return registryDoc{}, false, fmt.Errorf("minimum package age check failed for %s: %w", name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return registryDoc{}, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return registryDoc{}, false, fmt.Errorf("minimum package age check failed for %s: registry returned %s", name, resp.Status)
	}
	var doc registryDoc
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return registryDoc{}, false, fmt.Errorf("minimum package age check failed for %s: %w", name, err)
	}
	return doc, true, nil
}

func parseRegistryTime(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, raw)
	return t, err == nil
}

func newestEligibleVersion(times map[string]string, cutoff time.Time) string {
	var best string
	var bestTime time.Time
	for version, raw := range times {
		if version == "created" || version == "modified" {
			continue
		}
		t, ok := parseRegistryTime(raw)
		if !ok || t.After(cutoff) {
			continue
		}
		if best == "" || t.After(bestTime) {
			best = version
			bestTime = t
		}
	}
	return best
}

func installedVersion(root, name string) string {
	p := filepath.Join(root, "node_modules")
	if strings.HasPrefix(name, "@") {
		parts := strings.SplitN(name, "/", 2)
		if len(parts) != 2 {
			return ""
		}
		p = filepath.Join(p, parts[0], parts[1], "package.json")
	} else {
		p = filepath.Join(p, name, "package.json")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	var doc struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return ""
	}
	return doc.Version
}

func formatFindings(w io.Writer, minAge time.Duration, findings []finding) error {
	var b strings.Builder
	p := output.ErrorPrefix(w)
	fmt.Fprintf(&b, "%s Blocked package versions newer than %s\n", p, minAge)
	for _, f := range findings {
		age := time.Since(f.Published).Round(time.Minute)
		fmt.Fprintf(&b, "%s   %s@%s — published %s ago", p, f.Name, f.Version, age)
		if f.Source != "" {
			fmt.Fprintf(&b, " (%s)", f.Source)
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "%s\n", p)
	fmt.Fprintf(&b, "%s To bypass this policy for a trusted install, use --skip-min-package-age or lower --min-package-age.\n", p)
	return errors.New(b.String())
}
