//go:build windows

// socks-bridge.exe gives internet access through this computer via an onion address.
// It is installed by socks-bridge.msi and does not work without it.
//
//	socks-bridge.exe             window with the status and address
//	socks-bridge.exe installed   the same right after installation: the address is copied automatically
//	socks-bridge.exe tray        icon next to the clock, Windows starts it at sign-in
//	socks-bridge.exe quit        close the window and the icon, called by the installer
//	socks-bridge.exe recovery    tell Windows to restart the service after a failure, called by the installer
//	socks-bridge.exe cleanup     erase the address and all data, called by the installer on removal and rollback
//
// Windows runs this same program as the service.
package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

// version is set by build.sh. It changes only together with the code, unlike the version of the installer.
var version = "0.0.0"

const (
	serviceName = "SocksBridge"
	appTitle    = "Socks Bridge"

	commandTray = "tray"
)

func main() {
	if isService, err := svc.IsWindowsService(); err == nil && isService {
		if err := svc.Run(serviceName, service{}); err != nil {
			os.Exit(1)
		}
		return
	}

	// Otherwise an open window would hold its current folder, and Windows would not let the program folder be deleted.
	if dir, err := windows.GetSystemDirectory(); err == nil {
		os.Chdir(dir)
	}

	command := ""
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	var err error
	switch command {
	case "", "installed":
		if err = runUI(command == "installed"); err != nil {
			showError(err)
		}
	case commandTray:
		err = runTray()
	case "quit":
		err = quit()
	case "recovery":
		err = recovery()
	case "cleanup":
		err = cleanup()
	default:
		err = fmt.Errorf("unknown command %q", command)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "socks-bridge:", err)
		os.Exit(1)
	}
}
