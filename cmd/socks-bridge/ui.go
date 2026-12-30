//go:build windows

package main

import (
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"socks-bridge/internal/status"
)

// runUI shows the window. justInstalled means the installer opened it.
func runUI(justInstalled bool) error {
	installed, _, err := serviceState()
	if err != nil {
		return err
	}
	if !installed {
		return errors.New("программа не установлена, запустите socks-bridge.msi")
	}
	p, err := findPaths()
	if err != nil {
		return err
	}
	launch(p.exe, commandTray) // if there is an icon already, a second one will not appear
	return showStatus(p, justInstalled)
}

// showStatus opens the window with the status and address, or shows the one already open.
func showStatus(p paths, justInstalled bool) error {
	if window := findWindow(windowClass, appTitle); window != 0 {
		focusWindow(window)
		return nil
	}
	m := monitor{path: p.status}
	if err := m.read(); err != nil {
		return fmt.Errorf("не удалось узнать адрес: %w", err)
	}
	// Right after installation the address is always needed, later it is copied with the button.
	copied := justInstalled && copyText(m.last.Address) == nil
	return showWindow(func() content {
		return content{View: m.view(), Address: m.last.Address, Copied: copied}
	}, func() bool {
		copied = copyText(m.last.Address) == nil
		return copied
	})
}

// monitor tracks the service status for the window and the tray icon.
type monitor struct {
	path string
	last status.Status
}

func (m *monitor) read() error {
	s, err := status.Read(m.path)
	if err == nil {
		m.last = s
	}
	return err
}

func (m *monitor) view() status.View {
	m.read() // if the service is just replacing the file, the previous status remains
	v := m.last.View(time.Now())
	installed, state, err := serviceState()
	switch {
	case err != nil:
	case !installed:
		v = v.Broken("Программа удалена с этого компьютера.")
	case state == svc.Stopped:
		v = v.Broken("Программа остановлена. Перезагрузите компьютер, и она запустится сама.")
	}
	return v
}

// serviceState gets the service status without administrator rights.
func serviceState() (installed bool, state svc.State, err error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, 0, fmt.Errorf("диспетчер служб: %w", err)
	}
	defer windows.CloseServiceHandle(scm)
	name, err := windows.UTF16PtrFromString(serviceName)
	if err != nil {
		return false, 0, err
	}
	h, err := windows.OpenService(scm, name, windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, fmt.Errorf("служба: %w", err)
	}
	defer windows.CloseServiceHandle(h)
	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(h, &st); err != nil {
		return false, 0, fmt.Errorf("служба: %w", err)
	}
	return true, svc.State(st.CurrentState), nil
}
