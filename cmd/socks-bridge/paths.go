//go:build windows

package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

type paths struct {
	exe     string // this program
	program string // C:\Program Files\SocksBridge, Tor is next to it
	initial string // the bridges that came with the installer, an upgrade replaces them

	data   string // C:\ProgramData\SocksBridge: readable by everyone
	status string

	private string // the service and administrators only
	onion   string
	torData string
	torrc   string
	log     string
	bridges string // optional file: replaces all other lists of bridges
	sent    string // the last list of bridges from the owner, signed and encrypted
	tuning  string // optional file with delays for testing
}

func findPaths() (paths, error) {
	exe, err := os.Executable()
	if err != nil {
		return paths{}, err
	}
	programData, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return paths{}, err
	}
	data := filepath.Join(programData, serviceName)
	private := filepath.Join(data, "private")
	return paths{
		exe:     exe,
		program: filepath.Dir(exe),
		initial: filepath.Join(filepath.Dir(exe), "bridges-default.txt"),
		data:    data,
		status:  filepath.Join(data, "status.json"),
		private: private,
		onion:   filepath.Join(private, "onion"),
		torData: filepath.Join(private, "tor"),
		torrc:   filepath.Join(private, "torrc"),
		log:     filepath.Join(private, "socks-bridge.log"),
		bridges: filepath.Join(private, "bridges.txt"),
		sent:    filepath.Join(private, "bridges-sent.txt"),
		tuning:  filepath.Join(private, "settings.txt"),
	}, nil
}
