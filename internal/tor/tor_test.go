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
Log [rend]info notice stdout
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
	var tr Tracker
	for _, source := range []string{"fresh", "cached"} {
		tr.Reset(now)
		tr.Line("Dec 30 12:00:01.000 [notice] new bridge descriptor 'flakey12' ("+source+"): $2B280B23E1107BB62ABFC40DDCC8824814F80A72~flakey12 [1zOHpg] at 192.0.2.5", now)
		if got := tr.Alive(all, now.Add(time.Hour)); got != nil {
			t.Errorf("%s: no bridge has connected yet, but the extra ones are already removed: %q", source, got)
		}
		tr.Line("Dec 30 12:00:01.000 [notice] Bootstrapped 15% (handshake_done): Handshake with a relay done", now)
		if got := tr.Alive(all, now.Add(time.Minute)); len(got) != 1 || got[0] != snowflake {
			t.Errorf("%s: got %q, want only snowflake", source, got)
		}
	}
	if got := tr.Alive(all, now.Add(30*time.Second)); got != nil {
		t.Errorf("the other bridges were given no time: %q", got)
	}
	if got := tr.Alive([]string{snowflake}, now.Add(time.Minute)); got != nil {
		t.Errorf("all responded, no restart needed: %q", got)
	}
	tr.Line("Dec 30 12:00:30.000 [info] x(): "+uploaded, now)
	if got := tr.Alive(all, now.Add(time.Minute)); got != nil {
		t.Errorf("the address is already published, no restart needed: %q", got)
	}
}

func TestTracker(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	var tr Tracker
	tr.Reset(now)

	expect := func(step string, phase Phase, progress int) {
		t.Helper()
		if s := tr.State(now); s.Phase != phase || s.Progress != progress {
			t.Errorf("%s: got %s %d%%, want %s %d%%", step, s.Phase, s.Progress, phase, progress)
		}
	}
	line := func(s string, keep bool) {
		t.Helper()
		if got := tr.Line(s, now); got != keep {
			t.Errorf("%q: keep=%v, want %v", s, got, keep)
		}
	}

	expect("start", Connecting, 0)
	line(`Dec 30 12:00:00.000 [warn] Your log may contain sensitive information - you're logging more than "notice".`, true)
	line(`Dec 30 12:00:00.000 [warn] Path for GeoIPv6File (<default>) is relative and will resolve to C:\<default>.`, true)
	if got := tr.State(now).Warning; got != "" {
		t.Errorf("harmless message shown as a warning: %q", got)
	}
	line("Dec 30 12:00:00.000 [notice] Ignoring directory request, since no bridge nodes are available yet.", true)
	line("Dec 30 12:00:00.500 [notice] Ignoring directory request, since no bridge nodes are available yet.", false)
	line("Dec 30 12:00:01.000 [notice] Bootstrapped 45% (requesting_descriptors): Asking for relay descriptors", true)
	expect("connecting", Connecting, 45)
	line("Dec 30 12:00:02.000 [warn] Problem bootstrapping. Stuck at 45%", true)
	if got := tr.State(now).Warning; got != "Problem bootstrapping. Stuck at 45%" {
		t.Errorf("warning %q", got)
	}
	line("Dec 30 12:00:03.000 [notice] Bootstrapped 100% (done): Done", true)
	expect("connected", Publishing, 100)
	line("Dec 30 12:00:04.000 [info] service_event(): some details", false)
	line(`Dec 30 12:00:05.000 [info] handle_response_upload_hsdesc(): Uploading hidden service descriptor: finished with status 200 ("Service descriptor stored")`, false)
	expect("published", Ready, 100)
	line("a line not from Tor", true)

	now = now.Add(2 * time.Hour)
	expect("after 2 hours", Ready, 100)
	if tr.Stuck(now) {
		t.Error("working Tor considered stuck")
	}
	now = now.Add(2 * time.Hour)
	expect("not published for a long time", Publishing, 100)
	if !tr.Stuck(now) {
		t.Error("loss of connection not noticed")
	}

	tr.Reset(now)
	expect("restart", Connecting, 0)
	now = now.Add(29 * time.Minute)
	if tr.Stuck(now) {
		t.Error("restart too early")
	}
	line("Dec 30 16:29:00.000 [notice] Bootstrapped 5% (conn): Connecting to a relay", true)
	now = now.Add(29 * time.Minute)
	if tr.Stuck(now) {
		t.Error("progress not taken into account")
	}
	now = now.Add(2 * time.Minute)
	if !tr.Stuck(now) {
		t.Error("stuck Tor not noticed")
	}
}
