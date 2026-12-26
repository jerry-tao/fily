package http

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
)

// ListenDesktop keeps the initial port across launches, including upgrades from
// a desktop version without a saved address. The setup page stays local.
func (s *Service) ListenDesktop(auth *Auth, needsSetup bool) (*DesktopListener, string, error) {
	return s.listen(auth, "", needsSetup, true)
}

// Listen binds the HTTP listener for standalone servers, reusing any address
// saved via settings and falling back to defaultAddr.
func (s *Service) Listen(auth *Auth, defaultAddr string) (*DesktopListener, string, error) {
	return s.listen(auth, defaultAddr, false, false)
}

func (s *Service) listen(auth *Auth, defaultAddr string, needsSetup, desktop bool) (*DesktopListener, string, error) {
	var (
		listener    *net.TCPListener
		unavailable string
		err         error
	)
	if desktop {
		listener, unavailable, err = listenDesktop(auth.accounts, needsSetup)
	} else {
		listener, unavailable, err = listenStandalone(auth.accounts, defaultAddr)
	}
	if err != nil {
		return nil, "", err
	}
	auth.desktop = &DesktopListener{socket: listener, changed: make(chan struct{}, 1)}
	s.router.Use(auth.desktop.checkAddress)
	s.router.HandleFunc("/api/system/listen/ready", auth.desktop.ready).Methods(http.MethodGet)
	s.router.Handle("/api/system/listen", auth.protect(http.HandlerFunc(auth.desktopSettings), true)).
		Methods(http.MethodGet, http.MethodPut)
	return auth.desktop, unavailable, nil
}

func listenStandalone(accounts *db.AccountStore, defaultAddr string) (*net.TCPListener, string, error) {
	saved, err := accounts.DesktopAddress()
	if err != nil {
		return nil, "", err
	}
	if saved.IsValid() {
		listener, err := listenTCP(saved)
		if err == nil {
			return listener, "", nil
		}
		log.Warnf("Cannot listen on %s, falling back to %s: %v", saved, defaultAddr, err)
		listener, err = listenAddr(defaultAddr)
		if err != nil {
			return nil, "", err
		}
		return listener, saved.String(), nil
	}
	listener, err := listenAddr(defaultAddr)
	if err != nil {
		return nil, "", err
	}
	if err := accounts.SaveDesktopAddress(listener.Addr().(*net.TCPAddr).AddrPort()); err != nil {
		listener.Close()
		return nil, "", err
	}
	return listener, "", nil
}

func listenAddr(addr string) (*net.TCPListener, error) {
	if parsed, err := netip.ParseAddrPort(addr); err == nil {
		return listenTCP(parsed)
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	tcp, ok := l.(*net.TCPListener)
	if !ok {
		l.Close()
		return nil, errors.New("listener is not TCP")
	}
	return tcp, nil
}

func listenDesktop(accounts *db.AccountStore, needsSetup bool) (*net.TCPListener, string, error) {
	saved, err := accounts.DesktopAddress()
	if err != nil {
		return nil, "", err
	}
	local := netip.MustParseAddrPort("127.0.0.1:0")
	if saved.IsValid() && (!needsSetup || saved.Addr() == local.Addr()) {
		listener, err := listenTCP(saved)
		if err == nil {
			return listener, "", nil
		}
		// Keep the user's choice. They can free the port or edit the address
		// through a temporary, loopback-only workspace.
		log.Warnf("Cannot listen on %s, starting locally: %v", saved, err)
		listener, err = listenTCP(local)
		return listener, saved.String(), err
	}
	listener, err := listenTCP(local)
	if err != nil {
		return nil, "", err
	}
	if err := accounts.SaveDesktopAddress(listener.Addr().(*net.TCPAddr).AddrPort()); err != nil {
		listener.Close()
		return nil, "", err
	}
	return listener, "", nil
}

// Keep wildcard binds on the selected address family.
func listenTCP(addr netip.AddrPort) (*net.TCPListener, error) {
	network := "tcp4"
	if addr.Addr().Is6() {
		network = "tcp6"
	}
	return net.ListenTCP(network, net.TCPAddrFromAddrPort(addr))
}

type listenAddress struct {
	IP   string `json:"ip"`
	Port int    `json:"port"`
}

func newListenAddress(addr netip.AddrPort) *listenAddress {
	return &listenAddress{IP: addr.Addr().String(), Port: int(addr.Port())}
}

func (input listenAddress) parse() (netip.AddrPort, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(input.IP))
	ip = ip.Unmap()
	if err != nil || ip.Zone() != "" || ip.IsMulticast() || ip == netip.MustParseAddr("255.255.255.255") {
		return netip.AddrPort{}, NewHTTPError(400, 400, "请输入有效的监听 IP 地址")
	}
	if input.Port < 1 || input.Port > 65535 {
		return netip.AddrPort{}, NewHTTPError(400, 400, "端口须为 1 至 65535 之间的整数")
	}
	return netip.AddrPortFrom(ip, uint16(input.Port)), nil
}

func (a *Auth) desktopSettings(w http.ResponseWriter, r *http.Request) {
	var saved netip.AddrPort
	var restart *restartTarget
	var err error
	if r.Method == http.MethodPut {
		var input listenAddress
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input); err != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		saved, err = input.parse()
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		restart, err = a.desktop.restart(r, saved, func() error {
			return a.accounts.SaveDesktopAddress(saved)
		})
	} else {
		saved, err = a.accounts.DesktopAddress()
	}
	if err != nil {
		var inputErr *Error
		if errors.As(err, &inputErr) {
			ErrorResponse(inputErr, w)
			return
		}
		log.Error("desktop listener: ", err)
		ErrorResponse(NewHTTPError(500, 500, "无法读写监听设置"), w)
		return
	}
	if restart != nil {
		w.Header().Set("Connection", "close")
	}
	JSONResponse(struct {
		Current *listenAddress `json:"current"`
		Saved   *listenAddress `json:"saved"`
		Restart *restartTarget `json:"restart,omitempty"`
	}{newListenAddress(a.desktop.Addr().(*net.TCPAddr).AddrPort()), newListenAddress(saved), restart}, w)
}
