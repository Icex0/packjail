// Package project locates the project root for a packjail
// invocation and identifies the package manager being wrapped.
package project

import (
	"errors"
	"os"
	"path/filepath"
)

// Project describes the resolved working context for one invocation.
type Project struct {
	Root    string // absolute path to the directory containing package.json
	Manager Manager
}

// ErrNoPackageJSON is returned when no package.json is found in the
// current directory or any ancestor up to the filesystem root.
var ErrNoPackageJSON = errors.New("no package.json found in this directory or any parent")

// Resolve walks up from startDir looking for a package.json. The first
// directory containing one is the project root.
func Resolve(startDir string) (string, error) {
	abs, err := filepath.Abs(startDir)
	if err != nil {
		return "", err
	}
	for dir := abs; ; {
		if fi, err := os.Stat(filepath.Join(dir, "package.json")); err == nil && !fi.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ErrNoPackageJSON
		}
		dir = parent
	}
}
