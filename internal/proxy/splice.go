package proxy

import (
	"io"
	"net"
	"sync"
)

// splice copies bytes between two connections in both directions until
// either side closes. On Linux, the kernel uses splice(2) under the
// hood for io.Copy between TCP connections.
func splice(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(a, b)
		closeWrite(a)
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(b, a)
		closeWrite(b)
	}()
	wg.Wait()
}

// closeWrite shuts down only the write half if the underlying type
// supports it (TCPConn does). This lets the peer drain in-flight
// bytes before the FIN, instead of getting an RST.
func closeWrite(c net.Conn) {
	type cw interface{ CloseWrite() error }
	if x, ok := c.(cw); ok {
		_ = x.CloseWrite()
	}
}
