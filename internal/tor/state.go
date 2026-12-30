package tor

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Phase shows how ready Tor is to accept connections.
type Phase string

const (
	Connecting Phase = "connecting" // connecting to the Tor network
	Publishing Phase = "publishing" // connected, but the address is not published yet
	Ready      Phase = "ready"      // the address is published, ready for connections
)

const (
	// Tor republishes the address every 1-2 hours. If that has not happened for a long time, there is no connection.
	publishExpires = 2*time.Hour + 15*time.Minute
	// How long to wait for any progress before restarting Tor.
	stuckAfter = 30 * time.Minute
	// At this percentage Tor has connected to some bridge for the first time (handshake_done).
	bridgeConnected = 15
	// How long to wait for the other bridges after that.
	aliveSettle = time.Minute
)

// State is a snapshot of the state.
type State struct {
	Phase    Phase
	Progress int    // connection percentage
	Warning  string // last Tor warning since the start
}

// Tracker follows the state through Tor's log.
type Tracker struct {
	mu        sync.Mutex
	progress  int
	published time.Time
	moved     time.Time // when the connection last progressed
	warning   string
	previous  string // previous log line without the time

	known     map[string]bool // fingerprints of the bridges Tor has a descriptor for: a new one or a cached one
	connected time.Time       // when the first bridge responded
}

var (
	logLine      = regexp.MustCompile(`^\w{3} \d{2} [\d:.]+ \[(\w+)\] (.*)$`)
	bootstrapped = regexp.MustCompile(`^Bootstrapped (\d+)%`)
	bridgeKnown  = regexp.MustCompile(`^new bridge descriptor .*\((?:fresh|cached)\): \$([0-9A-F]{40})`)
)

const uploaded = "Uploading hidden service descriptor: finished with status 200"

// Tor writes these warnings on every start, they have nothing to do with the connection.
var harmless = regexp.MustCompile(`^(Your log may contain sensitive information|Path for GeoIP)`)

// Reset is called on every start of Tor.
func (t *Tracker) Reset(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.progress, t.published, t.moved, t.warning, t.previous = 0, time.Time{}, now, "", ""
	t.known, t.connected = map[string]bool{}, time.Time{}
}

// Line processes a log line and tells whether it is worth keeping.
func (t *Tracker) Line(line string, now time.Time) (keep bool) {
	m := logLine.FindStringSubmatch(line)
	if m == nil {
		return true
	}
	level, text := m[1], m[2]

	t.mu.Lock()
	defer t.mu.Unlock()
	if p := bootstrapped.FindStringSubmatch(text); p != nil {
		if n, err := strconv.Atoi(p[1]); err == nil && n > t.progress {
			t.progress, t.moved = n, now
		}
		if t.connected.IsZero() && t.progress >= bridgeConnected {
			t.connected = now
		}
	}
	if b := bridgeKnown.FindStringSubmatch(text); b != nil {
		t.known[b[1]] = true
	}
	if strings.Contains(text, uploaded) {
		t.published, t.moved = now, now
	}
	if (level == "warn" || level == "err") && !harmless.MatchString(text) {
		t.warning = text
	}
	if level == "info" || level == "debug" {
		return false
	}
	// While bridges do not respond, Tor repeats the same thing dozens of times per second.
	repeated := text == t.previous
	t.previous = text
	return !repeated
}

// Warn records a warning that is not from Tor's log.
func (t *Tracker) Warn(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.warning = text
}

// State returns the state at the moment now.
func (t *Tracker) State(now time.Time) State {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := State{Phase: Connecting, Progress: t.progress, Warning: t.warning}
	switch {
	case t.progress < 100:
	case t.fresh(now):
		s.Phase = Ready
	default:
		s.Phase = Publishing
	}
	return s
}

// Alive returns bridges without those that have never responded, if it is time to do without them,
// otherwise nil. Tor does not build circuits until it gets the descriptors of its primary bridges, and with
// several of them blocked it may wait forever even though a working one is available. Bridges that responded
// before but are silent now do not get in the way: their descriptors are saved, and Tor picks others instead.
func (t *Tracker) Alive(bridges []string, now time.Time) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fresh(now) || t.connected.IsZero() || now.Sub(t.connected) < aliveSettle {
		return nil
	}
	alive := slices.DeleteFunc(slices.Clone(bridges), func(b string) bool {
		return !t.known[strings.ToUpper(strings.Fields(b)[2])]
	})
	if len(alive) == 0 || len(alive) == len(bridges) {
		return nil
	}
	return alive
}

// Stuck reports that Tor has made no progress for a long time and should be restarted.
func (t *Tracker) Stuck(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return !t.fresh(now) && now.Sub(t.moved) > stuckAfter
}

func (t *Tracker) fresh(now time.Time) bool {
	return !t.published.IsZero() && now.Sub(t.published) < publishExpires
}
