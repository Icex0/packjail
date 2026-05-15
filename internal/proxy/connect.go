package proxy

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"time"
)

// handleConnect serves an HTTPS CONNECT request. The flow:
//  1. Accept the CONNECT, hijack the connection.
//  2. Reply 200 to signal the tunnel is open.
//  3. Read the client's TLS ClientHello.
//  4. Extract the SNI; check it against the filter.
//  5. If allowed, dial the upstream, replay the ClientHello, splice.
//  6. If denied, close the connection.
//
// We never read or write the TLS application data — once we splice,
// bytes flow through opaquely.
func (p *Proxy) handleConnect(w http.ResponseWriter, r *http.Request) {
	hostFromReq := normalizeHost(r.Host)
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return
	}
	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer clientConn.Close()

	// Send 200 so the client starts its TLS handshake.
	if _, err := clientConn.Write([]byte("HTTP/1.1 200 OK\r\n\r\n")); err != nil {
		return
	}

	// Read the ClientHello so we can extract SNI. Bound the read with
	// a short deadline — a stuck client must not pin a goroutine.
	_ = clientConn.SetReadDeadline(time.Now().Add(10 * time.Second))
	sni, record, err := extractSNI(clientConn)
	_ = clientConn.SetReadDeadline(time.Time{})
	if err != nil {
		p.recordReject(hostFromReq, "", "could not extract SNI: "+err.Error())
		return
	}

	// Cross-check: SNI should match (or be a subdomain of) the
	// CONNECT host. Inconsistency is a strong signal of evasion —
	// reject and log both.
	host := normalizeHost(sni)
	if hostFromReq != "" && host != hostFromReq {
		p.recordReject(hostFromReq+" (SNI="+host+")", "", "SNI does not match CONNECT host")
		return
	}

	allowed, reason := p.filter.Allow(host, "")
	if !allowed {
		p.recordReject(host, "", reason)
		return
	}

	upstream, err := net.DialTimeout("tcp", net.JoinHostPort(host, portFromConnect(r.Host)), 15*time.Second)
	if err != nil {
		return
	}
	defer upstream.Close()

	// Replay the ClientHello we already consumed.
	if _, err := io.Copy(upstream, bytes.NewReader(record)); err != nil {
		return
	}
	splice(clientConn, upstream)
}

// portFromConnect extracts the port from a CONNECT host:port. Defaults
// to 443 if absent (some clients omit the port for HTTPS).
func portFromConnect(hostPort string) string {
	_, port, err := net.SplitHostPort(hostPort)
	if err != nil || port == "" {
		return "443"
	}
	return port
}
