package proxy

import (
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// handleHTTP forwards a plain HTTP request. Filtering is by Host
// header. We use a hand-rolled forwarder rather than http.Transport
// so we control connection reuse and don't accidentally cache TLS.
//
// Plain HTTP to a registry is unusual — npm has been HTTPS-only for
// years — but we still need to support the path because some local
// mirrors or corporate setups use it.
func (p *Proxy) handleHTTP(w http.ResponseWriter, r *http.Request) {
	// Reject anything that doesn't look like a forward-proxy request.
	if r.URL.Host == "" {
		http.Error(w, "packjail proxy: only forward-proxy requests are supported", http.StatusBadRequest)
		return
	}
	host := normalizeHost(r.URL.Host)
	allowed, reason := p.filter.Allow(host, r.Method)
	if !allowed {
		p.recordReject(host, r.Method, reason)
		http.Error(w, "[packjail] blocked by allowlist — "+reason, http.StatusForbidden)
		return
	}

	port := r.URL.Port()
	if port == "" {
		port = "80"
	}
	upstream, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 15*time.Second)
	if err != nil {
		http.Error(w, "[packjail] upstream dial failed", http.StatusBadGateway)
		return
	}
	defer upstream.Close()

	// Re-emit the request line + headers, omitting hop-by-hop fields.
	if err := writeRequestLine(upstream, r); err != nil {
		return
	}
	if r.ContentLength > 0 || r.Body != nil {
		_, _ = io.Copy(upstream, r.Body)
	}

	// Hijack the response so we can pump bytes back without the
	// stdlib trying to interpret them.
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return
	}
	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer clientConn.Close()
	_, _ = io.Copy(clientConn, upstream)
}

func writeRequestLine(w io.Writer, r *http.Request) error {
	var b strings.Builder
	b.WriteString(r.Method)
	b.WriteByte(' ')
	if r.URL.RequestURI() != "" {
		b.WriteString(r.URL.RequestURI())
	} else {
		b.WriteByte('/')
	}
	b.WriteByte(' ')
	b.WriteString("HTTP/1.1\r\n")
	b.WriteString("Host: ")
	b.WriteString(r.URL.Host)
	b.WriteString("\r\n")
	for k, vs := range r.Header {
		if isHopByHop(k) {
			continue
		}
		for _, v := range vs {
			b.WriteString(k)
			b.WriteString(": ")
			b.WriteString(v)
			b.WriteString("\r\n")
		}
	}
	b.WriteString("\r\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func isHopByHop(name string) bool {
	switch strings.ToLower(name) {
	case "connection", "keep-alive", "proxy-authenticate",
		"proxy-authorization", "te", "trailer",
		"transfer-encoding", "upgrade", "proxy-connection":
		return true
	}
	return false
}
