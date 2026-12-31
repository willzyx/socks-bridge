//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows/svc"

	"socks-bridge/internal/bridgelist"
	"socks-bridge/internal/clientauth"
	"socks-bridge/internal/logfile"
	"socks-bridge/internal/onionkey"
	"socks-bridge/internal/proxy"
	"socks-bridge/internal/settings"
	"socks-bridge/internal/status"
	"socks-bridge/internal/tor"
)

const (
	maxLogSize  = 1 << 20
	statusCheck = 2 * time.Second
)

type service struct{}

// Execute is called by Windows. A non-zero exit code makes it start the service again.
func (service) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}
	a, err := startApp()
	if err != nil {
		return true, 1
	}
	if err := watchPower(a.suspend, a.resume); err != nil {
		a.logf("cannot get notified about sleep: %v", err)
	}
	// Not AcceptShutdown: when Shutdown arrives, Windows is already terminating Tor itself, and it is too late
	// to stop it cleanly. PreShutdown arrives earlier.
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptPreShutdown}
	for {
		select {
		case err := <-a.failed:
			a.logf("proxy stopped: %v", err)
			changes <- svc.Status{State: svc.StopPending}
			a.stop()
			return true, 2
		case req := <-requests:
			switch req.Cmd {
			case svc.Interrogate:
				changes <- req.CurrentStatus
			case svc.Stop, svc.PreShutdown:
				changes <- svc.Status{State: svc.StopPending}
				a.stop()
				return false, 0
			}
		}
	}
}

type app struct {
	paths    paths
	settings settings.Settings
	address  string
	log      *logfile.File
	listener net.Listener
	tracker  *tor.Tracker
	runner   *tor.Runner
	sent     bridgelist.Updater
	traffic  proxy.Traffic

	restart chan struct{}
	failed  chan error
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func startApp() (*app, error) {
	p, err := findPaths()
	if err != nil {
		return nil, err
	}
	log, err := logfile.Open(p.log, maxLogSize)
	if err != nil {
		return nil, err
	}
	s, settingsErr := settings.Load(p.tuning)
	a := &app{
		paths:    p,
		settings: s,
		log:      log,
		tracker:  tor.NewTracker(s.Timing),
		sent:     bridgelist.Updater{Keys: bridgeListKeys, Path: p.sent, Sources: s.BridgeSources},
		restart:  make(chan struct{}, 1),
		failed:   make(chan error, 1),
	}
	if settingsErr != nil {
		a.logf("%s is not usable, ignoring it: %v", p.tuning, settingsErr)
	}
	if s.Changed != nil {
		a.logf("TEST SETTINGS from %s: %s", p.tuning, strings.Join(s.Changed, ", "))
	}
	if err := a.start(); err != nil {
		a.logf("failed to start: %v", err)
		log.Close()
		return nil, err
	}
	return a, nil
}

func (a *app) start() (err error) {
	a.logf("starting, version %s", version)
	if err := os.MkdirAll(a.paths.onion, 0o700); err != nil {
		return err
	}
	if a.address, err = onionkey.Ensure(a.paths.onion); err != nil {
		return err
	}
	// Without a valid file in authorized_clients the address would be open to everyone, so any error here aborts the start.
	auth, err := clientauth.ServerLine(clientPublicKey)
	if err != nil {
		return err
	}
	clients := filepath.Join(a.paths.onion, "authorized_clients")
	if err := os.MkdirAll(clients, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(clients, "owner.auth"), []byte(auth), 0o600); err != nil {
		return err
	}
	bridges, err := a.loadBridges()
	if err != nil {
		return err
	}
	if a.listener, err = net.Listen("tcp4", "127.0.0.1:0"); err != nil {
		return err
	}
	config := tor.Config{
		DataDir:  a.paths.torData,
		OnionDir: a.paths.onion,
		Proxy:    a.listener.Addr().(*net.TCPAddr).AddrPort(),
		Bridges:  bridges,
	}
	// A configuration error will not go away by itself, so find out about it right away, not when Tor starts.
	_, err = config.Torrc()
	if err == nil {
		// The window reads the address right after installation, so the first write must come before the reply to Windows.
		err = a.status(time.Now()).Write(a.paths.status)
	}
	if err != nil {
		a.listener.Close()
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	go func() { a.failed <- proxy.Serve(a.listener, &a.traffic) }()
	a.runner = &tor.Runner{Dir: a.paths.program, Torrc: a.paths.torrc, Config: config, Log: a.log, Tracker: a.tracker}
	a.wg.Go(func() { a.runner.Run(ctx, a.restart) })
	a.wg.Go(func() { a.reportStatus(ctx) })
	a.wg.Go(func() { a.watchBridges(ctx) })
	return nil
}

func (a *app) stop() {
	a.cancel()
	a.listener.Close()
	a.wg.Wait()
	a.logf("stopped")
	a.log.Close()
}

// suspend stops Tor while Windows is waiting and not falling asleep. Otherwise clients would keep trying
// the old circuits for several more minutes. "Shut down" with Windows fast startup is a sleep too.
func (a *app) suspend() {
	a.logf("the computer is going to sleep")
	if err := tor.Halt(a.paths.torData); err != nil {
		a.logf("failed to stop Tor before sleep: %v", err)
	}
}

// resume starts Tor again: old connections do not survive sleep.
func (a *app) resume() {
	a.logf("the computer woke up")
	a.restartTor()
}

func (a *app) restartTor() {
	select {
	case a.restart <- struct{}{}:
	default: // a restart is already requested
	}
}

// watchBridges looks for new bridges from the owner until ctx is canceled.
func (a *app) watchBridges(ctx context.Context) {
	tick := time.NewTicker(a.settings.BridgesHurry)
	defer tick.Stop()
	var checked time.Time // when the list was last downloaded
	var reported string
	for {
		if !a.ready() || time.Since(checked) >= a.settings.BridgesPeriod {
			updated, err := a.sent.Update(ctx)
			switch {
			case ctx.Err() != nil:
				return
			case err != nil:
				// The same failure may repeat for weeks, once in the log is enough.
				if reported != err.Error() {
					reported = err.Error()
					a.logf("cannot get the list of bridges from the owner: %v", err)
				}
			default:
				checked, reported = time.Now(), ""
				if updated {
					a.logf("new list of bridges from the owner")
					a.useBridges()
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (a *app) ready() bool { return a.tracker.State(time.Now()).Phase == tor.Ready }

// useBridges gives Tor the lists that are in the files now.
func (a *app) useBridges() {
	bridges, err := a.loadBridges()
	if err != nil {
		a.logf("the new bridges are not usable: %v", err)
		return
	}
	a.runner.SetBridges(bridges)
	// A working connection is worth more than new bridges: they will be needed when it breaks, and then Tor is
	// started anew anyway.
	if !a.ready() {
		a.restartTor()
	}
}

// loadBridges takes the list from bridges.txt if an administrator put it there, otherwise the one from the owner
// together with the one from the installer.
func (a *app) loadBridges() ([]string, error) {
	data, err := os.ReadFile(a.paths.bridges)
	if err == nil {
		var list []string
		if list, err = tor.ParseBridges(string(data)); err == nil {
			a.logf("bridges taken from %s: %d", a.paths.bridges, len(list))
			return list, nil
		}
	}
	if !errors.Is(err, fs.ErrNotExist) {
		a.logf("%s is not usable, ignoring it: %v", a.paths.bridges, err)
	}
	sent, err := a.sent.Saved()
	if err == nil {
		a.logf("using the bridges sent by the owner on %s: %d", sent.Date.Local().Format(time.DateTime), len(sent.Bridges))
	} else if !errors.Is(err, fs.ErrNotExist) {
		a.logf("%s is not usable: %v", a.paths.sent, err)
	}
	var initial []string
	if data, err = os.ReadFile(a.paths.initial); err == nil {
		initial, err = tor.ParseBridges(string(data))
	}
	if err != nil {
		a.logf("%s is not usable: %v", a.paths.initial, err)
	}
	return tor.ParseBridges(strings.Join(append(sent.Bridges, initial...), "\n"))
}

func (a *app) status(now time.Time) status.Status {
	s := a.tracker.State(now)
	return status.Status{
		Version:  version,
		Address:  a.address,
		Port:     tor.Port,
		Phase:    s.Phase,
		Progress: s.Progress,
		Warning:  s.Warning,
		Open:     a.traffic.Open(),
		Bytes:    a.traffic.Bytes(),
		Updated:  now,
	}
}

func (a *app) reportStatus(ctx context.Context) {
	tick := time.NewTicker(statusCheck)
	defer tick.Stop()
	var last status.Status
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		s := a.status(time.Now())
		if s.Same(last) && s.Updated.Sub(last.Updated) < status.Period {
			continue
		}
		// The file may be briefly held by the program's window, then it will be written next time.
		if s.Write(a.paths.status) == nil {
			last = s
		}
	}
}

func (a *app) logf(format string, args ...any) {
	io.WriteString(a.log, time.Now().Format("Jan 02 15:04:05.000")+" [service] "+fmt.Sprintf(format, args...)+"\n")
}
