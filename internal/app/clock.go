package app

import "time"

// Clock is the seam through which the app reads the current time and sleeps.
// Production uses realClock (system clock); tests inject a fakeClock that
// advances virtual time synchronously so timer-based commands can be driven
// deterministically without real waits (testing/fake-clock-seam).
type Clock interface {
	Now() time.Time
	Sleep(d time.Duration)
}

// realClock is the default Clock backed by the system clock.
type realClock struct{}

func (realClock) Now() time.Time        { return time.Now() }
func (realClock) Sleep(d time.Duration) { time.Sleep(d) }

// newClock returns the production clock. Tests override the Model.clock field
// after construction with their own Clock implementation.
func newClock() Clock { return realClock{} }
