//go:build !windows

package relay

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
)

// Run starts a TCP listener inside a sandbox network namespace, forwards each
// connection to hostUnixSocket, then runs argv while the relay is alive.
func Run(ctx context.Context, hostUnixSocket, listenAddr string, argv []string) int {
	if len(argv) == 0 {
		return 2
	}

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		_, _ = os.Stderr.WriteString("[packjail] relay listen failed: " + err.Error() + "\n")
		return 1
	}
	defer ln.Close()

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	go acceptLoop(ln, hostUnixSocket)

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = os.Environ()
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if wd, err := os.Getwd(); err == nil {
		cmd.Dir = wd
	}

	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		_, _ = os.Stderr.WriteString("[packjail] relay command failed: " + err.Error() + "\n")
		return 1
	}
	return 0
}

func acceptLoop(ln net.Listener, hostUnixSocket string) {
	for {
		client, err := ln.Accept()
		if err != nil {
			return
		}
		go forward(client, hostUnixSocket)
	}
}

func forward(client net.Conn, hostUnixSocket string) {
	defer client.Close()
	upstream, err := net.Dial("unix", hostUnixSocket)
	if err != nil {
		return
	}
	defer upstream.Close()

	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, client)
		closeWrite(upstream)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, upstream)
		closeWrite(client)
		done <- struct{}{}
	}()
	<-done
}

func closeWrite(c net.Conn) {
	type cw interface{ CloseWrite() error }
	if x, ok := c.(cw); ok {
		_ = x.CloseWrite()
	}
}
