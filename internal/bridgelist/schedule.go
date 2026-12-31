package bridgelist

import "time"

// Schedule tells when to look for new bridges.
type Schedule struct {
	// How long the connection must work before looking for fresh bridges: right after the start there is enough to do.
	FreshAfter time.Duration
	// How often to look for fresh bridges, and how soon to try again after a failure.
	FreshPeriod time.Duration
	FreshRetry  time.Duration
	// How long to do without a connection before asking for the owner's list, and how often to ask again. By this time
	// Tor has already been started anew with all the bridges the program has found itself, and that has not helped.
	OwnerAfter time.Duration
}

// DefaultSchedule is what everyone uses. Other values are only for testing.
var DefaultSchedule = Schedule{
	FreshAfter:  10 * time.Minute,
	FreshPeriod: 24 * time.Hour,
	FreshRetry:  time.Hour,
	OwnerAfter:  15 * time.Minute,
}

// Step is what to do now.
type Step int

const (
	Nothing  Step = iota
	GetFresh      // find new bridges through Tor
	AskOwner      // download the list from the owner
)

// Tick is how often to call Next.
const Tick = 10 * time.Second

// Watch follows the connection and decides what to do according to Schedule.
//
// It counts the calls instead of looking at the clock. Otherwise after a night of sleep it would seem that there has been
// no connection for many hours, although Tor has had no time yet to connect.
type Watch struct {
	Schedule
	online  time.Duration // how long there has been a connection
	offline time.Duration // how long there has been none
	pause   time.Duration // how long not to look for fresh bridges
}

// Next must be called every Tick. The date is that of the last list of fresh bridges.
func (w *Watch) Next(connected bool, fresh, now time.Time) Step {
	w.pause = max(w.pause-Tick, 0)
	if !connected {
		w.online = 0
		w.offline += Tick
		if w.offline < w.OwnerAfter {
			return Nothing
		}
		w.offline = 0
		return AskOwner
	}
	w.offline = 0
	w.online += Tick
	if w.online < w.FreshAfter || w.pause > 0 || now.Sub(fresh) < w.FreshPeriod {
		return Nothing
	}
	return GetFresh
}

// Failed records that no fresh bridges were found.
func (w *Watch) Failed() { w.pause = w.FreshRetry }
