// Package proxy implements packjail's localhost-only HTTP/HTTPS
// forward proxy. It enforces an allowlist by SNI (for HTTPS CONNECT)
// and Host header (for plain HTTP). It does NOT terminate TLS — there
// is no MITM, no CA, no certificate trust to install.
package proxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

// Proxy is the running listener + HTTP server. Construct with New,
// then call Start; Stop tears it down.
type Proxy struct {
	filter *Filter

	mu          sync.Mutex
	listener    net.Listener
	server      *http.Server
	rejections  []Rejection
	rejectIndex map[string]int // host → index into rejections
}

// Rejection is a record of one denied request. Used to attach
// context to install failures ("the install failed shortly after a
// script tried to fetch X; X is not allowed").
type Rejection struct {
	Host   string
	Method string // empty for HTTPS CONNECT
	Reason string
	Count  int
	First  time.Time
	Last   time.Time
}

// New constructs an idle proxy bound to the given filter.
func New(filter *Filter) *Proxy {
	return &Proxy{
		filter:      filter,
		rejectIndex: map[string]int{},
	}
}

// Start binds 127.0.0.1 on a free port and begins serving. Returns
// the bound address ("127.0.0.1:NNNN"). Safe to call once per Proxy.
func (p *Proxy) Start(ctx context.Context) (string, error) {
	return p.StartTCP(ctx, "127.0.0.1:0")
}

// StartTCP binds the proxy to listenAddr and begins serving. Most callers
// should use Start; container backends on Linux may need a bridge-reachable
// host listener because host.docker.internal does not point at host loopback.
func (p *Proxy) StartTCP(ctx context.Context, listenAddr string) (string, error) {
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return "", err
	}
	p.serve(ctx, ln)
	return ln.Addr().String(), nil
}

// StartUnix binds a Unix domain socket and begins serving the same
// filtering proxy on it. Linux uses this as the host-side endpoint for
// the bwrap network-namespace relay.
func (p *Proxy) StartUnix(ctx context.Context, path string) error {
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	p.serve(ctx, ln)
	return nil
}

func (p *Proxy) serve(ctx context.Context, ln net.Listener) {
	p.mu.Lock()
	p.listener = ln
	// Use a direct HandlerFunc (not ServeMux): CONNECT requests have
	// an empty URL.Path which ServeMux doesn't match against "/", and
	// the resulting 404 confuses package managers into retry loops.
	p.server = &http.Server{
		Handler:           http.HandlerFunc(p.handle),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	p.mu.Unlock()

	go func() {
		// Serve returns ErrServerClosed on graceful shutdown.
		_ = p.server.Serve(ln)
	}()
}

// Stop drains the listener. Safe to call multiple times.
func (p *Proxy) Stop() error {
	p.mu.Lock()
	srv := p.server
	p.server = nil
	p.mu.Unlock()
	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, context.Canceled) {
		_ = srv.Close()
	}
	return nil
}

// Rejections returns a snapshot of denied requests, ordered by first
// occurrence. Caller may mutate the result freely.
func (p *Proxy) Rejections() []Rejection {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Rejection, len(p.rejections))
	copy(out, p.rejections)
	return out
}

func (p *Proxy) recordReject(host, method, reason string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	key := method + " " + host
	if i, ok := p.rejectIndex[key]; ok {
		p.rejections[i].Count++
		p.rejections[i].Last = now
		return
	}
	p.rejectIndex[key] = len(p.rejections)
	p.rejections = append(p.rejections, Rejection{
		Host:   host,
		Method: method,
		Reason: reason,
		Count:  1,
		First:  now,
		Last:   now,
	})
}

func (p *Proxy) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.handleConnect(w, r)
		return
	}
	p.handleHTTP(w, r)
}
