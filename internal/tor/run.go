package tor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// Runner keeps Tor running.
type Runner struct {
	Dir     string // folder with Exe and PluginExe
	Torrc   string // where to write the configuration
	Config  Config
	Log     io.Writer
	Tracker *Tracker

	mu sync.Mutex // guards Config.Bridges

	exe         string        // used in tests instead of Exe
	minDelay    time.Duration // pause before the first restart
	checkPeriod time.Duration // how often to ask Tor about its state
}

const (
	maxDelay = 5 * time.Minute
	// After running this long Tor is considered healthy, and the next failure waits the minimum again.
	stableAfter = 10 * time.Minute
	// Without the control port the state is unknown. Right after the start this is normal, later it is a failure.
	silenceAllowed = 30 * time.Second
)

var (
	errRestart = errors.New("restart requested")
	errStuck   = errors.New("no progress")
)

type errExited struct{ state *os.ProcessState }

func (e errExited) Error() string {
	return fmt.Sprintf("the process exited by itself (%v)", e.state)
}

// errPrune asks to restart Tor with only the bridges that responded.
type errPrune struct{ alive []string }

func (e errPrune) Error() string {
	return fmt.Sprintf("not all bridges respond, keeping the working ones (%d)", len(e.alive))
}

// SetBridges replaces the list of bridges. The running Tor keeps the old ones until it is started anew.
func (r *Runner) SetBridges(bridges []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Config.Bridges = bridges
}

func (r *Runner) config() Config {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Config
}

// Run restarts Tor after failures and on the restart signal. It returns when ctx is canceled
// and all processes have exited.
func (r *Runner) Run(ctx context.Context, restart <-chan struct{}) {
	if r.exe == "" {
		r.exe = Exe
	}
	if r.minDelay == 0 {
		r.minDelay = 5 * time.Second
	}
	if r.checkPeriod == 0 {
		r.checkPeriod = 2 * time.Second
	}
	delay := r.minDelay
	config := r.config()
	for {
		started := time.Now()
		err := r.once(ctx, restart, config)
		if ctx.Err() != nil {
			return
		}
		r.logf("Tor stopped: %v", err)
		var prune errPrune
		if errors.As(err, &prune) {
			config.Bridges = prune.alive
			continue
		}
		// On any other start try all bridges again: different ones may be working now, and SetBridges may
		// have brought new ones.
		config = r.config()
		if errors.Is(err, errRestart) {
			delay = r.minDelay
			continue
		}
		if time.Since(started) > stableAfter {
			delay = r.minDelay
		}
		select {
		case <-ctx.Done():
			return
		case <-restart:
			delay = r.minDelay
		case <-time.After(delay):
			delay = min(delay*2, maxDelay)
		}
	}
}

// once starts Tor and waits for it to exit, stopping it if necessary.
func (r *Runner) once(ctx context.Context, restart <-chan struct{}, config Config) error {
	r.Tracker.Reset(time.Now())
	var p *process
	torrc, err := config.Torrc()
	if err == nil {
		p, err = launch(filepath.Join(r.Dir, r.exe), r.Torrc, torrc, config.DataDir, func(s string) {
			if r.Tracker.Line(s) {
				fmt.Fprintln(r.Log, s)
			}
		})
	}
	if err != nil {
		// The most likely cause: an antivirus deleted the file. This must be visible in the program's window.
		r.Tracker.Warn(err.Error())
		return err
	}
	watchCtx, stopWatch := context.WithCancel(ctx)
	watched := make(chan struct{})
	go func() { r.watch(watchCtx, config); close(watched) }()

	reason := func() error {
		check := time.NewTicker(r.checkPeriod)
		defer check.Stop()
		phase := Connecting
		for {
			select {
			case <-p.exited:
				return errExited{p.cmd.ProcessState}
			case <-ctx.Done():
				return ctx.Err()
			case <-restart:
				return errRestart
			case <-check.C:
				now := time.Now()
				if s := r.Tracker.State(now); s.Phase != phase {
					phase = s.Phase
					r.logf("state: %s", phase)
				}
				if alive := r.Tracker.Alive(config.Bridges, now); alive != nil {
					return errPrune{alive}
				}
				if r.Tracker.Stuck(now) {
					return errStuck
				}
			}
		}
	}()
	// After this the tracker belongs to the next start.
	stopWatch()
	<-watched
	if _, self := reason.(errExited); !self {
		if err := Halt(config.DataDir); err != nil {
			r.logf("failed to stop cleanly: %v", err)
		} else {
			select {
			case <-p.exited:
			case <-time.After(haltTimeout):
			}
		}
	}
	p.stop()
	return reason
}

// process is a running Tor together with its lyrebird.
type process struct {
	cmd    *exec.Cmd
	exited chan struct{} // closed when Tor exits
	kill   func()
}

// launch writes torrc to the file at path and starts Tor with it. Every line of the output goes to the function line.
func launch(exe, path, torrc, dataDir string, line func(string)) (*process, error) {
	if err := os.WriteFile(path, []byte(torrc), 0o600); err != nil {
		return nil, err
	}
	// Tor deletes these files itself, but not when it is killed. The old port may already belong to another
	// program. And Tor will not start if it cannot replace the cookie because we are reading the old one.
	for _, file := range []string{controlPortFile, cookieFile} {
		os.Remove(filepath.Join(dataDir, file))
	}
	out := &lineWriter{line: line}
	cmd := exec.Command(exe, "-f", path)
	cmd.Dir = filepath.Dir(exe)
	cmd.Stdout, cmd.Stderr = out, out
	// If lyrebird outlives Tor, it must not hold the output open forever.
	cmd.WaitDelay = 5 * time.Second
	kill, err := startGroup(cmd)
	if err != nil {
		return nil, err
	}
	p := &process{cmd: cmd, exited: make(chan struct{}), kill: kill}
	go func() { cmd.Wait(); close(p.exited) }()
	return p, nil
}

// stop kills whatever is still running and waits until it is gone.
func (p *process) stop() {
	p.kill()
	<-p.exited
}

// watch keeps asking Tor about its state and passes the replies to the tracker until ctx is canceled.
func (r *Runner) watch(ctx context.Context, config Config) {
	var c *control
	defer func() {
		if c != nil {
			c.close()
		}
	}()
	replied, reported := time.Now(), false
	for {
		var err error
		if c == nil {
			if c, err = connect(ctx, config.DataDir, replyTimeout); err == nil {
				err = c.follow(r.Tracker)
			}
		}
		if err == nil {
			err = c.poll(r.Tracker, config.Bridges)
		}
		pause := r.checkPeriod
		if err == nil {
			replied, reported = time.Now(), false
		} else {
			if c != nil {
				c.close()
				c = nil
			}
			// Connect as early as possible, so as not to miss the publication of the address.
			pause /= 4
			if ctx.Err() == nil && !reported && time.Since(replied) > silenceAllowed {
				reported = true
				r.logf("no reply on the control port: %v", err)
				r.Tracker.Warn("no reply on the control port: " + err.Error())
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

func (r *Runner) logf(format string, args ...any) {
	fmt.Fprintf(r.Log, time.Now().Format("Jan 02 15:04:05.000")+" [service] "+format+"\n", args...)
}

// lineWriter collects process output into lines.
type lineWriter struct {
	mu   sync.Mutex
	buf  []byte
	line func(string)
}

const maxLine = 64 << 10

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 && len(w.buf) < maxLine {
			return len(p), nil
		}
		if i < 0 {
			i = len(w.buf) - 1
		}
		w.line(string(bytes.TrimRight(w.buf[:i+1], "\r\n")))
		w.buf = w.buf[i+1:]
	}
}
