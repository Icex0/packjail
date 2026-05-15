//go:build windows

package driver

func containerUserArgs(rt containerRuntime) []string {
	return nil
}

func containerUser(rt containerRuntime) string {
	return ""
}
