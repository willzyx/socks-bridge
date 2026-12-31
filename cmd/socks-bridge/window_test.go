//go:build windows

package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"socks-bridge/internal/status"
	"socks-bridge/internal/tor"
)

// TestShowWindow opens a real window with made-up data: no service, Tor or network needed.
// To build and run on Windows:
//
//	GOOS=windows GOARCH=amd64 go test -c -o window.exe ./cmd/socks-bridge
//	set SHOW_WINDOW=ready
//	window.exe -test.run ShowWindow
//
// States: installed, connecting, publishing, ready, lost, failed, warning. If several are listed,
// separated by commas, the window switches between them every three seconds.
func TestShowWindow(t *testing.T) {
	list := os.Getenv("SHOW_WINDOW")
	if list == "" {
		t.Skip("SHOW_WINDOW is not set")
	}
	states := map[string]status.Status{
		"installed":  {Phase: tor.Connecting, Progress: 45},
		"connecting": {Phase: tor.Connecting, Progress: 45},
		"publishing": {Phase: tor.Publishing, Progress: 100},
		"ready":      {Phase: tor.Ready, Progress: 100, Open: 3, Bytes: 13 << 20},
		"lost":       {Phase: tor.Lost, Progress: 100},
		"failed":     {},
		"warning": {Phase: tor.Connecting, Progress: 10, Warning: "Proxy Client: unable to connect OR connection " +
			"(handshaking (proxy)) with 192.0.2.10:443 ID=<none> RSA_ID=0123456789ABCDEF0123456789ABCDEF01234567 (\"general SOCKS server failure\")"},
	}
	names := strings.Split(list, ",")
	for _, name := range names {
		if _, ok := states[name]; !ok {
			t.Fatalf("no such state %q", name)
		}
	}
	started, copied := time.Now(), false
	err := showWindow(func() content {
		name := names[int(time.Since(started)/(3*time.Second))%len(names)]
		s := states[name]
		s.Version, s.Updated = "26.12.44148", time.Now()
		v := s.View(time.Now())
		if name == "failed" {
			v = v.Broken("Программа остановлена. Перезагрузите компьютер, и она запустится сама.")
		}
		return content{
			View:    v,
			Address: "abcdefghijklmnopqrstuvwxyz234567abcdefghijklmnopqrstuvwx.onion",
			Copied:  copied || name == "installed",
		}
	}, func() bool { copied = true; return true })
	if err != nil {
		t.Fatal(err)
	}
}
