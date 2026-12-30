//go:build unix

package tor

import (
	"bytes"
	"context"
	"net/netip"
	"os"
	"path/filepath"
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

// startFake starts a Runner with a fake Tor: the script records every start in the starts file.
func startFake(t *testing.T, script string, minDelay time.Duration) (dir string, r *Runner, restart chan struct{}, stop func()) {
	t.Helper()
	dir = t.TempDir()
	body := "#!/bin/sh\necho $$ >> starts\n" + script
	if err := os.WriteFile(filepath.Join(dir, "fake"), []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	r = &Runner{Dir: dir, Torrc: filepath.Join(dir, "torrc"), Config: testConfig(obfs4), Log: &safeBuffer{},
		Tracker: &Tracker{}, exe: "fake", minDelay: minDelay}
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

func TestRunSignalCutsPause(t *testing.T) {
	dir, _, restart, _ := startFake(t, "exit 0\n", time.Hour)
	waitFor(t, "first start", func() bool { return len(pids(dir, "starts")) == 1 })
	restart <- struct{}{}
	waitFor(t, "start without waiting for the pause", func() bool { return len(pids(dir, "starts")) >= 2 })
}

func TestRunRestartsStuck(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "fake"), []byte("#!/bin/sh\necho $$ >> starts\nexec sleep 60\n"), 0o700)
	tr := &Tracker{}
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
	tr.Line("Dec 30 12:00:01.000 [notice] Bootstrapped 15% (handshake_done): x", time.Now().Add(-time.Hour))
	tr.Line("Dec 30 12:00:01.000 [notice] new bridge descriptor 'x' (fresh): $"+strings.Fields(obfs4)[2]+"~x", time.Now().Add(-time.Hour))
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
echo "Dec 30 12:00:01.000 [notice] Bootstrapped 30% (x): y"
wait
`, 10*time.Millisecond)
	waitFor(t, "status from the log", func() bool { return r.Tracker.State(time.Now()).Progress == 30 })
	stop()
	for _, file := range []string{"starts", "plugin"} {
		for _, pid := range pids(dir, file) {
			waitFor(t, file+": process exited", func() bool { return gone(pid) })
		}
	}
}
