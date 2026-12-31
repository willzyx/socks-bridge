package tor

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Files in DataDir through which Tor tells how to connect to it.
const (
	controlPortFile = "control_port"
	cookieFile      = "control_auth_cookie"
)

const (
	// How long to give Tor to announce that the circuits are closed.
	flushTime = time.Second
	// Waiting longer is not possible: before shutdown and sleep Windows gives services only a few seconds.
	haltTimeout = 3 * time.Second
	// How long to wait for a reply to a question about the state. Tor replies at once, but not while it is busy,
	// for example with a freshly downloaded list of relays on a slow computer.
	replyTimeout = 30 * time.Second
)

// Halt asks Tor to remove the onion service and exit. If Tor is simply killed, the bridge considers
// the connection alive for several more minutes, and clients keep trying a dead route all that time.
func Halt(dataDir string) error {
	c, err := connect(context.Background(), dataDir, haltTimeout)
	if err != nil {
		return err
	}
	defer c.close()
	// Circuits cannot be closed one by one: Tor builds new ones at once, and they are left hanging. Together
	// with the service it closes them for good.
	if _, err := c.ask("RESETCONF HiddenServiceDir HiddenServicePort"); err != nil {
		return err
	}
	time.Sleep(flushTime)
	_, err = c.ask("SIGNAL HALT")
	return err
}

// control is a connection to Tor's control port.
type control struct {
	conn  net.Conn
	in    *bufio.Scanner
	event func(string) // receives events. They are read only while waiting for a reply
	close func()
}

// refused is a reply in which Tor says no. The connection is still fine after it.
type refused string

func (r refused) Error() string { return "Tor refused: " + string(r) }

func isRefused(err error) bool {
	var r refused
	return errors.As(err, &r)
}

// connect opens the control port and logs in. The timeout covers everything until the next SetDeadline.
// Canceling ctx breaks the connection, even if Tor hangs.
func connect(ctx context.Context, dataDir string, timeout time.Duration) (*control, error) {
	port, err := os.ReadFile(filepath.Join(dataDir, controlPortFile))
	if err != nil {
		return nil, err
	}
	cookie, err := os.ReadFile(filepath.Join(dataDir, cookieFile))
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", strings.TrimPrefix(strings.TrimSpace(string(port)), "PORT="))
	if err != nil {
		return nil, err
	}
	conn.SetDeadline(time.Now().Add(timeout))
	forget := context.AfterFunc(ctx, func() { conn.Close() })
	c := &control{conn: conn, in: bufio.NewScanner(conn), close: func() { forget(); conn.Close() }}
	if _, err := c.ask("AUTHENTICATE " + hex.EncodeToString(cookie)); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}

// ask sends a command and returns the lines of the reply without the codes.
func (c *control) ask(command string) ([]string, error) {
	if _, err := io.WriteString(c.conn, command+"\r\n"); err != nil {
		return nil, err
	}
	var reply []string
	for {
		line, err := c.line()
		if err != nil {
			return nil, err
		}
		if len(line) < 4 {
			return nil, fmt.Errorf("unexpected reply from Tor: %q", line)
		}
		code, kind, lines := line[:3], line[3], []string{line[4:]}
		if kind == '+' { // more lines follow, up to a single dot
			for {
				data, err := c.line()
				if err != nil {
					return nil, err
				}
				if data == "." {
					break
				}
				lines = append(lines, strings.TrimPrefix(data, "."))
			}
		}
		if code == "650" {
			if c.event != nil {
				c.event(lines[0])
			}
			continue
		}
		reply = append(reply, lines...)
		if kind != ' ' {
			continue
		}
		if code != "250" {
			return nil, refused(line)
		}
		return reply, nil
	}
}

func (c *control) line() (string, error) {
	if !c.in.Scan() {
		return "", fmt.Errorf("Tor closed the control connection (%v)", c.in.Err())
	}
	return c.in.Text(), nil
}

// follow subscribes to the publications of the address: unlike the rest, Tor cannot be asked about them later.
func (c *control) follow(t *Tracker) error {
	c.event = func(text string) {
		if f := strings.Fields(text); len(f) >= 2 && f[0] == "HS_DESC" && f[1] == "UPLOADED" {
			t.Published(time.Now())
		}
	}
	_, err := c.ask("SETEVENTS HS_DESC")
	return err
}

// poll asks Tor about the state and passes it to the tracker.
func (c *control) poll(t *Tracker, bridges []string) error {
	c.conn.SetDeadline(time.Now().Add(replyTimeout))
	reply, err := c.ask("GETINFO status/bootstrap-phase network-liveness traffic/read circuit-status")
	if err != nil {
		return err
	}
	var r Report
	for _, line := range reply {
		if phase, ok := strings.CutPrefix(line, "status/bootstrap-phase="); ok {
			r.Progress = bootstrapProgress(phase)
			continue
		}
		if line == "network-liveness=up" {
			r.Live = true
			continue
		}
		if bytes, ok := strings.CutPrefix(line, "traffic/read="); ok {
			r.Received, _ = strconv.ParseInt(bytes, 10, 64)
			continue
		}
		// A single circuit comes on the same line with the name of the question, several on separate lines.
		r.Circuit = r.Circuit || acceptsClients(strings.TrimPrefix(line, "circuit-status="))
	}
	t.Seen(r, time.Now())

	if t.Doubtful(time.Now()) {
		// If the bridge is alive, it will reply to an attempt to build a circuit. Tor closes unused circuits itself.
		if _, err := c.ask("EXTENDCIRCUIT 0"); err != nil && !isRefused(err) {
			return err
		}
	}
	for _, id := range t.Missing(bridges) {
		_, err := c.ask("GETINFO desc/id/" + id)
		if isRefused(err) {
			continue // no descriptor yet
		}
		if err != nil {
			return err
		}
		t.BridgeKnown(id)
	}
	return nil
}

// socksAddr returns the address of the SOCKS port, which Tor has chosen itself.
func (c *control) socksAddr() (string, error) {
	reply, err := c.ask("GETINFO net/listeners/socks")
	if err != nil {
		return "", err
	}
	// There may be several addresses separated by spaces, each in quotes.
	for _, quoted := range strings.Fields(strings.TrimPrefix(reply[0], "net/listeners/socks=")) {
		text, err := strconv.Unquote(quoted)
		if err != nil {
			continue
		}
		if addr, err := netip.ParseAddrPort(text); err == nil && addr.Addr().IsLoopback() && addr.Port() != 0 {
			return text, nil
		}
	}
	return "", fmt.Errorf("Tor has no SOCKS port: %q", reply[0])
}

// bootstrapProgress gets the percentage from a line like `NOTICE BOOTSTRAP PROGRESS=45 TAG=... SUMMARY="..."`.
func bootstrapProgress(phase string) int {
	for _, field := range strings.Fields(phase) {
		if value, ok := strings.CutPrefix(field, "PROGRESS="); ok {
			n, _ := strconv.Atoi(value)
			return n
		}
	}
	return 0
}

// acceptsClients tells whether this is a finished circuit to an introduction point: that is where clients of
// the address come. When the connection to the bridge breaks, Tor closes them.
func acceptsClients(circuit string) bool {
	f := strings.Fields(circuit)
	return len(f) >= 2 && f[1] == "BUILT" && slices.Contains(f, "HS_STATE=HSSI_ESTABLISHED")
}
