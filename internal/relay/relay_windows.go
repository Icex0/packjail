//go:build windows

package relay

import "context"

func Run(ctx context.Context, hostUnixSocket, listenAddr string, argv []string) int {
	return 1
}
