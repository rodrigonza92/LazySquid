package app

import (
	"sync"
	"time"
)

// fakeClock is a Clock used in tests. It tracks a virtual "now" that Sleep
// advances synchronously — no real goroutines or timer dispatch, so tests
// drive timer expiry deterministically without any flaky real-time wait
// (testing/fake-clock-seam).
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

// newFakeClock returns a fakeClock seeded with the real current time. Tests
// then derive expiresAt values from clock.Now() so the re-arm math matches.
func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Now()}
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Sleep advances the virtual clock by d and returns immediately. This is what
// makes re-arm timer commands synchronous under test: the closure calls
// clock.Sleep(d) (virtual advance), then proceeds to RemoveIP and returns the
// UnblockResultMsg in the same goroutine, with no scheduler dependency.
func (f *fakeClock) Sleep(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}
