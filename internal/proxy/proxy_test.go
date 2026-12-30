package proxy

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestAllowed(t *testing.T) {
	home := parsePrefixes("2a00:1450:1:2::/64", "203.0.113.7/32")
	for addr, want := range map[string]bool{
		"8.8.8.8":              true,
		"100.63.255.255":       true,
		"100.128.0.1":          true,
		"172.32.0.1":           true,
		"2a00:1450:1:3::1":     true,
		"2606:4700:4700::1111": true,
		"::ffff:8.8.8.8":       true,

		"0.0.0.0":                false,
		"10.1.2.3":               false,
		"100.64.0.1":             false,
		"127.0.0.1":              false,
		"127.8.8.8":              false,
		"169.254.169.254":        false,
		"172.16.0.1":             false,
		"172.31.255.255":         false,
		"192.168.0.1":            false,
		"192.168.255.254":        false,
		"224.0.0.251":            false,
		"255.255.255.255":        false,
		"::":                     false,
		"::1":                    false,
		"::127.0.0.1":            false,
		"::ffff:127.0.0.1":       false,
		"::ffff:192.168.1.1":     false,
		"64:ff9b::c0a8:101":      false,
		"2001:0:1:2::1":          false,
		"2002:c0a8:101::1":       false,
		"fd00::1":                false,
		"fe80::1":                false,
		"fe80::1%eth0":           false,
		"ff02::1":                false,
		"2a00:1450:1:2:aaaa::77": false, // home network neighbor with an ordinary IPv6 address
		"203.0.113.7":            false, // the computer's own external address
	} {
		if got := allowed(netip.MustParseAddr(addr), home); got != want {
			t.Errorf("%s: got %v, want %v", addr, got, want)
		}
	}
	if allowed(netip.Addr{}, nil) {
		t.Error("empty address allowed")
	}
}

func TestLocalNetworksIncludesLoopback(t *testing.T) {
	list, err := localNetworks()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Contains(netip.MustParseAddr("127.0.0.1")) {
			return
		}
	}
	t.Fatalf("127.0.0.1 not found in %v", list)
}

// A name that points to a closed address is rejected just like the address itself.
func TestDialChecksResolvedName(t *testing.T) {
	ln := listen(t)
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	for _, host := range []string{"127.0.0.1", "localhost", "::1", "0.0.0.0"} {
		conn, err := dial(context.Background(), "tcp", net.JoinHostPort(host, port), localNetworks)
		if err == nil {
			conn.Close()
			t.Errorf("%s: connected", host)
		} else if !strings.Contains(err.Error(), "blocked") {
			t.Errorf("%s: refused for a reason other than the address check: %v", host, err)
		}
	}
}

func TestServerRefusesClosedTargets(t *testing.T) {
	victim := listen(t)
	proxy := listen(t)
	go Serve(proxy, &Traffic{})
	port := uint16(victim.Addr().(*net.TCPAddr).Port)

	for name, dest := range map[string][]byte{
		"127.0.0.1": {1, 127, 0, 0, 1},
		"localhost": append([]byte{3, 9}, "localhost"...),
		"::1":       append([]byte{4}, net.IPv6loopback...),
	} {
		if code := request(t, proxy.Addr().String(), 1, dest, port); code == 0 {
			t.Errorf("%s: the proxy connected", name)
		}
	}
}

// A name with a zero byte used to crash net.Dial on Windows (GO-2026-4971), and the whole service with it.
func TestServerSurvivesBadNames(t *testing.T) {
	proxy := listen(t)
	go Serve(proxy, &Traffic{})
	for _, name := range []string{"a\x00b", "", " ", "%", "[", strings.Repeat("a", 255)} {
		dest := append([]byte{3, byte(len(name))}, name...)
		if code := request(t, proxy.Addr().String(), 1, dest, 80); code == 0 {
			t.Errorf("%q: the proxy connected", name)
		}
	}
}

func TestServerAllowsOnlyConnect(t *testing.T) {
	proxy := listen(t)
	go Serve(proxy, &Traffic{})
	const refusedByRules = 2
	for name, cmd := range map[string]byte{"BIND": 2, "UDP ASSOCIATE": 3} {
		if code := request(t, proxy.Addr().String(), cmd, []byte{1, 8, 8, 8, 8}, 53); code != refusedByRules {
			t.Errorf("%s: reply %d, want %d", name, code, refusedByRules)
		}
	}
}

// Full data transfer the way the library does it: io.Copy in both directions.
// The address check is bypassed by supplying a ready connection to an echo server.
func TestTarget(t *testing.T) {
	echo := listen(t)
	go func() {
		c, err := echo.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		io.Copy(c, c)
	}()
	conn, err := net.Dial("tcp", echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	var traffic Traffic
	tgt := newTarget(conn.(*net.TCPConn), &traffic)
	if n := traffic.Open(); n != 1 {
		t.Errorf("%d open connections, want 1", n)
	}

	client, server := tcpPair(t)
	want := bytes.Repeat([]byte("socks bridge traffic sample"), 10000)
	go func() {
		client.Write(want)
		client.CloseWrite()
	}()
	go func() {
		io.Copy(tgt, server)
		tgt.CloseWrite()
	}()
	go func() {
		io.Copy(server, tgt)
		server.CloseWrite()
	}()
	got, err := io.ReadAll(client)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got back %d bytes out of %d", len(got), len(want))
	}
	if n := traffic.Bytes(); n != int64(2*len(want)) {
		t.Errorf("counted %d bytes, want %d", n, 2*len(want))
	}
	tgt.Close()
	tgt.Close()
	if n := traffic.Open(); n != 0 {
		t.Errorf("%d open connections after closing", n)
	}
}

func tcpPair(t *testing.T) (client, server *net.TCPConn) {
	t.Helper()
	ln := listen(t)
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	s, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(); s.Close() })
	return c.(*net.TCPConn), s.(*net.TCPConn)
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

// request sends one SOCKS5 command and returns the reply code.
func request(t *testing.T, proxy string, cmd byte, dest []byte, port uint16) byte {
	t.Helper()
	c, err := net.Dial("tcp", proxy)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	msg := append([]byte{5, 1, 0, 5, cmd, 0}, dest...)
	msg = binary.BigEndian.AppendUint16(msg, port)
	if _, err := c.Write(msg); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 4) // 2 bytes of method selection, then version and reply code
	if _, err := io.ReadFull(c, reply); err != nil {
		t.Fatal(err)
	}
	return reply[3]
}
