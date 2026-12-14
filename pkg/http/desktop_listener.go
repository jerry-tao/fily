package http

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"sync"

	"github.com/jerry-tao/fily/pkg/log"
)

// DesktopListener lets the HTTP server restart its listening socket without
// interrupting the response to the save request or active file transfers.
type DesktopListener struct {
	mu      sync.Mutex
	socket  *net.TCPListener
	closed  bool
	changed chan struct{}
	readyID string
}

func (l *DesktopListener) Changed() <-chan struct{} { return l.changed }

func (l *DesktopListener) Addr() net.Addr {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.socket.Addr()
}

func (l *DesktopListener) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	return l.socket.Close()
}

func (l *DesktopListener) Accept() (net.Conn, error) {
	for {
		l.mu.Lock()
		socket := l.socket
		l.mu.Unlock()
		conn, err := socket.Accept()
		if !errors.Is(err, net.ErrClosed) {
			return conn, err
		}
		// Closing the old socket wakes Accept. Wait for the new binding or
		// rollback to finish before deciding whether the server is stopping.
		l.mu.Lock()
		stopped := l.closed || l.socket == socket
		l.mu.Unlock()
		if stopped {
			return nil, err
		}
	}
}

// An old HTTP keep-alive connection must not retain access after switching
// from a LAN binding to a local address.
func (l *DesktopListener) checkAddress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
			dst := local.AddrPort()
			addr := l.Addr().(*net.TCPAddr).AddrPort()
			if dst.Port() != addr.Port() || dst.Addr().Is4() != addr.Addr().Is4() ||
				(!addr.Addr().IsUnspecified() && dst.Addr() != addr.Addr()) {
				w.Header().Set("Connection", "close")
				w.WriteHeader(http.StatusMisdirectedRequest)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type restartTarget struct {
	URL string `json:"url"`
	ID  string `json:"id"`
}

// A wildcard is a bind address, not a destination. Keep using the interface
// the browser reached when possible, including for remote LAN clients.
func workspaceAddress(addr netip.AddrPort, r *http.Request) netip.AddrPort {
	if !addr.Addr().IsUnspecified() {
		return addr
	}
	ip := netip.MustParseAddr("127.0.0.1")
	if addr.Addr().Is6() {
		ip = netip.IPv6Loopback()
	}
	if local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
		if host := local.AddrPort().Addr(); host.Is4() == ip.Is4() && !host.IsUnspecified() {
			ip = host
		}
	}
	return netip.AddrPortFrom(ip, addr.Port())
}

// Only this empty response may be read from the previous web origin. The ID
// distinguishes this restart from a different instance on the same port.
func (l *DesktopListener) ready(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	ready := l.readyID != "" && l.readyID == r.URL.Query().Get("id")
	l.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if !ready {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (l *DesktopListener) replace(socket *net.TCPListener) {
	l.socket = socket
	log.Info("Listening on", socket.Addr().String())
	select {
	case l.changed <- struct{}{}:
	default: // The tray always reads the latest address.
	}
}

func (l *DesktopListener) restart(r *http.Request, addr netip.AddrPort, save func() error) (*restartTarget, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, net.ErrClosed
	}
	old := l.socket.Addr().(*net.TCPAddr).AddrPort()
	// Most changes can reserve the destination while the original is still
	// serving. An overlapping bind on the same port has to release it first.
	overlap := old == addr || (old.Port() == addr.Port() && old.Addr().Is4() == addr.Addr().Is4() &&
		(old.Addr().IsUnspecified() || addr.Addr().IsUnspecified()))
	if overlap {
		l.socket.Close()
	}
	next, err := listenTCP(addr)
	if err != nil {
		err = NewHTTPError(409, 409, "无法监听该地址，请检查本机 IP 和端口是否可用")
	} else if err = save(); err != nil {
		next.Close()
	}
	if err != nil {
		if overlap {
			restored, restoreErr := listenTCP(old)
			if restoreErr != nil {
				log.Warnf("Cannot restore %s: %v", old, restoreErr)
				restored, restoreErr = listenTCP(netip.MustParseAddrPort("127.0.0.1:0"))
				if restoreErr != nil {
					return nil, restoreErr
				}
				err = NewHTTPError(500, 500, "原地址已不可用，请从托盘重新打开工作空间")
			}
			l.replace(restored)
		}
		return nil, err
	}
	if !overlap {
		l.socket.Close()
	}
	l.readyID = hex.EncodeToString(id[:])
	l.replace(next)
	return &restartTarget{URL: "http://" + workspaceAddress(addr, r).String() + "/", ID: l.readyID}, nil
}
