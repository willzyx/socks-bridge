package bridgelist

import (
	"testing"
	"time"
)

func TestWatch(t *testing.T) {
	now := day
	var fresh time.Time // there is no list yet
	w := Watch{Schedule: DefaultSchedule}
	// pass calls Next for the time d and returns when it said anything but Nothing.
	pass := func(connected bool, d time.Duration) (at []time.Duration, steps []Step) {
		for passed := Tick; passed <= d; passed += Tick {
			now = now.Add(Tick)
			if s := w.Next(connected, fresh, now); s != Nothing {
				at, steps = append(at, passed), append(steps, s)
			}
		}
		return
	}
	expect := func(name string, connected bool, d time.Duration, step Step, want ...time.Duration) {
		t.Helper()
		at, steps := pass(connected, d)
		if len(at) != len(want) {
			t.Fatalf("%s: %v at %v, want at %v", name, steps, at, want)
		}
		for i := range at {
			if at[i] != want[i] || steps[i] != step {
				t.Fatalf("%s: %v at %v, want %v at %v", name, steps, at, step, want)
			}
		}
	}

	expect("no connection for 14 minutes", false, 14*time.Minute, AskOwner)
	expect("connected for a moment", true, Tick, Nothing)
	expect("counting starts again", false, 14*time.Minute, AskOwner)
	expect("15 minutes, then every 15", false, 31*time.Minute, AskOwner, time.Minute, 16*time.Minute, 31*time.Minute)

	expect("just connected", true, 9*time.Minute, GetFresh)
	expect("10 minutes", true, time.Minute, GetFresh, time.Minute)
	w.Failed()
	expect("a failure", true, 61*time.Minute, GetFresh, 60*time.Minute, 60*time.Minute+Tick, 60*time.Minute+2*Tick,
		60*time.Minute+3*Tick, 60*time.Minute+4*Tick, 60*time.Minute+5*Tick, 61*time.Minute)

	fresh = now
	expect("while there is a connection, the owner is not asked", true, 24*time.Hour-Tick, GetFresh)
	expect("a day later", true, Tick, GetFresh, Tick)
	fresh = now
	expect("the connection is lost", false, 15*time.Minute, AskOwner, 15*time.Minute)

	// After a night of sleep the clock jumps, but there has been no time to connect yet.
	now = now.Add(10 * time.Hour)
	expect("after sleep", false, 14*time.Minute, AskOwner)
}
