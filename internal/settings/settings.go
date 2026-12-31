// Package settings reads the optional file that changes the delays of the service.
//
// Nobody needs it in normal use. It is for testing on a real Windows: the same program that is given to people can be
// checked in minutes instead of hours, and there is no need to build another one with different numbers.
package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"socks-bridge/internal/bridgelist"
	"socks-bridge/internal/tor"
)

// Settings is everything the file can change.
type Settings struct {
	BridgesPeriod time.Duration // how often to look for a new list of bridges from the owner while everything works
	BridgesHurry  time.Duration // the same while there is no connection
	BridgeSources []string      // where to download the list from
	Timing        tor.Timing

	Changed []string // what the file has changed, for the log
}

const sourceName = "bridge_source"

// Default returns the settings that are used without the file.
func Default() Settings {
	return Settings{
		BridgesPeriod: 6 * time.Hour,
		BridgesHurry:  15 * time.Minute,
		BridgeSources: bridgelist.Sources,
		Timing:        tor.DefaultTiming,
	}
}

// delays returns the names that delays have in the file.
func (s *Settings) delays() map[string]*time.Duration {
	return map[string]*time.Duration{
		"bridges_period":  &s.BridgesPeriod,
		"bridges_hurry":   &s.BridgesHurry,
		"publish_expires": &s.Timing.PublishExpires,
		"lost_after":      &s.Timing.LostAfter,
		"doubt_after":     &s.Timing.DoubtAfter,
		"silent_after":    &s.Timing.SilentAfter,
		"stuck_after":     &s.Timing.StuckAfter,
		"recover_after":   &s.Timing.RecoverAfter,
		"alive_settle":    &s.Timing.AliveSettle,
	}
}

// Load reads the file. A missing file is not an error. If there is an error, the default settings are returned:
// a mistake in a file for testing must not stop the service.
func Load(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	s, err := parse(string(data))
	if err != nil {
		return Default(), err
	}
	return s, nil
}

// parse reads lines like "recover_after = 30s". Several bridge_source lines make a list.
func parse(text string) (Settings, error) {
	s := Default()
	delays := s.delays()
	var sources []string
	// Windows programs like to put this mark at the beginning of a file.
	for line := range strings.Lines(strings.TrimPrefix(text, "\ufeff")) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, _ := strings.Cut(line, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if name == sourceName {
			if u, err := url.Parse(value); err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
				return s, fmt.Errorf("%s: %q is not a web address", name, value)
			}
			sources = append(sources, value)
		} else if delay := delays[name]; delay != nil {
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 {
				return s, fmt.Errorf("%s: %q is not a delay like 30s or 5m", name, value)
			}
			*delay = d
		} else {
			return s, fmt.Errorf("unknown setting %q, there are only %s, %s", name, sourceName,
				strings.Join(slices.Sorted(maps.Keys(delays)), ", "))
		}
		s.Changed = append(s.Changed, name+"="+value)
	}
	if sources != nil {
		s.BridgeSources = sources
	}
	return s, nil
}
