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
	"sync/atomic"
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
	bridges  []string // all that are known now, the running Tor may have been started with others
	custom   bool     // the bridges are from the administrator's file
	fresh    bridgelist.Fresh
	sent     bridgelist.Updater
	traffic  proxy.Traffic

	stopHelper atomic.Pointer[context.CancelFunc] // stops the second Tor if it is running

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
		fresh: bridgelist.Fresh{Path: p.fresh, Tor: tor.Helper{
			Dir: p.program, Torrc: p.helperTorrc, DataDir: p.helperData, Timing: s.Timing,
		}},
		sent:    bridgelist.Updater{Keys: bridgeListKeys, Path: p.sent, Sources: s.BridgeSources},
		restart: make(chan struct{}, 1),
		failed:  make(chan error, 1),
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
	if err := a.loadBridges(); err != nil {
		return err
	}
	if a.listener, err = net.Listen("tcp4", "127.0.0.1:0"); err != nil {
		return err
	}
	config := tor.Config{
		DataDir:  a.paths.torData,
		OnionDir: a.paths.onion,
		Proxy:    a.listener.Addr().(*net.TCPAddr).AddrPort(),
		Bridges:  a.bridges,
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
	if stop := a.stopHelper.Load(); stop != nil {
		(*stop)()
	}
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

// watchBridges looks for new bridges until ctx is canceled. While there is a connection, it keeps a supply of fresh ones.
// If the connection is lost, Tor is started anew with them. The owner's list is the last resort, when that has not helped.
func (a *app) watchBridges(ctx context.Context) {
	if a.custom {
		return // new bridges would not be used anyway
	}
	saved, _ := a.fresh.Saved()
	watch := bridgelist.Watch{Schedule: a.settings.Schedule}
	tick := time.NewTicker(bridgelist.Tick)
	defer tick.Stop()
	var reported string
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		switch watch.Next(a.ready(), saved.Date, time.Now()) {
		case bridgelist.GetFresh:
			if a.getFresh(ctx) {
				saved, _ = a.fresh.Saved()
				a.useBridges()
			} else {
				watch.Failed()
			}
		case bridgelist.AskOwner:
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
				reported = ""
				if updated {
					a.logf("new list of bridges from the owner")
					a.useBridges()
				}
			}
		}
	}
}

// getFresh finds fresh bridges with the help of the second Tor and tells whether there are any.
func (a *app) getFresh(ctx context.Context) bool {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	a.stopHelper.Store(&stop)
	// It is better to connect through those that certainly work.
	bridges := a.tracker.Responded(a.bridges)
	if len(bridges) == 0 {
		bridges = a.bridges
	}
	a.logf("looking for fresh bridges")
	kept, checked, err := a.fresh.Update(ctx, bridges, a.ready)
	if err != nil {
		a.logf("%v", err)
		return false
	}
	a.logf("fresh bridges: %d of %d respond and are kept", kept, checked)
	return true
}

func (a *app) ready() bool { return a.tracker.State(time.Now()).Phase == tor.Ready }

// useBridges gives Tor the lists that are in the files now.
func (a *app) useBridges() {
	if err := a.loadBridges(); err != nil {
		a.logf("the new bridges are not usable: %v", err)
		return
	}
	a.runner.SetBridges(a.bridges)
	// A working connection is worth more than new bridges: they will be needed when it breaks, and then Tor is
	// started anew anyway.
	if !a.ready() {
		a.restartTor()
	}
}

// loadBridges takes the list from bridges.txt if an administrator put it there. Otherwise it puts together the ones that
// the program has found itself, the ones from the owner and the ones from the installer.
func (a *app) loadBridges() error {
	data, err := os.ReadFile(a.paths.bridges)
	if err == nil {
		var list []string
		if list, err = tor.ParseBridges(string(data)); err == nil {
			a.logf("bridges taken from %s: %d", a.paths.bridges, len(list))
			a.bridges, a.custom = list, true
			return nil
		}
	}
	if !errors.Is(err, fs.ErrNotExist) {
		a.logf("%s is not usable, ignoring it: %v", a.paths.bridges, err)
	}
	fresh, err := a.fresh.Saved()
	if err == nil {
		a.logf("using the fresh bridges found on %s: %d", fresh.Date.Local().Format(time.DateTime), len(fresh.Bridges))
	} else if !errors.Is(err, fs.ErrNotExist) {
		a.logf("%s is not usable: %v", a.paths.fresh, err)
	}
	sent, err := a.sent.Saved()
	if err == nil {
		a.logf("using the bridges sent by the owner on %s: %d", sent.Date.Local().Format(time.DateTime), len(sent.Bridges))
	} else if !errors.Is(err, fs.ErrNotExist) {
		a.logf("%s is not usable: %v", a.paths.sent, err)
	}
	var initial bridgelist.List
	if data, err = os.ReadFile(a.paths.initial); err == nil {
		initial, err = bridgelist.Parse(string(data), time.Now())
	}
	if err != nil {
		a.logf("%s is not usable: %v", a.paths.initial, err)
	}
	bridges, err := bridgelist.Merge(fresh, sent, initial)
	if err != nil {
		return err
	}
	a.bridges, a.custom = bridges, false
	return nil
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
