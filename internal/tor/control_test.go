package tor

import (
	"bufio"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const question = "GETINFO status/bootstrap-phase network-liveness traffic/read circuit-status"

// Circuits in the form in which Tor lists them.
const (
	introCircuit    = "12 BUILT $0123456789ABCDEF0123456789ABCDEF0123D78C~a BUILD_FLAGS=IS_INTERNAL,NEED_CAPACITY,NEED_UPTIME PURPOSE=HS_SERVICE_INTRO HS_STATE=HSSI_ESTABLISHED TIME_CREATED=2026-12-31T12:00:00.000000"
	introUnfinished = "13 EXTENDED $0123456789ABCDEF0123456789ABCDEF0123D78C~a BUILD_FLAGS=IS_INTERNAL PURPOSE=HS_SERVICE_INTRO HS_STATE=HSSI_CONNECTING TIME_CREATED=2026-12-31T12:00:00.000000"
	otherCircuit    = "14 BUILT $0123456789ABCDEF0123456789ABCDEF0123D78C~a BUILD_FLAGS=IS_INTERNAL PURPOSE=HS_VANGUARDS TIME_CREATED=2026-12-31T12:00:00.000000"
)

const uploadedEvent = "650 HS_DESC UPLOADED abc UNKNOWN $0123456789ABCDEF0123456789ABCDEF0123D78C~dir\r\n"

// about makes a reply to the question about the state.
func about(progress, liveness, received string, circuits ...string) string {
	s := "250-status/bootstrap-phase=NOTICE BOOTSTRAP PROGRESS=" + progress + " TAG=x SUMMARY=\"In progress\"\r\n" +
		"250-network-liveness=" + liveness + "\r\n250-traffic/read=" + received + "\r\n"
	if len(circuits) > 1 {
		return s + "250+circuit-status=\r\n" + strings.Join(circuits, "\r\n") + "\r\n.\r\n250 OK\r\n"
	}
	return s + "250-circuit-status=" + strings.Join(circuits, "") + "\r\n250 OK\r\n"
}

// fakeControl replies like Tor's control port and records the commands.
type fakeControl struct {
	dir string // with the files through which it is found

	mu      sync.Mutex
	replies map[string]string // "250 OK" for the rest
	got     []string
	conns   []net.Conn
}

// silence instead of a reply: Tor hangs.
const silence = "-"

func newFakeControl(t *testing.T, replies map[string]string) *fakeControl {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	f := &fakeControl{dir: t.TempDir(), replies: map[string]string{}}
	for command, reply := range replies {
		f.replies[command] = reply
	}
	os.WriteFile(filepath.Join(f.dir, controlPortFile), []byte("PORT="+ln.Addr().String()+"\n"), 0o600)
	os.WriteFile(filepath.Join(f.dir, cookieFile), []byte{0x01, 0xab}, 0o600)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conns = append(f.conns, conn)
			f.mu.Unlock()
			go f.serve(conn)
		}
	}()
	return f
}

func (f *fakeControl) serve(conn net.Conn) {
	defer conn.Close()
	for in := bufio.NewScanner(conn); in.Scan(); {
		f.mu.Lock()
		f.got = append(f.got, in.Text())
		reply := f.replies[in.Text()]
		f.mu.Unlock()
		switch reply {
		case silence:
			continue
		case "":
			reply = "250 OK\r\n"
		}
		conn.Write([]byte(reply))
	}
}

func (f *fakeControl) reply(command, reply string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[command] = reply
}

func (f *fakeControl) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.got)
}

// drop breaks all the connections and returns how many there were since the start.
func (f *fakeControl) drop() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, conn := range f.conns {
		conn.Close()
	}
	return len(f.conns)
}

func TestHalt(t *testing.T) {
	t.Parallel()
	f := newFakeControl(t, nil)
	if err := Halt(f.dir); err != nil {
		t.Fatal(err)
	}
	want := []string{"AUTHENTICATE 01ab", "RESETCONF HiddenServiceDir HiddenServicePort", "SIGNAL HALT"}
	if got := f.commands(); !slices.Equal(got, want) {
		t.Fatalf("commands %q, want %q", got, want)
	}
}

func TestHaltErrors(t *testing.T) {
	if Halt(t.TempDir()) == nil {
		t.Error("the port file is missing, but there is no error")
	}
	f := newFakeControl(t, map[string]string{"AUTHENTICATE 01ab": "515 Authentication failed\r\n"})
	if Halt(f.dir) == nil {
		t.Error("wrong password, but there is no error")
	}
}

func TestAsk(t *testing.T) {
	f := newFakeControl(t, map[string]string{
		"one":     "250-a=1\r\n250 OK\r\n",
		"data":    "250+a=\r\n1\r\n..2\r\n650 not an event\r\n.\r\n250-b=3\r\n250 OK\r\n",
		"event":   "650 HS_DESC UPLOAD x\r\n250-a=1\r\n650 HS_DESC UPLOADED x\r\n250 OK\r\n",
		"refused": "552-Unrecognized key \"a\"\r\n552 Unrecognized key \"b\"\r\n",
		"short":   "25\r\n",
	})
	c, err := connect(context.Background(), f.dir, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	var events []string
	c.event = func(s string) { events = append(events, s) }
	for command, want := range map[string][]string{
		"one":   {"a=1", "OK"},
		"data":  {"a=", "1", ".2", "650 not an event", "b=3", "OK"},
		"event": {"a=1", "OK"},
	} {
		if got, err := c.ask(command); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q, %v, want %q", command, got, err, want)
		}
	}
	if want := []string{"HS_DESC UPLOAD x", "HS_DESC UPLOADED x"}; !slices.Equal(events, want) {
		t.Errorf("events %q, want %q", events, want)
	}
	no := refused("")
	if _, err := c.ask("refused"); !errors.As(err, &no) {
		t.Errorf("refusal: %v", err)
	}
	if _, err := c.ask("one"); err != nil {
		t.Errorf("the connection does not work after a refusal: %v", err)
	}
	if _, err := c.ask("short"); err == nil || errors.As(err, &no) {
		t.Errorf("garbage: %v", err)
	}
	f.drop()
	if _, err := c.ask("one"); err == nil || errors.As(err, &no) {
		t.Errorf("broken connection: %v", err)
	}
}

func TestSocksAddr(t *testing.T) {
	const command = "GETINFO net/listeners/socks"
	f := newFakeControl(t, nil)
	c, err := connect(context.Background(), f.dir, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	for value, want := range map[string]string{
		`"127.0.0.1:59404"`:                 "127.0.0.1:59404",
		`"unix:/x" "127.0.0.1:1" "[::1]:2"`: "127.0.0.1:1",
		`"192.0.2.1:9050"`:                  "",
		`"0.0.0.0:9050"`:                    "",
		`garbage`:                           "",
		``:                                  "",
	} {
		f.reply(command, "250-net/listeners/socks="+value+"\r\n250 OK\r\n")
		if got, err := c.socksAddr(); got != want || (err == nil) != (want != "") {
			t.Errorf("%s: got %q, %v, want %q", value, got, err, want)
		}
	}
	f.reply(command, "552 Unrecognized key\r\n")
	if got, err := c.socksAddr(); err == nil {
		t.Errorf("refusal: got %q", got)
	}
}

func TestPoll(t *testing.T) {
	bridges := []string{webtunnel, snowflake, obfs4}
	missing := func(id string) (string, string) {
		return "GETINFO desc/id/" + id, "552 Unrecognized key \"desc/id/" + id + "\"\r\n"
	}
	f := newFakeControl(t, map[string]string{question: "250-status/bootstrap-phase=\r\n250-network-liveness=down\r\n250-traffic/read=0\r\n250-circuit-status=\r\n250 OK\r\n"})
	for _, b := range bridges {
		f.reply(missing(fingerprint(b)))
	}
	tr := NewTracker(DefaultTiming)
	tr.Reset(time.Now())
	c, err := connect(context.Background(), f.dir, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	if err := c.follow(tr); err != nil {
		t.Fatal(err)
	}
	poll := func(step string, phase Phase, progress int) {
		t.Helper()
		if err := c.poll(tr, bridges); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if s := tr.State(time.Now()); s.Phase != phase || s.Progress != progress {
			t.Errorf("%s: got %s %d%%, want %s %d%%", step, s.Phase, s.Progress, phase, progress)
		}
	}
	asked := func() (n int) {
		for _, command := range f.commands() {
			if strings.HasPrefix(command, "GETINFO desc/id/") {
				n++
			}
		}
		return
	}

	poll("start", Connecting, 0)
	f.reply(question, about("10", "down", "0"))
	poll("no bridge has responded", Connecting, 10)
	if n := asked(); n != 0 {
		t.Errorf("asked about bridges %d times before the first one responded", n)
	}
	f.reply(question, about("15", "up", "1000"))
	poll("a bridge has responded", Connecting, 15)
	later := time.Now().Add(2 * time.Minute)
	if got := tr.Alive(bridges, later); got != nil {
		t.Errorf("no descriptors, but some bridges are chosen: %q", got)
	}
	f.reply("GETINFO desc/id/"+fingerprint(snowflake), "250+desc/id/x=\r\nrouter flakey\r\n.\r\n250 OK\r\n")
	poll("a descriptor has arrived", Connecting, 15)
	if got := tr.Alive(bridges, later); !slices.Equal(got, []string{snowflake}) {
		t.Errorf("got %q, want only snowflake", got)
	}
	before := asked()
	poll("two bridges are silent", Connecting, 15)
	if n := asked() - before; n != 2 {
		t.Errorf("asked about %d bridges, want 2", n)
	}

	f.reply(question, about("100", "up", "1000", introCircuit, otherCircuit))
	poll("circuits without publication", Publishing, 100)
	f.reply(question, "650 HS_DESC UPLOAD abc UNKNOWN $0~dir\r\n650 HS_DESC FAILED abc UNKNOWN $0~dir REASON=UNEXPECTED\r\n"+
		about("100", "up", "1000", introCircuit, otherCircuit))
	poll("publication failed", Publishing, 100)
	f.reply(question, uploadedEvent+about("100", "up", "1000", introCircuit, otherCircuit))
	poll("published", Ready, 100)
	before = asked()

	// Only circuits that really accept clients count.
	for name, c := range map[string]struct {
		reply string
		want  Phase
	}{
		"several":      {about("100", "up", "1000", otherCircuit, introCircuit), Ready},
		"one":          {about("100", "up", "1000", introCircuit), Ready},
		"none":         {about("100", "up", "1000"), Lost},
		"unfinished":   {about("100", "up", "1000", introUnfinished), Lost},
		"others":       {about("100", "up", "1000", introUnfinished, otherCircuit), Lost},
		"network down": {about("100", "down", "1000", introCircuit, otherCircuit), Lost},
		"silence":      {about("100", "up", "0", introCircuit, otherCircuit), Lost},
	} {
		long := time.Now().Add(-time.Hour)
		tr.Reset(long)
		tr.Published(long)
		f.reply(question, c.reply)
		poll(name, c.want, 100)
	}
	if n := asked() - before; n != 0 {
		t.Errorf("asked about bridges %d times after publication", n)
	}

	// In "silence" the circuits had to be checked. A refusal to do it is not an error.
	checks := func() (n int) {
		for _, command := range f.commands() {
			if command == "EXTENDCIRCUIT 0" {
				n++
			}
		}
		return
	}
	if n := checks(); n != 1 {
		t.Errorf("circuits checked %d times, want 1", n)
	}
	tr.Reset(time.Now().Add(-time.Hour))
	f.reply("EXTENDCIRCUIT 0", "551 Couldn't start circuit\r\n")
	f.reply(question, about("100", "up", "0", introCircuit))
	poll("refused to build a circuit", Publishing, 100)
	if n := checks(); n != 2 {
		t.Errorf("circuits checked %d times, want 2", n)
	}
}
