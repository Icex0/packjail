//go:build !windows

package driver

import (
	"fmt"
	"os"
)

func containerUserArgs(rt containerRuntime) []string {
	if rt.Kind == "podman" {
		return []string{"--userns=keep-id"}
	}
	return nil
}

func containerUser(rt containerRuntime) string {
	if rt.Kind == "podman" {
		return ""
	}
	return fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
}
