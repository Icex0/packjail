package sandbox

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func toolReadOnlyPaths(argv []string) []string {
	if runtime.GOOS == "linux" {
		return linuxToolReadOnlyPaths(argv)
	}
	if runtime.GOOS == "darwin" {
		return darwinToolReadOnlyPaths(argv)
	}
	return nil
}

func sandboxPath(argv []string) string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	names := []string{"sh", "bash", "zsh", "env", "node", "npm", "npx", "pnpm", "yarn", "bun", "git", "curl"}
	if len(argv) > 0 {
		names = append(names, argv[0])
	}
	dirs := []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin", "/opt/homebrew/bin", "/usr/local/bin"}
	for _, name := range names {
		p, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		addPathDir(&dirs, filepath.Dir(p))
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			addPathDir(&dirs, filepath.Dir(resolved))
		}
	}
	return strings.Join(dirs, string(os.PathListSeparator))
}

func addPathDir(dirs *[]string, dir string) {
	if dir == "" {
		return
	}
	dir = filepath.Clean(dir)
	for _, deny := range []string{
		"/opt/homebrew/etc", "/opt/homebrew/var",
		"/usr/local/etc", "/usr/local/var",
		"/opt/local/etc", "/opt/local/var",
		"/Library", "/Users",
	} {
		if pathIsWithin(dir, deny) {
			return
		}
	}
	if _, err := os.Stat(dir); err != nil {
		return
	}
	if !slices.Contains(*dirs, dir) {
		*dirs = append(*dirs, dir)
	}
}

func darwinToolReadOnlyPaths(argv []string) []string {
	names := []string{"sh", "bash", "zsh", "env", "node", "npm", "npx", "pnpm", "yarn", "bun", "git", "curl"}
	if len(argv) > 0 {
		names = append(names, argv[0])
	}

	var out []string
	addRoot := func(p string) {
		if p == "" {
			return
		}
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			p = resolved
		}
		if p = safeToolPathRoot(p); p == "" {
			return
		}
		if p == string(filepath.Separator) {
			return
		}
		if _, err := os.Stat(p); err != nil {
			return
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	addExact := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		if p == string(filepath.Separator) {
			return
		}
		if _, err := os.Stat(p); err != nil {
			return
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}

	for _, name := range names {
		p, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		addExact(filepath.Dir(p))
		addRoot(p)
		for _, dep := range machoDeps(p) {
			addExact(filepath.Dir(dep))
			addExact(filepath.Dir(filepath.Dir(dep)))
			for _, certPath := range homebrewOpenSSLCertPaths(dep) {
				addRoot(certPath)
				addExact(certPath)
			}
			addRoot(dep)
		}
	}
	return out
}

func linuxToolReadOnlyPaths(argv []string) []string {
	names := []string{"sh", "bash", "env", "node", "npm", "npx", "pnpm", "yarn", "bun", "git", "curl"}
	if len(argv) > 0 {
		names = append(names, argv[0])
	}

	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		if p == string(filepath.Separator) {
			return
		}
		if _, err := os.Stat(p); err != nil {
			return
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}

	for _, name := range names {
		p, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		add(p)
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			add(resolved)
		}
	}
	return out
}

func homebrewOpenSSLCertPaths(p string) []string {
	p = filepath.Clean(p)
	for _, prefix := range []string{"/opt/homebrew/opt/", "/usr/local/opt/"} {
		if !strings.HasPrefix(p, prefix) {
			continue
		}
		rest := strings.TrimPrefix(p, prefix)
		parts := strings.Split(rest, string(filepath.Separator))
		if len(parts) == 0 || !strings.HasPrefix(parts[0], "openssl@") {
			continue
		}
		base := strings.TrimSuffix(strings.TrimSuffix(prefix, "/opt/"), "/")
		if strings.HasPrefix(prefix, "/opt/homebrew/") {
			base = "/opt/homebrew"
		} else {
			base = "/usr/local"
		}
		return existingOpenSSLCertPaths(filepath.Join(base, "etc", parts[0]))
	}
	return nil
}

func existingOpenSSLCertPaths(configDir string) []string {
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		if _, err := os.Stat(p); err != nil {
			return
		}
		p = filepath.Clean(p)
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}

	certFile := filepath.Join(configDir, "cert.pem")
	add(filepath.Join(configDir, "openssl.cnf"))
	add(certFile)
	if resolved, err := filepath.EvalSymlinks(certFile); err == nil {
		add(resolved)
		add(filepath.Dir(resolved))
	}
	add(filepath.Join(configDir, "certs"))
	return out
}

func machoDeps(p string) []string {
	resolved := p
	if r, err := filepath.EvalSymlinks(p); err == nil {
		resolved = r
	}
	out, err := exec.Command("otool", "-L", resolved).Output()
	if err != nil {
		return nil
	}
	var deps []string
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "/") {
			continue
		}
		if i := strings.IndexByte(line, ' '); i >= 0 {
			line = line[:i]
		}
		deps = append(deps, line)
	}
	return deps
}

func safeToolPathRoot(p string) string {
	p = filepath.Clean(p)
	for _, deny := range []string{
		"/opt/homebrew/etc", "/opt/homebrew/var",
		"/usr/local/etc", "/usr/local/var",
		"/opt/local/etc", "/opt/local/var",
		"/Library/Keychains", "/Library/Preferences", "/Library/Application Support",
	} {
		if pathIsWithin(p, deny) {
			return ""
		}
	}

	for _, prefix := range []string{"/opt/homebrew/Cellar/", "/usr/local/Cellar/"} {
		if strings.HasPrefix(p, prefix) {
			rest := strings.TrimPrefix(p, prefix)
			parts := strings.Split(rest, string(filepath.Separator))
			if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
				return filepath.Join(strings.TrimSuffix(prefix, string(filepath.Separator)), parts[0], parts[1])
			}
		}
	}
	for _, prefix := range []string{"/opt/homebrew/opt/", "/usr/local/opt/", "/opt/local/"} {
		if strings.HasPrefix(p, prefix) {
			rest := strings.TrimPrefix(p, prefix)
			parts := strings.Split(rest, string(filepath.Separator))
			if len(parts) >= 1 && parts[0] != "" {
				return filepath.Join(strings.TrimSuffix(prefix, string(filepath.Separator)), parts[0])
			}
		}
	}
	for _, prefix := range []string{"/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin", "/usr/local/sbin"} {
		if pathIsWithin(p, prefix) {
			return prefix
		}
	}
	return p
}

func pathIsWithin(p, root string) bool {
	p = filepath.Clean(p)
	root = filepath.Clean(root)
	return p == root || strings.HasPrefix(p, root+string(filepath.Separator))
}
