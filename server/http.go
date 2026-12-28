package server

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// hostCheck refuses requests whose Host header is not a loopback name (or
// one of AllowedHosts). A page on another site cannot reach the API
// through DNS rebinding, since its requests carry that site's host name.
func (s *Server) hostCheck(next http.Handler) http.Handler {
	if s.cfg.AnyHost {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostAllowed(r.Host) {
			http.Error(w, "trade_harness: host not allowed (open the UI at http://127.0.0.1:<port>/)", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) hostAllowed(hostport string) bool {
	h := hostport
	if hh, _, err := net.SplitHostPort(hostport); err == nil {
		h = hh
	}
	h = strings.Trim(strings.ToLower(h), "[]")
	for _, a := range s.cfg.AllowedHosts {
		if strings.EqualFold(a, h) {
			return true
		}
	}
	if len(s.cfg.AllowedHosts) > 0 {
		return false
	}
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// webHandler serves the web app. A path with no file behind it and no
// extension gets index.html, so the app's own routes survive a reload.
func webHandler(files fs.FS) http.Handler {
	fsrv := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if p != "" {
			if _, err := fs.Stat(files, p); err != nil && path.Ext(p) == "" {
				r = r.Clone(r.Context())
				r.URL.Path = "/"
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fsrv.ServeHTTP(w, r)
	})
}

// ErrRemote: a non-loopback address was given without allowRemote.
var ErrRemote = errors.New("server: refusing a non-loopback address (the API can trip the kill switch and shows account data); pass --allow-remote to bind it anyway")

// Listen opens a TCP listener on addr ("127.0.0.1:7496"). A host that is
// not a loopback address (an empty host means every interface) is refused
// with ErrRemote unless allowRemote is set; "localhost" binds 127.0.0.1.
//
// When the port is taken, the next tries ports after it are tried in turn
// (port 0 picks any free port). remote reports whether the bound address
// is reachable from other machines.
func Listen(addr string, allowRemote bool, tries int) (ln net.Listener, remote bool, err error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, false, fmt.Errorf("server: address %q: %w (use host:port, e.g. 127.0.0.1:7496)", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return nil, false, fmt.Errorf("server: port %q", portStr)
	}
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	loopback := ip != nil && ip.IsLoopback()
	if !loopback && !allowRemote {
		return nil, false, fmt.Errorf("%w: %q", ErrRemote, addr)
	}
	if port == 0 {
		tries = 0
	}
	var first error
	for i := 0; i <= tries && port+i <= 65535; i++ {
		ln, err = net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port+i)))
		if err == nil {
			return ln, !loopback, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, false, fmt.Errorf("server: no free port from %d to %d: %w", port, port+tries, first)
}
