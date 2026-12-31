//go:build unix

package tor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const listeners = "GETINFO net/listeners/socks"

// newHelper prepares a fake Tor with the control port of f. The script runs after the control port files appear.
func newHelper(t *testing.T, f *fakeControl, script string) Helper {
	t.Helper()
	dir, data := t.TempDir(), t.TempDir()
	body := "#!/bin/sh\necho $$ >> starts\nsleep 60 &\necho $! >> plugins\ncp " + f.dir + "/* " + data + "\n" + script + "\nwait\n"
	writeScript(t, filepath.Join(dir, "fake"), body)
	timing := DefaultTiming
	timing.AliveSettle = 50 * time.Millisecond
	h := Helper{Dir: dir, Torrc: filepath.Join(dir, "torrc"), DataDir: data, Timing: timing,
		exe: "fake", checkPeriod: 10 * time.Millisecond}
	// Whatever happens in the test, nothing may be left running.
	t.Cleanup(func() {
		for _, file := range []string{"starts", "plugins"} {
			for _, pid := range pids(dir, file) {
				waitFor(t, file+": process exited", func() bool { return gone(pid) })
			}
		}
	})
	return h
}

// silent makes Tor say that it has no descriptors of the bridges.
func silent(f *fakeControl, bridges ...string) {
	for _, b := range bridges {
		f.reply("GETINFO desc/id/"+fingerprint(b), "552 Unrecognized key\r\n")
	}
}

func TestHelperThrough(t *testing.T) {
	t.Parallel()
	f := newFakeControl(t, map[string]string{
		question:  about("100", "up", "1000"),
		listeners: "250-net/listeners/socks=\"127.0.0.1:59404\"\r\n250 OK\r\n",
	})
	h := newHelper(t, f, "")
	called := 0
	failure := errors.New("the server refused")
	err := h.Through(context.Background(), []string{webtunnel, obfs4}, func(_ context.Context, socks string) error {
		called++
		if socks != "127.0.0.1:59404" {
			t.Errorf("SOCKS port %q", socks)
		}
		return failure
	})
	if called != 1 || !errors.Is(err, failure) {
		t.Errorf("called %d times, error %v", called, err)
	}
	torrc, _ := os.ReadFile(h.Torrc)
	for want, there := range map[string]bool{"SocksPort auto\n": true, "HiddenService": false, webtunnel: true, obfs4: true} {
		if strings.Contains(string(torrc), want) != there {
			t.Errorf("%q in torrc: %v, want %v:\n%s", want, !there, there, torrc)
		}
	}
}

// Dead bridges must not keep the second Tor from connecting, as they must not the main one.
func TestHelperThroughLeavesDeadBridges(t *testing.T) {
	t.Parallel()
	f := newFakeControl(t, map[string]string{
		question:  about("30", "up", "1000"),
		listeners: "250-net/listeners/socks=\"127.0.0.1:1234\"\r\n250 OK\r\n",
	})
	silent(f, webtunnel)
	h := newHelper(t, f, "")
	go func() {
		for len(pids(h.Dir, "starts")) < 2 {
			time.Sleep(5 * time.Millisecond)
		}
		f.reply(question, about("100", "up", "1000"))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := h.Through(ctx, []string{webtunnel, obfs4}, func(context.Context, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if torrc, _ := os.ReadFile(h.Torrc); strings.Contains(string(torrc), webtunnel) || !strings.Contains(string(torrc), obfs4) {
		t.Errorf("wrong bridges:\n%s", torrc)
	}
}

func TestHelperResponding(t *testing.T) {
	t.Parallel()
	bridges := []string{webtunnel, snowflake, obfs4}
	for name, c := range map[string]struct{ dead, want []string }{
		"all respond":    {nil, bridges},
		"one is silent":  {[]string{snowflake}, []string{webtunnel, obfs4}},
		"all are silent": {bridges, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeControl(t, map[string]string{question: about("15", "up", "1000")})
			silent(f, c.dead...)
			h := newHelper(t, f, "")
			// What Tor remembers from the last time does not count.
			for _, file := range []string{"cached-descriptors", "cached-descriptors.new", "cached-certs"} {
				os.WriteFile(filepath.Join(h.DataDir, file), []byte("old"), 0o600)
			}
			started := time.Now()
			wait := 300 * time.Millisecond
			if c.dead == nil {
				wait = time.Minute
			}
			got, err := h.Responding(context.Background(), bridges, wait)
			if err != nil || !slices.Equal(got, c.want) {
				t.Errorf("got %q, %v, want %q", got, err, c.want)
			}
			if d := time.Since(started); d > 20*time.Second {
				t.Errorf("took %v", d)
			}
			if left, _ := filepath.Glob(filepath.Join(h.DataDir, "cached-*")); len(left) != 1 {
				t.Errorf("wrong files are left: %q", left)
			}
		})
	}
}

func TestHelperFailures(t *testing.T) {
	t.Parallel()
	never := func(context.Context, string) error { t.Error("called without a connection"); return nil }
	stopped := errors.New("stopped")

	t.Run("canceled", func(t *testing.T) {
		t.Parallel()
		f := newFakeControl(t, map[string]string{question: about("10", "down", "0")})
		h := newHelper(t, f, `echo "Dec 31 12:00:01.000 [warn] Problem bootstrapping"`)
		ctx, cancel := context.WithCancelCause(context.Background())
		go func() {
			for !slices.Contains(f.commands(), question) {
				time.Sleep(5 * time.Millisecond)
			}
			time.Sleep(50 * time.Millisecond)
			cancel(stopped)
		}()
		err := h.Through(ctx, []string{obfs4}, never)
		if !errors.Is(err, stopped) || !strings.Contains(err.Error(), "Problem bootstrapping") {
			t.Errorf("error %v", err)
		}
	})
	t.Run("canceled while hung", func(t *testing.T) {
		t.Parallel()
		f := newFakeControl(t, map[string]string{question: silence})
		h := newHelper(t, f, "")
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		started := time.Now()
		if _, err := h.Responding(ctx, []string{obfs4}, time.Minute); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error %v", err)
		}
		if d := time.Since(started); d > 5*time.Second {
			t.Errorf("stopped only after %v", d)
		}
	})
	t.Run("exits by itself", func(t *testing.T) {
		t.Parallel()
		f := newFakeControl(t, map[string]string{question: about("10", "down", "0")})
		h := newHelper(t, f, "kill $!\nexit 3")
		var exited errExited
		// The connection to the control port of the fake stays, so it is the exit that must be noticed.
		if err := h.Through(context.Background(), []string{obfs4}, never); !errors.As(err, &exited) {
			t.Errorf("error %v", err)
		}
	})
	t.Run("no program", func(t *testing.T) {
		t.Parallel()
		h := newHelper(t, newFakeControl(t, nil), "")
		h.exe = "missing"
		if err := h.Through(context.Background(), []string{obfs4}, never); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("error %v", err)
		}
	})
}
