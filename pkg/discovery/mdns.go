package discovery

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/grandcat/zeroconf"
	"github.com/jerry-tao/fily/pkg"
)

const (
	// ServiceType is the DNS-SD service type advertised on the local network.
	ServiceType = "_fily._tcp"
	// Domain is the mDNS local domain.
	Domain = "local."
)

// Announcer publishes the running Fily HTTP service over mDNS/DNS-SD.
type Announcer struct {
	mu       sync.Mutex
	server   *zeroconf.Server
	instance string
	port     int
}

// Start begins advertising the Fily HTTP service for the given TCP listen address.
// If addr is bound to a loopback address (e.g. 127.0.0.1:8000), mDNS is skipped
// and (nil, nil) is returned.
func Start(addr string) (*Announcer, error) {
	host, port, ok, err := parseListenAddr(addr)
	if err != nil || !ok {
		return nil, err
	}

	instance, shortHost := buildInstanceName()
	txt := []string{
		"version=" + pkg.Version,
		"scheme=http",
	}
	if shortHost != "" {
		txt = append(txt, "host="+shortHost)
	}

	var server *zeroconf.Server
	if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() {
		ifaces := interfacesForIP(ip)
		server, err = zeroconf.RegisterProxy(
			instance,
			ServiceType,
			Domain,
			port,
			shortHostOrDefault(shortHost),
			[]string{ip.String()},
			txt,
			ifaces,
		)
	} else {
		server, err = zeroconf.Register(
			instance,
			ServiceType,
			Domain,
			port,
			txt,
			nil,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("register mDNS service: %w", err)
	}

	return &Announcer{
		server:   server,
		instance: instance,
		port:     port,
	}, nil
}

// Instance returns the advertised mDNS instance name.
func (a *Announcer) Instance() string {
	if a == nil {
		return ""
	}
	return a.instance
}

// Port returns the advertised TCP port.
func (a *Announcer) Port() int {
	if a == nil {
		return 0
	}
	return a.port
}

// Stop unregisters the mDNS service. It is safe to call multiple times or on a nil receiver.
func (a *Announcer) Stop() {
	if a == nil {
		return
	}
	a.mu.Lock()
	srv := a.server
	a.server = nil
	a.mu.Unlock()
	if srv != nil {
		srv.Shutdown()
	}
}

// parseListenAddr extracts host and port and reports whether the address is LAN-reachable.
func parseListenAddr(addr string) (host string, port int, announce bool, err error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", 0, false, nil
	}
	h, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, false, fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p <= 0 || p > 65535 {
		return "", 0, false, fmt.Errorf("invalid listen port %q", portStr)
	}

	h = strings.TrimSpace(h)
	if strings.EqualFold(h, "localhost") {
		return h, p, false, nil
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return h, p, false, nil
	}
	return h, p, true, nil
}

func buildInstanceName() (instance string, shortHost string) {
	hostname, err := os.Hostname()
	if err != nil {
		return "Fily", ""
	}
	hostname = strings.TrimSpace(hostname)
	hostname = strings.TrimSuffix(hostname, ".local")
	if hostname == "" {
		return "Fily", ""
	}
	return fmt.Sprintf("Fily (%s)", hostname), hostname
}

func shortHostOrDefault(shortHost string) string {
	if shortHost != "" {
		return shortHost
	}
	return "fily"
}

func interfacesForIP(target net.IP) []net.Interface {
	all, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var matched []net.Interface
	for _, iface := range all {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagMulticast == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip != nil && ip.Equal(target) {
				matched = append(matched, iface)
				break
			}
		}
	}
	return matched
}
