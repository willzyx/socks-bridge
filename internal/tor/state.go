package tor

import (
	"regexp"
	"slices"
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
	Lost       Phase = "lost"       // was ready, but the connection is gone
)

// Timing holds the delays by which Tracker decides what is going on with Tor.
type Timing struct {
	// Tor republishes the address every 1-2 hours. If that has not happened for a long time, the address may not work.
	PublishExpires time.Duration
	// How long to do without circuits before saying that the connection is lost: Tor may be just replacing them.
	LostAfter time.Duration
	// After such a silence it is unclear whether the connection is alive. Usually something arrives every few
	// seconds even without clients: bridges send padding.
	DoubtAfter time.Duration
	// After such a silence circuits do not count, even if Tor considers them ready. Snowflake keeps a dead
	// connection open for 20 minutes, and all that time Tor suspects nothing.
	SilentAfter time.Duration
	// How long to wait for any progress before restarting Tor.
	StuckAfter time.Duration
	// The same after the connection is lost. Tor tries a bridge that stopped responding again only after 10 minutes
	// or more, even if the network was gone for a minute. A restarted Tor tries at once and connects in under a minute.
	RecoverAfter time.Duration
	// How long to wait for the other bridges after the first one has responded.
	AliveSettle time.Duration
}

// DefaultTiming is what everyone uses. Other values are only for testing.
var DefaultTiming = Timing{
	PublishExpires: 2*time.Hour + 15*time.Minute,
	LostAfter:      time.Minute,
	DoubtAfter:     30 * time.Second,
	SilentAfter:    time.Minute,
	StuckAfter:     30 * time.Minute,
	RecoverAfter:   5 * time.Minute,
	AliveSettle:    time.Minute,
}

const (
	// Everything that comes from bridges consists of cells, and they are not smaller than this. Less than that is
	// lyrebird itself refusing to connect: Tor counts these bytes too, and they come even without a network.
	cellSize = 512
	// At this percentage Tor has connected to some bridge for the first time (handshake_done).
	bridgeConnected = 15
)

// State is a snapshot of the state.
type State struct {
	Phase    Phase
	Progress int    // connection percentage
	Warning  string // last Tor warning since the start
}

// Report is what Tor replies about itself.
type Report struct {
	Progress int   // connection percentage
	Circuit  bool  // there is a circuit that accepts clients
	Live     bool  // Tor itself has not noticed that the network is gone. It notices only when it needs a new circuit
	Received int64 // bytes received from bridges since the start
}

// Tracker follows the state of Tor. All decisions are based on the replies of the control port,
// the log is only a source of warnings for people.
type Tracker struct {
	timing Timing

	mu        sync.Mutex
	progress  int
	published time.Time
	received  int64
	heard     time.Time // when something last arrived from bridges
	doubted   time.Time // when Doubtful last said yes
	circuit   bool
	reachable time.Time // when there was last a live circuit that accepts clients
	moved     time.Time // when the connection last progressed or worked
	warning   string
	previous  string // previous log line without the time

	known     map[string]bool // fingerprints of the bridges Tor has a descriptor for: a new one or a cached one
	connected time.Time       // when the first bridge responded
}

// NewTracker returns a tracker for a Tor that has not been started yet.
func NewTracker(timing Timing) *Tracker { return &Tracker{timing: timing} }

var logLine = regexp.MustCompile(`^\w{3} \d{2} [\d:.]+ \[(\w+)\] (.*)$`)

// Tor writes this warning on every start, it has nothing to do with the connection.
var harmless = regexp.MustCompile(`^Path for GeoIP`)

// Reset is called on every start of Tor.
func (t *Tracker) Reset(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.progress, t.published, t.reachable, t.moved = 0, time.Time{}, time.Time{}, now
	t.received, t.heard, t.doubted, t.circuit = 0, now, now, false
	t.warning, t.previous = "", ""
	t.known, t.connected = map[string]bool{}, time.Time{}
}

// Line processes a log line and tells whether it is worth keeping.
func (t *Tracker) Line(line string) (keep bool) {
	m := logLine.FindStringSubmatch(line)
	if m == nil {
		return true
	}
	level, text := m[1], m[2]

	t.mu.Lock()
	defer t.mu.Unlock()
	if (level == "warn" || level == "err") && !harmless.MatchString(text) {
		t.warning = text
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

// Seen records what Tor replied.
func (t *Tracker) Seen(r Report, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if r.Progress > t.progress {
		t.progress, t.moved = r.Progress, now
	}
	if r.Received >= t.received+cellSize {
		t.heard = now
	}
	t.received, t.circuit = r.Received, r.Circuit
	if t.connected.IsZero() && t.progress >= bridgeConnected {
		t.connected = now
	}
	if r.Circuit && r.Live && now.Sub(t.heard) <= t.timing.SilentAfter {
		t.reachable = now
		// Circuits without a published address are of no use to anyone, so they are not progress.
		if t.fresh(now) {
			t.moved = now
		}
	}
}

// Doubtful tells whether it is time to check a connection that has been silent for a while.
func (t *Tracker) Doubtful(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	// Without circuits there is nothing to doubt: the connection is certainly gone.
	if !t.circuit || now.Sub(t.heard) < t.timing.DoubtAfter || now.Sub(t.doubted) < t.timing.DoubtAfter {
		return false
	}
	t.doubted = now
	return true
}

// Published records that a directory server accepted the address.
func (t *Tracker) Published(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	// Tor publishes the address only when all its circuits are ready.
	t.published, t.reachable, t.moved = now, now, now
}

// Missing returns the fingerprints of the bridges about which Alive needs to know whether they responded.
func (t *Tracker) Missing(bridges []string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.connected.IsZero() || !t.published.IsZero() {
		return nil
	}
	var out []string
	for _, b := range bridges {
		if id := fingerprint(b); !t.known[id] {
			out = append(out, id)
		}
	}
	return out
}

// BridgeKnown records that Tor has a descriptor for the bridge with this fingerprint.
func (t *Tracker) BridgeKnown(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.known[id] = true
}

// Responded returns those of the bridges about which it is known that they have responded since the start or shortly
// before it.
func (t *Tracker) Responded(bridges []string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.responded(bridges)
}

func (t *Tracker) responded(bridges []string) []string {
	return slices.DeleteFunc(slices.Clone(bridges), func(b string) bool { return !t.known[fingerprint(b)] })
}

// State returns the state at the moment now.
func (t *Tracker) State(now time.Time) State {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := State{Phase: Connecting, Progress: t.progress, Warning: t.warning}
	online := !t.reachable.IsZero() && now.Sub(t.reachable) <= t.timing.LostAfter
	switch {
	case t.progress < 100:
	case t.fresh(now) && online:
		s.Phase = Ready
	case !t.published.IsZero() && !online:
		s.Phase = Lost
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
	if !t.published.IsZero() || t.connected.IsZero() || now.Sub(t.connected) < t.timing.AliveSettle {
		return nil
	}
	alive := t.responded(bridges)
	if len(alive) == 0 || len(alive) == len(bridges) {
		return nil
	}
	return alive
}

// Stuck reports that Tor has made no progress for a long time and should be restarted.
func (t *Tracker) Stuck(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	limit := t.timing.StuckAfter
	if !t.published.IsZero() {
		limit = t.timing.RecoverAfter
	}
	return now.Sub(t.moved) > limit
}

func (t *Tracker) fresh(now time.Time) bool {
	return !t.published.IsZero() && now.Sub(t.published) < t.timing.PublishExpires
}

// fingerprint returns the fingerprint of a bridge from ParseBridges.
func fingerprint(bridge string) string { return strings.ToUpper(strings.Fields(bridge)[2]) }
