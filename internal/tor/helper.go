package tor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Helper is a second Tor that runs for a few minutes next to the main one. Through it the service gets new bridges
// and finds out which of them respond from this computer. The main Tor is of no use for that: to try other bridges
// it has to be started anew, and that breaks the connections of clients.
//
// It has its own DataDir and no onion service, so there is nothing to stop cleanly: it is simply killed.
type Helper struct {
	Dir     string // folder with Exe and PluginExe
	Torrc   string // where to write the configuration
	DataDir string
	Timing  Timing

	exe         string        // used in tests instead of Exe
	checkPeriod time.Duration // how often to ask Tor about its state
}

// Through starts Tor with the bridges, waits until it connects and calls do with the address of its SOCKS port.
// The context of do is canceled if Tor exits.
func (h Helper) Through(ctx context.Context, bridges []string, do func(ctx context.Context, socks string) error) error {
	for {
		err := h.run(ctx, bridges, func(ctx context.Context, c *control, t *Tracker) error {
			for {
				if err := c.poll(t, bridges); err != nil {
					return err
				}
				if t.State(time.Now()).Progress >= 100 {
					break
				}
				// The same trouble as with the main Tor: because of dead bridges it may wait forever.
				if alive := t.Alive(bridges, time.Now()); alive != nil {
					return errPrune{alive}
				}
				if err := h.pause(ctx); err != nil {
					return err
				}
			}
			socks, err := c.socksAddr()
			if err != nil {
				return err
			}
			return do(ctx, socks)
		})
		var prune errPrune
		if !errors.As(err, &prune) {
			return err
		}
		bridges = prune.alive
	}
}

// Responding starts Tor with the bridges and returns those that respond, in the same order. If some are silent,
// it gives them the time wait.
func (h Helper) Responding(ctx context.Context, bridges []string, wait time.Duration) (alive []string, err error) {
	// Tor remembers the bridges that responded yesterday and would not ask them again.
	old, err := filepath.Glob(filepath.Join(h.DataDir, "cached-descriptors*"))
	if err != nil {
		return nil, err
	}
	for _, file := range old {
		if err := os.Remove(file); err != nil {
			return nil, err
		}
	}
	err = h.run(ctx, bridges, func(ctx context.Context, c *control, t *Tracker) error {
		deadline := time.Now().Add(wait)
		for {
			if err := c.poll(t, bridges); err != nil {
				return err
			}
			alive = t.Responded(bridges)
			if len(alive) == len(bridges) || time.Now().After(deadline) {
				return nil
			}
			if err := h.pause(ctx); err != nil {
				return err
			}
		}
	})
	return alive, err
}

// run starts Tor, connects to its control port, calls work and kills Tor.
func (h Helper) run(ctx context.Context, bridges []string, work func(context.Context, *control, *Tracker) error) error {
	if h.exe == "" {
		h.exe = Exe
	}
	torrc, err := torrc("auto", h.DataDir, bridges)
	if err != nil {
		return err
	}
	t := NewTracker(h.Timing)
	t.Reset(time.Now())
	// Tor complains about every dead bridge. That is what it is for here, so the log of the service does not need it.
	p, err := launch(filepath.Join(h.Dir, h.exe), h.Torrc, torrc, h.DataDir, func(s string) { t.Line(s) })
	if err != nil {
		return err
	}
	defer p.stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() { <-p.exited; cancel(errExited{p.cmd.ProcessState}) }()

	c, err := h.connect(ctx)
	if err == nil {
		defer c.close()
		err = work(ctx, c, t)
	}
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	if warning := t.State(time.Now()).Warning; warning != "" {
		err = fmt.Errorf("%w, the last warning of Tor: %s", err, warning)
	}
	return err
}

// connect waits for the control port to appear.
func (h Helper) connect(ctx context.Context) (*control, error) {
	for {
		if c, err := connect(ctx, h.DataDir, replyTimeout); err == nil {
			return c, nil
		}
		if err := h.pause(ctx); err != nil {
			return nil, err
		}
	}
}

func (h Helper) pause(ctx context.Context) error {
	period := h.checkPeriod
	if period == 0 {
		period = time.Second
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(period):
		return nil
	}
}
