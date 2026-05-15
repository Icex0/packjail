// Command packjail wraps a JavaScript package manager and runs it
// inside a hardened OS-level sandbox. See PLAN.md for the design.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Icex0/packjail/internal/cli"
	"github.com/Icex0/packjail/internal/relay"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()

	if len(os.Args) >= 5 && os.Args[1] == "__packjail-relay" {
		sep := -1
		for i := 4; i < len(os.Args); i++ {
			if os.Args[i] == "--" {
				sep = i
				break
			}
		}
		if sep < 0 {
			fmt.Fprintln(os.Stderr, "[packjail] relay usage: __packjail-relay <unix-socket> <listen-addr> -- <command> [args...]")
			os.Exit(2)
		}
		os.Exit(relay.Run(ctx, os.Args[2], os.Args[3], os.Args[sep+1:]))
	}

	code := cli.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	os.Exit(code)
}
