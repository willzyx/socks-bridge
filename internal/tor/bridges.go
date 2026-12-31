package tor

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// Transports lists the bridge types supported by lyrebird.exe from the Tor bundle.
var Transports = []string{"webtunnel", "snowflake", "obfs4"}

// Tor does not accept more: bridge parameters are passed to lyrebird in the SOCKS5 login and password fields.
const maxBridgeArgs = 510

// ParseBridges parses a list of bridges, one per line. The check is strict:
// because of a single invalid line Tor rejects the whole configuration file.
func ParseBridges(text string) ([]string, error) {
	var out []string
	seen := map[netip.AddrPort]bool{}
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		addr, err := checkBridge(fields)
		if err != nil {
			return nil, fmt.Errorf("bridge %q: %w", strings.TrimSpace(line), err)
		}
		// Of two bridges with the same address Tor keeps only the last.
		if seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, strings.Join(fields, " "))
	}
	if len(out) == 0 {
		return nil, errors.New("the list of bridges is empty")
	}
	return out, nil
}

func checkBridge(fields []string) (netip.AddrPort, error) {
	var none netip.AddrPort
	if len(fields) < 3 {
		return none, errors.New("type, address and fingerprint are required")
	}
	if !slices.Contains(Transports, fields[0]) {
		return none, fmt.Errorf("unknown type %q", fields[0])
	}
	addr, err := netip.ParseAddrPort(fields[1])
	if err != nil {
		return none, err
	}
	// A zone, as in fe80::1%eth0, may contain anything, and bridges do not need it.
	if addr.Addr().Zone() != "" {
		return none, fmt.Errorf("invalid address %q", fields[1])
	}
	if id, err := hex.DecodeString(fields[2]); err != nil || len(id) != 20 {
		return none, fmt.Errorf("invalid fingerprint %q", fields[2])
	}
	size := 0
	for _, arg := range fields[3:] {
		if strings.Index(arg, "=") < 1 {
			return none, fmt.Errorf("parameter %q is not in the name=value form", arg)
		}
		// Some lists come from the network. A line in torrc must stay a single line: Tor stops reading at a zero
		// byte, and a "\" at the end joins the next line to this one.
		strange := func(r rune) bool { return r <= ' ' || r > '~' }
		if strings.ContainsAny(arg, "#\"") || strings.ContainsFunc(arg, strange) || strings.HasSuffix(arg, `\`) {
			return none, fmt.Errorf("invalid character in parameter %q", arg)
		}
		// Tor separates parameters with ";" and escapes ";" and "\" inside them.
		size += len(arg) + 1 + strings.Count(arg, ";") + strings.Count(arg, `\`)
	}
	if size > maxBridgeArgs {
		return none, fmt.Errorf("parameters take %d bytes, Tor accepts at most %d", size, maxBridgeArgs)
	}
	return addr, nil
}
