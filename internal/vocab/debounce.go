package vocab

import (
	"sync"
	"time"
)

// Timer is what AfterFunc returns (time.Timer, or a test's fake).
type Timer interface{ Stop() bool }

// Debouncer runs fn(key) once a key has been quiet for Delay: a burst of
// triggers for one key (a channel created, then its first turn) gives one
// run, Delay after the last of them. Keys are independent. A key
// triggered while its run is in progress runs again after it.
type Debouncer struct {
	Delay time.Duration
	// AfterFunc schedules f (time.AfterFunc unless a test sets it).
	AfterFunc func(time.Duration, func()) Timer

	fn      func(key string)
	mu      sync.Mutex
	timers  map[string]Timer
	gen     map[string]int
	stopped bool
	running sync.WaitGroup
}

// NewDebouncer makes a debouncer that runs fn.
func NewDebouncer(delay time.Duration, fn func(key string)) *Debouncer {
	return &Debouncer{Delay: delay, fn: fn, timers: map[string]Timer{}, gen: map[string]int{},
		AfterFunc: func(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }}
}

// Trigger (re)starts key's quiet period.
func (d *Debouncer) Trigger(key string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return
	}
	if t := d.timers[key]; t != nil && t.Stop() {
		d.running.Done() // that run will never happen
	}
	d.gen[key]++
	g := d.gen[key]
	d.running.Add(1)
	d.timers[key] = d.AfterFunc(d.Delay, func() {
		defer d.running.Done()
		d.mu.Lock()
		current := !d.stopped && d.gen[key] == g
		if current {
			delete(d.timers, key)
		}
		d.mu.Unlock()
		if current {
			d.fn(key)
		}
	})
}

// Pending says whether key has a run waiting.
func (d *Debouncer) Pending(key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.timers[key] != nil
}

// Stop cancels every waiting run and waits for those in progress; later
// triggers do nothing.
func (d *Debouncer) Stop() {
	d.mu.Lock()
	d.stopped = true
	for k, t := range d.timers {
		if t.Stop() {
			d.running.Done() // it will never run
		}
		delete(d.timers, k)
	}
	d.mu.Unlock()
	d.running.Wait()
}
