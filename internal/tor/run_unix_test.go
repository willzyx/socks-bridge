//go:build unix

package tor

import (
	"bytes"
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// writeScript makes a program out of a script. While it is being written, no process may start: it would inherit the open
// file, and Linux does not run a file that is open for writing.
func writeScript(t *testing.T, path, body string) {
	t.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
}

// startFake starts a Runner with a fake Tor: the script records every start in the starts file.
func startFake(t *testing.T, script string, minDelay time.Duration) (dir string, r *Runner, restart chan struct{}, stop func()) {
	t.Helper()
	dir = t.TempDir()
	body := "#!/bin/sh\necho $$ >> starts\n" + script
	writeScript(t, filepath.Join(dir, "fake"), body)
	r = &Runner{Dir: dir, Torrc: filepath.Join(dir, "torrc"), Config: testConfig(obfs4), Log: &safeBuffer{},
		Tracker: NewTracker(DefaultTiming), exe: "fake", minDelay: minDelay}
	ctx, cancel := context.WithCancel(context.Background())
	restart = make(chan struct{}, 4)
	done := make(chan struct{})
	go func() { r.Run(ctx, restart); close(done) }()
	stop = func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("Run did not stop")
		}
	}
	t.Cleanup(stop)
	return
}

func pids(dir, file string) []int {
	data, _ := os.ReadFile(filepath.Join(dir, file))
	var out []int
	for _, s := range strings.Fields(string(data)) {
		n, _ := strconv.Atoi(s)
		out = append(out, n)
	}
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for: %s", what)
}

func gone(pid int) bool { return syscall.Kill(pid, 0) != nil }

func TestRunRestartsAfterCrash(t *testing.T) {
	dir, r, _, _ := startFake(t, "exit 3\n", 10*time.Millisecond)
	waitFor(t, "three starts", func() bool { return len(pids(dir, "starts")) >= 3 })
	if s := r.Log.(*safeBuffer).String(); !strings.Contains(s, "exit status 3") {
		t.Errorf("the log does not contain the reason for the stop: %q", s)
	}
}

func TestRunReportsMissingExe(t *testing.T) {
	dir, r, _, _ := startFake(t, "exit 0\n", 10*time.Millisecond)
	os.Remove(filepath.Join(dir, "fake"))
	waitFor(t, "warning about the missing file", func() bool {
		return strings.Contains(r.Tracker.State(time.Now()).Warning, "no such file")
	})
}

func TestRunRestartsOnSignal(t *testing.T) {
	dir, _, restart, _ := startFake(t, "exec sleep 60\n", 10*time.Millisecond)
	waitFor(t, "first start", func() bool { return len(pids(dir, "starts")) == 1 })
	restart <- struct{}{}
	waitFor(t, "second start", func() bool { return len(pids(dir, "starts")) == 2 })
	if first := pids(dir, "starts")[0]; !gone(first) {
		t.Errorf("the previous process %d is still there", first)
	}
}

func TestRunTakesNewBridges(t *testing.T) {
	dir, r, restart, _ := startFake(t, "exec sleep 60\n", 10*time.Millisecond)
	waitFor(t, "first start", func() bool { return len(pids(dir, "starts")) == 1 })
	r.SetBridges([]string{webtunnel})
	restart <- struct{}{}
	waitFor(t, "second start", func() bool { return len(pids(dir, "starts")) == 2 })
	if s, _ := os.ReadFile(r.Torrc); !strings.Contains(string(s), webtunnel) || strings.Contains(string(s), obfs4) {
		t.Errorf("wrong bridges:\n%s", s)
	}
}

func TestRunSignalCutsPause(t *testing.T) {
	dir, _, restart, _ := startFake(t, "exit 0\n", time.Hour)
	waitFor(t, "first start", func() bool { return len(pids(dir, "starts")) == 1 })
	restart <- struct{}{}
	waitFor(t, "start without waiting for the pause", func() bool { return len(pids(dir, "starts")) >= 2 })
}

func TestRunRestartsStuck(t *testing.T) {
	dir := t.TempDir()
	writeScript(t, filepath.Join(dir, "fake"), "#!/bin/sh\necho $$ >> starts\nexec sleep 60\n")
	tr := NewTracker(DefaultTiming)
	r := &Runner{Dir: dir, Torrc: filepath.Join(dir, "torrc"), Config: testConfig(webtunnel, obfs4), Log: &safeBuffer{},
		Tracker: tr, exe: "fake", minDelay: 10 * time.Millisecond, checkPeriod: 20 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx, nil); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, "first start", func() bool { return len(pids(dir, "starts")) == 1 })
	time.Sleep(100 * time.Millisecond)
	if n := len(pids(dir, "starts")); n != 1 {
		t.Fatalf("restarted for no reason, %d starts", n)
	}
	tr.Reset(time.Now().Add(-time.Hour))
	waitFor(t, "restart of the stuck one", func() bool { return len(pids(dir, "starts")) == 2 })

	// Only one bridge responded: the next start uses it alone, and after a failure all of them again.
	torrc := func() string {
		data, _ := os.ReadFile(r.Torrc)
		return string(data)
	}
	tr.BridgeKnown(fingerprint(obfs4))
	tr.Seen(Report{Progress: 15}, time.Now().Add(-time.Hour))
	waitFor(t, "start with one bridge", func() bool { return len(pids(dir, "starts")) == 3 })
	if s := torrc(); strings.Contains(s, webtunnel) || !strings.Contains(s, obfs4) {
		t.Errorf("wrong bridges:\n%s", s)
	}
	tr.Reset(time.Now().Add(-time.Hour))
	waitFor(t, "start with all bridges", func() bool { return len(pids(dir, "starts")) == 4 })
	if s := torrc(); !strings.Contains(s, webtunnel) || !strings.Contains(s, obfs4) {
		t.Errorf("wrong bridges:\n%s", s)
	}
}

func testConfig(bridges ...string) Config {
	return Config{DataDir: "/d", OnionDir: "/o", Proxy: netip.MustParseAddrPort("127.0.0.1:1"), Bridges: bridges}
}

func TestStopKillsPlugin(t *testing.T) {
	dir, r, _, stop := startFake(t, `sleep 60 &
echo $! > plugin
echo "Dec 30 12:00:01.000 [warn] x"
wait
`, 10*time.Millisecond)
	waitFor(t, "warning from the log", func() bool { return r.Tracker.State(time.Now()).Warning == "x" })
	stop()
	for _, file := range []string{"starts", "plugin"} {
		for _, pid := range pids(dir, file) {
			waitFor(t, file+": process exited", func() bool { return gone(pid) })
		}
	}
}

// withControl prepares a folder for a fake Tor that creates the control port files itself, a little later than it starts.
func withControl(t *testing.T, f *fakeControl) (r *Runner, stop func()) {
	t.Helper()
	dir, data := t.TempDir(), t.TempDir()
	body := "#!/bin/sh\necho $$ >> starts\nls " + data + " > found\nsleep 0.1\ncp " + f.dir + "/* " + data + "\nexec sleep 60\n"
	writeScript(t, filepath.Join(dir, "fake"), body)
	// Left over from a Tor that was killed.
	for _, file := range []string{controlPortFile, cookieFile} {
		os.WriteFile(filepath.Join(data, file), []byte("PORT=127.0.0.1:1"), 0o600)
	}
	config := testConfig(webtunnel, obfs4)
	config.DataDir = data
	r = &Runner{Dir: dir, Torrc: filepath.Join(dir, "torrc"), Config: config, Log: &safeBuffer{},
		Tracker: NewTracker(DefaultTiming), exe: "fake", minDelay: 10 * time.Millisecond, checkPeriod: 20 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx, nil); close(done) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return
}

func TestRunFollowsControlPort(t *testing.T) {
	t.Parallel()
	f := newFakeControl(t, map[string]string{question: about("45", "up", "1000")})
	r, stop := withControl(t, f)
	state := func() State { return r.Tracker.State(time.Now()) }
	waitFor(t, "progress", func() bool { return state().Progress == 45 })
	if found, err := os.ReadFile(filepath.Join(r.Dir, "found")); err != nil || len(found) != 0 {
		t.Errorf("Tor found old files: %q, %v", found, err)
	}
	f.reply(question, uploadedEvent+about("100", "up", "1000", introCircuit))
	waitFor(t, "publication", func() bool { return state().Phase == Ready })
	waitFor(t, "the state in the log", func() bool { return strings.Contains(r.Log.(*safeBuffer).String(), "state: ready") })

	f.reply(question, about("100", "up", "1000"))
	was := f.drop()
	r.Tracker.Published(time.Now().Add(-3 * time.Minute)) // not long enough for a restart
	waitFor(t, "a new connection", func() bool { return f.drop() > was })
	waitFor(t, "loss of connection", func() bool { return state().Phase == Lost })
	f.reply(question, about("100", "up", "1000", introCircuit))
	waitFor(t, "recovery", func() bool { return state().Phase == Ready })

	if n := len(pids(r.Dir, "starts")); n != 1 {
		t.Errorf("%d starts, want 1", n)
	}
	stop()
	if got := f.commands(); got[len(got)-1] != "SIGNAL HALT" {
		t.Errorf("last command %q", got[len(got)-1])
	}
}

// A hung Tor must not delay the stop of the service: Windows does not wait long.
func TestRunStopsHungTor(t *testing.T) {
	t.Parallel()
	f := newFakeControl(t, map[string]string{question: silence, "RESETCONF HiddenServiceDir HiddenServicePort": silence})
	r, stop := withControl(t, f)
	waitFor(t, "the question", func() bool { return slices.Contains(f.commands(), question) })
	started := time.Now()
	stop()
	if d := time.Since(started); d > haltTimeout+time.Second {
		t.Errorf("stopped only after %v", d)
	}
	if pid := pids(r.Dir, "starts")[0]; !gone(pid) {
		t.Errorf("process %d is still there", pid)
	}
}
