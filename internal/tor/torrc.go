package tor

import (
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// Port is the proxy port on the onion address.
	Port = 1080

	// Exe and PluginExe are in the same folder, and Tor is started from it too. The full path to the plugin
	// cannot be given: Tor splits the line at spaces, and there is a space already in "Program Files".
	Exe       = "tor.exe"
	PluginExe = "lyrebird.exe"
)

// Config describes everything in torrc that changes from start to start.
type Config struct {
	DataDir  string         // Tor's working folder
	OnionDir string         // address key and authorized_clients
	Proxy    netip.AddrPort // where to pass connections
	Bridges  []string       // from ParseBridges
}

// Torrc returns the contents of the configuration file.
func (c Config) Torrc() (string, error) {
	if c.OnionDir == "" || strings.ContainsAny(c.OnionDir, "\r\n#\"") {
		return "", fmt.Errorf("invalid path %q", c.OnionDir)
	}
	if !c.Proxy.Addr().IsLoopback() || c.Proxy.Port() == 0 {
		return "", fmt.Errorf("the proxy must listen on a loopback address, not %s", c.Proxy)
	}
	// Tor has no local ports of its own and does not relay other people's traffic.
	return torrc("0", c.DataDir, c.Bridges,
		"HiddenServiceDir "+c.OnionDir,
		fmt.Sprintf("HiddenServicePort %d %s", Port, c.Proxy))
}

// torrc writes everything that the main Tor and Helper have in common, and the lines of the service, if there is one.
func torrc(socksPort, dataDir string, bridges []string, service ...string) (string, error) {
	if dataDir == "" || strings.ContainsAny(dataDir, "\r\n#\"") {
		return "", fmt.Errorf("invalid path %q", dataDir)
	}
	if len(bridges) == 0 {
		return "", errors.New("no bridges")
	}
	var used []string
	for _, b := range bridges {
		if kind, _, _ := strings.Cut(b, " "); !slices.Contains(used, kind) {
			used = append(used, kind)
		}
	}

	var s strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&s, format+"\n", args...) }
	line("# This file is created anew on every start of the service.")
	line("SocksPort %s", socksPort)
	line("ClientOnly 1")
	line("AvoidDiskWrites 1")
	line("DataDirectory %s", dataDir)
	// Through the control port we learn the state of Tor and stop it cleanly. The password is in DataDirectory.
	line("ControlPort auto")
	line("ControlPortWriteToFile %s", filepath.Join(dataDir, controlPortFile))
	line("CookieAuthentication 1")
	line("CookieAuthFile %s", filepath.Join(dataDir, cookieFile))
	line("Log notice stdout")
	for _, s := range service {
		line("%s", s)
	}
	line("UseBridges 1")
	line("ClientTransportPlugin %s exec %s", strings.Join(used, ","), PluginExe)
	for _, b := range bridges {
		line("Bridge %s", b)
	}
	return s.String(), nil
}
