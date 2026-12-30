// Package proxy makes connections to the internet on behalf of this computer.
// It accepts only TCP and allows access neither to the computer itself nor to the home network.
package proxy

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/things-go/go-socks5"
)

const (
	dialTimeout = 20 * time.Second
	// How long to wait for the site after the client has finished sending.
	halfClosedTimeout = 5 * time.Minute
)

// Traffic counts open connections to sites and bytes passed in both directions.
type Traffic struct{ open, bytes atomic.Int64 }

func (t *Traffic) Open() int64  { return t.open.Load() }
func (t *Traffic) Bytes() int64 { return t.bytes.Load() }

// Serve serves SOCKS5 on ln until it is closed.
func Serve(ln net.Listener, traffic *Traffic) error {
	return newServer(localNetworks, traffic).Serve(ln)
}

func newServer(local func() ([]netip.Prefix, error), traffic *Traffic) *socks5.Server {
	return socks5.NewServer(
		socks5.WithRule(&socks5.PermitCommand{EnableConnect: true}),
		socks5.WithResolver(lateResolver{}),
		socks5.WithDial(func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := dial(ctx, network, address, local)
			if err != nil {
				return nil, err
			}
			return newTarget(conn, traffic), nil
		}),
	)
}

// lateResolver leaves the name as is: net.Dialer will resolve it. This way the address is checked
// right before connecting and cannot be swapped between the check and the connection.
type lateResolver struct{}

func (lateResolver) Resolve(ctx context.Context, _ string) (context.Context, net.IP, error) {
	return ctx, nil, nil
}

func dial(ctx context.Context, network, address string, local func() ([]netip.Prefix, error)) (tcpConn, error) {
	networks, err := local()
	if err != nil {
		return nil, fmt.Errorf("list of home networks: %w", err)
	}
	d := net.Dialer{
		Timeout: dialTimeout,
		// Called for every address net.Dialer is about to connect to.
		Control: func(_, address string, _ syscall.RawConn) error {
			target, err := netip.ParseAddrPort(address)
			if err != nil {
				return fmt.Errorf("address %q: %w", address, err)
			}
			if !allowed(target.Addr(), networks) {
				return fmt.Errorf("address %s is blocked", target.Addr())
			}
			return nil
		},
	}
	conn, err := d.DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	tcp, ok := conn.(tcpConn)
	if !ok {
		conn.Close()
		return nil, fmt.Errorf("unexpected connection type %T", conn)
	}
	return tcp, nil
}

// tcpConn is the part of net.TCPConn we need. ReadFrom and WriteTo are left out on purpose:
// data would bypass the counter through them.
type tcpConn interface {
	net.Conn
	CloseWrite() error
}

// target is a connection to a site.
type target struct {
	tcpConn
	traffic *Traffic
	closed  sync.Once
}

func newTarget(conn tcpConn, traffic *Traffic) *target {
	traffic.open.Add(1)
	return &target{tcpConn: conn, traffic: traffic}
}

func (t *target) Read(b []byte) (int, error) {
	n, err := t.tcpConn.Read(b)
	t.traffic.bytes.Add(int64(n))
	return n, err
}

func (t *target) Write(b []byte) (int, error) {
	n, err := t.tcpConn.Write(b)
	t.traffic.bytes.Add(int64(n))
	return n, err
}

// CloseWrite keeps the connection from hanging forever if the client is gone and the site is silent.
func (t *target) CloseWrite() error {
	t.SetReadDeadline(time.Now().Add(halfClosedTimeout))
	return t.tcpConn.CloseWrite()
}

func (t *target) Close() error {
	t.closed.Do(func() { t.traffic.open.Add(-1) })
	return t.tcpConn.Close()
}

// Everything outside the ordinary internet. Ranges that can hide a local IPv4 address
// (NAT64, 6to4, Teredo) are closed too.
var closed = parsePrefixes(
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.168.0.0/16",
	"198.18.0.0/15",
	"224.0.0.0/4",
	"240.0.0.0/4",
	"::/96",
	"64:ff9b::/96",
	"64:ff9b:1::/48",
	"2001::/32",
	"2002::/16",
	"fc00::/7",
	"fe80::/10",
	"fec0::/10",
	"ff00::/8",
)

func parsePrefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func allowed(addr netip.Addr, local []netip.Prefix) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() {
		return false
	}
	for _, list := range [][]netip.Prefix{closed, local} {
		for _, p := range list {
			if p.Contains(addr) {
				return false
			}
		}
	}
	return true
}

// localNetworks returns the networks this computer is in. They matter mostly for IPv6:
// home devices have ordinary internet addresses there and cannot be told apart by range.
func localNetworks() ([]netip.Prefix, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(ipnet.IP)
		if !ok {
			continue
		}
		ip = ip.Unmap()
		bits, _ := ipnet.Mask.Size()
		// A VPN sometimes assigns itself a mask covering half the internet: then only the address itself is closed.
		if (ip.Is4() && bits < 8) || (ip.Is6() && bits < 32) {
			bits = ip.BitLen()
		}
		if p, err := ip.Prefix(bits); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}
