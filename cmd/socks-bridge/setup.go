//go:build windows

package main

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

// Windows installs and removes the program using the tables from installer/. This is what it cannot do itself.

const (
	quitTimeout = 5 * time.Second
	busyTimeout = 10 * time.Second // how long to wait for the files of the stopped service to be released
)

// quit closes the program's windows and tray icon: while they are open, Windows will not replace or delete the exe.
func quit() error {
	deadline := time.Now().Add(quitTimeout)
	for time.Now().Before(deadline) {
		window := findWindow(windowClass, appTitle)
		if window == 0 {
			window = findWindow(dialogClass, appTitle) // error message
		}
		if window == 0 {
			window = findWindow(trayName, trayName)
		}
		if window == 0 {
			return nil
		}
		process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, windowProcess(window))
		procPostMessage.Call(window, wmClose, 0, 0)
		if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		windows.WaitForSingleObject(process, uint32(time.Until(deadline).Milliseconds()))
		windows.CloseHandle(process)
	}
	return nil
}

// recovery asks Windows to start the service again 5 s, 30 s and 2 minutes after a failure.
// The failure count is reset after a day.
func recovery() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer s.Close()
	actions := []mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 2 * time.Minute},
	}
	if err := s.SetRecoveryActions(actions, uint32((24 * time.Hour).Seconds())); err != nil {
		return err
	}
	// Restart also when the service exited with an error by itself, not only when it crashed.
	return s.SetRecoveryActionsOnNonCrashFailures(true)
}

// cleanup erases the address key, the log and everything Tor has accumulated.
func cleanup() error {
	p, err := findPaths()
	if err != nil {
		return err
	}
	deadline := time.Now().Add(busyTimeout)
	for {
		err := os.RemoveAll(p.data)
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(300 * time.Millisecond)
	}
}
