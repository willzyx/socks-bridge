// Package status describes the file through which the service tells the window its address and state.
package status

import (
	"encoding/json"
	"os"
	"time"

	"socks-bridge/internal/tor"
)

const (
	// Period is how often the service updates the file even if nothing has changed.
	Period = time.Minute
	// After this time the record is considered stale.
	expires = 3 * Period
)

// Status is the contents of the file. All users of the computer can see it, it must not contain secrets.
type Status struct {
	Version  string    `json:"version"`
	Address  string    `json:"address"`
	Port     int       `json:"port"`
	Phase    tor.Phase `json:"phase"`
	Progress int       `json:"progress"`
	Warning  string    `json:"warning,omitempty"`
	Open     int64     `json:"open"`  // open connections to sites
	Bytes    int64     `json:"bytes"` // passed in both directions since the service started
	Updated  time.Time `json:"updated"`
}

// Same compares everything except the update time.
func (s Status) Same(other Status) bool {
	s.Updated = other.Updated
	return s == other
}

// Write replaces the whole file, so that the window does not read it half-written.
func (s Status) Write(path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Read reads a file written by Write.
func Read(path string) (Status, error) {
	var s Status
	data, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(data, &s)
}
