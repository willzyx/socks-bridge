package tor

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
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
)

// Halt asks Tor to remove the onion service and exit. If Tor is simply killed, the bridge considers
// the connection alive for several more minutes, and clients keep trying a dead route all that time.
func Halt(dataDir string) error {
	port, err := os.ReadFile(filepath.Join(dataDir, controlPortFile))
	if err != nil {
		return err
	}
	cookie, err := os.ReadFile(filepath.Join(dataDir, cookieFile))
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("tcp", strings.TrimPrefix(strings.TrimSpace(string(port)), "PORT="), time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(haltTimeout))
	c := control{conn, bufio.NewScanner(conn)}

	if err := c.ask("AUTHENTICATE " + hex.EncodeToString(cookie)); err != nil {
		return err
	}
	// Circuits cannot be closed one by one: Tor builds new ones at once, and they are left hanging. Together
	// with the service it closes them for good.
	if err := c.ask("RESETCONF HiddenServiceDir HiddenServicePort"); err != nil {
		return err
	}
	time.Sleep(flushTime)
	return c.ask("SIGNAL HALT")
}

type control struct {
	conn net.Conn
	in   *bufio.Scanner
}

// ask sends a command and waits for the reply. All the replies we need are single-line.
func (c control) ask(command string) error {
	if _, err := c.conn.Write([]byte(command + "\r\n")); err != nil {
		return err
	}
	if !c.in.Scan() {
		return fmt.Errorf("Tor closed the control connection (%v)", c.in.Err())
	}
	if reply := c.in.Text(); !strings.HasPrefix(reply, "250 ") {
		return fmt.Errorf("Tor refused: %s", reply)
	}
	return nil
}
