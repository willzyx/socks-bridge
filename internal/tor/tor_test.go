package tor

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	webtunnel = "webtunnel [2001:db8::1]:443 89ABCDEF0123456789ABCDEF0123456789ABCDEF url=https://example.com/path ver=0.0.5"
	snowflake = "snowflake 192.0.2.5:80 2B280B23E1107BB62ABFC40DDCC8824814F80A72 fingerprint=2B280B23E1107BB62ABFC40DDCC8824814F80A72 url=https://example.net/ ice=stun:stun.example.com:3478"
	obfs4     = "obfs4 203.0.113.45:4432 0123456789ABCDEF0123456789ABCDEF0123D78C cert=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA iat-mode=0"
)

func TestParseBridges(t *testing.T) {
	text := "# comment\r\n\n" + webtunnel + "\r\n" +
		strings.Replace(snowflake, " url=", "  url=", 1) + "\n" + obfs4 + "\n" + obfs4 + "\n"
	got, err := ParseBridges(text)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{webtunnel, snowflake, obfs4}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s", strings.Join(got, "\n"))
	}
}

func TestParseBridgesRejects(t *testing.T) {
	for name, text := range map[string]string{
		"empty":             "# only a comment\n",
		"unknown type":      strings.Replace(obfs4, "obfs4", "meek_lite", 1),
		"no port":           strings.Replace(obfs4, ":4432", "", 1),
		"short fingerprint": strings.Replace(obfs4, "D78C", "", 1),
		"not a parameter":   obfs4 + " garbage",
		"comment inside":    obfs4 + " a=b#c",
		"joins the lines":   obfs4 + ` a=b\`,
		"zero byte":         obfs4 + " a=b\x00c",
		"control character": obfs4 + " a=b\x1bc",
		"not ASCII":         obfs4 + " a=b\u2028c",
		"address zone":      strings.Replace(webtunnel, "::1]", "::1%x\"#\\]", 1),
		"too long":          obfs4 + " x=" + strings.Repeat("y", maxBridgeArgs),
	} {
		if got, err := ParseBridges(text); err == nil {
			t.Errorf("%s: accepted %q", name, got)
		}
	}
}

// build.sh uses this test to check the freshly downloaded list of bridges.
func TestBridgesFile(t *testing.T) {
	path := os.Getenv("BRIDGES_FILE")
	if path == "" {
		t.Skip("BRIDGES_FILE is not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	list, err := ParseBridges(string(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range Transports {
		n := 0
		for _, b := range list {
			if strings.HasPrefix(b, kind+" ") {
				n++
			}
		}
		t.Logf("%s: %d", kind, n)
		if n == 0 {
			t.Errorf("there are no %s bridges", kind)
		}
	}
}

func TestTorrc(t *testing.T) {
	c := Config{
		DataDir:  `C:\ProgramData\SocksBridge\private\tor`,
		OnionDir: `C:\ProgramData\SocksBridge\private\onion`,
		Proxy:    netip.MustParseAddrPort("127.0.0.1:49876"),
		Bridges:  []string{webtunnel, snowflake, obfs4, obfs4},
	}
	got, err := c.Torrc()
	if err != nil {
		t.Fatal(err)
	}
	control, cookie := filepath.Join(c.DataDir, "control_port"), filepath.Join(c.DataDir, "control_auth_cookie")
	want := `# This file is created anew on every start of the service.
SocksPort 0
ClientOnly 1
AvoidDiskWrites 1
DataDirectory C:\ProgramData\SocksBridge\private\tor
ControlPort auto
ControlPortWriteToFile ` + control + `
CookieAuthentication 1
CookieAuthFile ` + cookie + `
Log notice stdout
HiddenServiceDir C:\ProgramData\SocksBridge\private\onion
HiddenServicePort 1080 127.0.0.1:49876
UseBridges 1
ClientTransportPlugin webtunnel,snowflake,obfs4 exec lyrebird.exe
Bridge ` + webtunnel + `
Bridge ` + snowflake + `
Bridge ` + obfs4 + `
Bridge ` + obfs4 + `
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTorrcRejects(t *testing.T) {
	good := Config{DataDir: "/d", OnionDir: "/o", Proxy: netip.MustParseAddrPort("127.0.0.1:1"), Bridges: []string{obfs4}}
	if _, err := good.Torrc(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Config){
		"proxy open to the outside": func(c *Config) { c.Proxy = netip.MustParseAddrPort("0.0.0.0:1") },
		"proxy not set":             func(c *Config) { c.Proxy = netip.AddrPort{} },
		"no bridges":                func(c *Config) { c.Bridges = nil },
		"line break in the path":    func(c *Config) { c.DataDir = "/d\nSocksPort 9050" },
	} {
		c := good
		change(&c)
		if _, err := c.Torrc(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAlive(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	all := []string{webtunnel, snowflake, obfs4}
	tr := NewTracker(DefaultTiming)
	tr.Reset(now)
	tr.BridgeKnown("2B280B23E1107BB62ABFC40DDCC8824814F80A72") // from the cache
	if got := tr.Alive(all, now.Add(time.Hour)); got != nil {
		t.Errorf("no bridge has connected yet, but the extra ones are already removed: %q", got)
	}
	tr.Seen(Report{Progress: 15}, now)
	if got := tr.Missing(all); len(got) != 2 || got[0] != fingerprint(webtunnel) || got[1] != fingerprint(obfs4) {
		t.Errorf("missing %q", got)
	}
	if got := tr.Alive(all, now.Add(time.Minute)); len(got) != 1 || got[0] != snowflake {
		t.Errorf("got %q, want only snowflake", got)
	}
	if got := tr.Alive(all, now.Add(30*time.Second)); got != nil {
		t.Errorf("the other bridges were given no time: %q", got)
	}
	if got := tr.Alive([]string{snowflake}, now.Add(time.Minute)); got != nil {
		t.Errorf("all responded, no restart needed: %q", got)
	}
	tr.Published(now)
	if got := tr.Alive(all, now.Add(time.Minute)); got != nil {
		t.Errorf("the address is already published, no restart needed: %q", got)
	}
}

func TestLine(t *testing.T) {
	tr := NewTracker(DefaultTiming)
	tr.Reset(time.Now())
	line := func(s string, keep bool, warning string) {
		t.Helper()
		if got := tr.Line(s); got != keep {
			t.Errorf("%q: keep=%v, want %v", s, got, keep)
		}
		if got := tr.State(time.Now()); got.Warning != warning || got.Phase != Connecting || got.Progress != 0 {
			t.Errorf("%q: %+v, want warning %q", s, got, warning)
		}
	}
	line(`Dec 30 12:00:00.000 [warn] Path for GeoIPv6File (<default>) is relative and will resolve to C:\<default>.`, true, "")
	line("Dec 30 12:00:00.000 [notice] Ignoring directory request, since no bridge nodes are available yet.", true, "")
	line("Dec 30 12:00:00.500 [notice] Ignoring directory request, since no bridge nodes are available yet.", false, "")
	line("Dec 30 12:00:02.000 [warn] Problem bootstrapping. Stuck at 45%", true, "Problem bootstrapping. Stuck at 45%")
	line("Dec 30 12:00:03.000 [notice] Bootstrapped 100% (done): Done", true, "Problem bootstrapping. Stuck at 45%")
	line("a line not from Tor", true, "Problem bootstrapping. Stuck at 45%")
	line("Dec 30 12:00:04.000 [err] Reading config failed", true, "Reading config failed")
}

func TestDoubtful(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	tr := NewTracker(DefaultTiming)
	tr.Reset(now)
	expect := func(step string, after time.Duration, r Report, want bool) {
		t.Helper()
		now = now.Add(after)
		tr.Seen(r, now)
		if got := tr.Doubtful(now); got != want {
			t.Errorf("%s: %v, want %v", step, got, want)
		}
	}
	expect("no circuits", time.Hour, Report{Progress: 45}, false)
	expect("data has arrived", time.Second, Report{100, true, true, 600}, false)
	expect("a short silence", 29*time.Second, Report{100, true, true, 600}, false)
	expect("silence", time.Second, Report{100, true, true, 614}, true)
	expect("already being checked", 2*time.Second, Report{100, true, true, 628}, false)
	expect("no reply to the check", 28*time.Second, Report{100, true, true, 642}, true)
	expect("the bridge has replied", time.Second, Report{100, true, true, 1200}, false)
	expect("the circuits are closed", time.Hour, Report{100, false, true, 1200}, false)
}

func TestTracker(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	tr := NewTracker(DefaultTiming)
	tr.Reset(now)

	expect := func(step string, phase Phase, stuck bool) {
		t.Helper()
		if s := tr.State(now); s.Phase != phase {
			t.Errorf("%s: got %s, want %s", step, s.Phase, phase)
		}
		if got := tr.Stuck(now); got != stuck {
			t.Errorf("%s: stuck=%v, want %v", step, got, stuck)
		}
	}
	// pass lets the time go while Tor replies the same thing every 30 seconds.
	received, silent, live := int64(0), false, true
	pass := func(d time.Duration, progress int, circuit bool) {
		for end := now.Add(d); now.Before(end); {
			now = now.Add(min(30*time.Second, end.Sub(now)))
			if received += 14; !silent { // lyrebird refuses to connect to dead bridges even without a network
				received += 536
			}
			tr.Seen(Report{Progress: progress, Circuit: circuit, Live: live, Received: received}, now)
		}
	}

	expect("start", Connecting, false)
	pass(30*time.Minute, 0, false)
	expect("30 minutes without progress", Connecting, false)
	pass(time.Second, 45, false)
	expect("progress", Connecting, false)
	pass(30*time.Minute, 45, false)
	expect("30 minutes after the progress", Connecting, false)
	pass(time.Second, 45, false)
	expect("stuck", Connecting, true)

	pass(time.Second, 100, false)
	expect("connected", Publishing, false)
	pass(30*time.Minute, 100, true)
	expect("circuits, but no publication", Publishing, false)
	pass(time.Second, 100, true)
	expect("no publication for too long", Publishing, true)

	tr.Published(now)
	expect("published", Ready, false)
	pass(2*time.Hour, 100, true)
	expect("after 2 hours", Ready, false)

	pass(time.Minute, 100, false)
	expect("no circuits for a minute", Ready, false)
	pass(time.Second, 100, false)
	expect("the connection is lost", Lost, false)
	pass(time.Second, 100, true)
	expect("the connection is back without a new publication", Ready, false)

	tr.Published(now)
	pass(5*time.Minute, 100, false)
	expect("Tor may still recover by itself", Lost, false)
	pass(time.Second, 100, false)
	expect("Tor did not recover", Lost, true)

	// Tor considers the circuits ready, but nothing arrives from the bridge.
	tr.Published(now)
	pass(time.Second, 100, true)
	silent = true
	pass(2*time.Minute, 100, true)
	expect("nothing arrives for 2 minutes", Ready, false)
	pass(time.Second, 100, true)
	expect("silence for more than 2 minutes", Lost, false)
	pass(3*time.Minute+59*time.Second, 100, true)
	expect("long silence with circuits", Lost, false)
	pass(time.Second, 100, true)
	expect("very long silence with circuits", Lost, true)
	silent = false
	pass(time.Second, 100, true)
	expect("the bridge is back", Ready, false)

	live = false
	pass(time.Minute, 100, true)
	expect("Tor sees no network", Ready, false)
	pass(time.Second, 100, true)
	expect("Tor has seen no network for more than a minute", Lost, false)
	live = true

	// Tor replies nothing at all: the same as no circuits.
	tr.Published(now)
	now = now.Add(61 * time.Second)
	expect("silence", Lost, false)
	now = now.Add(4 * time.Minute)
	expect("long silence", Lost, true)

	tr.Published(now)
	pass(DefaultTiming.PublishExpires, 100, true)
	expect("circuits, but the publication is old", Publishing, false)
	pass(5*time.Minute, 100, true)
	expect("circuits, but the publication is very old", Publishing, true)

	tr.Reset(now)
	expect("restart", Connecting, false)
	if p := tr.State(now).Progress; p != 0 {
		t.Errorf("progress after the restart %d%%", p)
	}
}

// The delays are taken from Timing: with short ones the same happens faster.
func TestTrackerTiming(t *testing.T) {
	timing := DefaultTiming
	timing.LostAfter, timing.SilentAfter, timing.RecoverAfter = 2*time.Second, 2*time.Second, 10*time.Second
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	tr := NewTracker(timing)
	tr.Reset(now)
	tr.Seen(Report{Progress: 100, Circuit: true, Live: true, Received: 600}, now)
	tr.Published(now)
	if s := tr.State(now.Add(2 * time.Second)); s.Phase != Ready {
		t.Errorf("after 2 seconds %s", s.Phase)
	}
	if s := tr.State(now.Add(3 * time.Second)); s.Phase != Lost {
		t.Errorf("after 3 seconds %s", s.Phase)
	}
	if tr.Stuck(now.Add(10*time.Second)) || !tr.Stuck(now.Add(11*time.Second)) {
		t.Error("Tor must be restarted after 10 seconds")
	}
}
