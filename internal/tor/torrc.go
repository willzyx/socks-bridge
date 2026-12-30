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
	for _, path := range []string{c.DataDir, c.OnionDir} {
		if path == "" || strings.ContainsAny(path, "\r\n#\"") {
			return "", fmt.Errorf("invalid path %q", path)
		}
	}
	if !c.Proxy.Addr().IsLoopback() || c.Proxy.Port() == 0 {
		return "", fmt.Errorf("the proxy must listen on a loopback address, not %s", c.Proxy)
	}
	if len(c.Bridges) == 0 {
		return "", errors.New("no bridges")
	}
	var used []string
	for _, b := range c.Bridges {
		if kind, _, _ := strings.Cut(b, " "); !slices.Contains(used, kind) {
			used = append(used, kind)
		}
	}

	var s strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&s, format+"\n", args...) }
	line("# This file is created anew on every start of the service.")
	// Tor has no local ports of its own and does not relay other people's traffic.
	line("SocksPort 0")
	line("ClientOnly 1")
	line("AvoidDiskWrites 1")
	line("DataDirectory %s", c.DataDir)
	// The control port is needed only for a clean stop (Halt). The password is in DataDirectory.
	line("ControlPort auto")
	line("ControlPortWriteToFile %s", filepath.Join(c.DataDir, controlPortFile))
	line("CookieAuthentication 1")
	line("CookieAuthFile %s", filepath.Join(c.DataDir, cookieFile))
	// Of the detailed messages only [rend] ones are needed: they show that the address is published.
	line("Log [rend]info notice stdout")
	line("HiddenServiceDir %s", c.OnionDir)
	line("HiddenServicePort %d %s", Port, c.Proxy)
	line("UseBridges 1")
	line("ClientTransportPlugin %s exec %s", strings.Join(used, ","), PluginExe)
	for _, b := range c.Bridges {
		line("Bridge %s", b)
	}
	return s.String(), nil
}
