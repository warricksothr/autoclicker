// Package clicker holds the shared state (targets, defaults, enabled flag,
// cycle count) and runs the click loop. The hotkey handlers and the control
// window both mutate the same Clicker.
package clicker

import (
	"context"
	"fmt"
	"image"
	"sync"
	"sync/atomic"
	"time"

	"github.com/warricksothr/autoclicker/internal/mouse"
)

// pollInterval bounds how long a disable/quit can go unnoticed mid-sleep.
const pollInterval = 50 * time.Millisecond

// Target is one click location with its own timing. IDs are stable for the
// life of the process so UI rows keep their identity when other targets are
// removed.
type Target struct {
	ID       int
	Pos      image.Point
	Interval time.Duration // delay between clicks at this position (not after the last)
	Clicks   int           // clicks at this position per cycle, >= 1
	Wait     time.Duration // delay before moving to the next target
}

// Defaults seeds the timing fields of newly added targets.
type Defaults struct {
	Interval time.Duration
	Clicks   int
	Wait     time.Duration
}

type Clicker struct {
	enabled   atomic.Bool
	maxCycles int

	mu       sync.Mutex
	targets  []Target
	defaults Defaults
	nextID   int
	cycles   int

	notify atomic.Value // func(), called after every state change
}

func New(interval time.Duration, maxCycles int, positions []image.Point) *Clicker {
	c := &Clicker{
		maxCycles: maxCycles,
		defaults:  Defaults{Interval: interval, Clicks: 1, Wait: 0},
	}
	c.notify.Store(func() {})
	for _, p := range positions {
		c.AddTarget(p)
	}
	return c
}

// SetNotify registers a callback invoked after every state change; the UI
// uses it to trigger a redraw.
func (c *Clicker) SetNotify(fn func()) { c.notify.Store(fn) }

func (c *Clicker) changed() { c.notify.Load().(func())() }

func (c *Clicker) Defaults() Defaults {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.defaults
}

func (c *Clicker) SetDefaultInterval(d time.Duration) {
	c.mu.Lock()
	c.defaults.Interval = d
	c.mu.Unlock()
	c.changed()
}

func (c *Clicker) SetDefaultClicks(n int) {
	c.mu.Lock()
	c.defaults.Clicks = max(1, n)
	c.mu.Unlock()
	c.changed()
}

func (c *Clicker) SetDefaultWait(d time.Duration) {
	c.mu.Lock()
	c.defaults.Wait = d
	c.mu.Unlock()
	c.changed()
}

func (c *Clicker) Enabled() bool { return c.enabled.Load() }

// SetEnabled turns clicking on or off. Enabling restarts the cycle count, so
// after an -iterations limit auto-disables, re-enabling runs N more cycles.
func (c *Clicker) SetEnabled(on bool) {
	if on {
		c.mu.Lock()
		c.cycles = 0
		c.mu.Unlock()
	}
	c.enabled.Store(on)
	c.changed()
}

// Toggle flips the enabled flag and reports the new state.
func (c *Clicker) Toggle() bool {
	on := !c.enabled.Load()
	c.SetEnabled(on)
	return on
}

func (c *Clicker) Targets() []Target {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Target, len(c.targets))
	copy(out, c.targets)
	return out
}

func (c *Clicker) target(i int) (Target, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i < 0 || i >= len(c.targets) {
		return Target{}, false
	}
	return c.targets[i], true
}

func (c *Clicker) targetCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.targets)
}

// AddTarget appends a target at p with the current defaults and returns its
// 1-based position in the list.
func (c *Clicker) AddTarget(p image.Point) int {
	c.mu.Lock()
	c.nextID++
	c.targets = append(c.targets, Target{
		ID:       c.nextID,
		Pos:      p,
		Interval: c.defaults.Interval,
		Clicks:   c.defaults.Clicks,
		Wait:     c.defaults.Wait,
	})
	n := len(c.targets)
	c.mu.Unlock()
	c.changed()
	return n
}

func (c *Clicker) updateTarget(id int, fn func(*Target)) {
	c.mu.Lock()
	for i := range c.targets {
		if c.targets[i].ID == id {
			fn(&c.targets[i])
			break
		}
	}
	c.mu.Unlock()
	c.changed()
}

func (c *Clicker) SetTargetInterval(id int, d time.Duration) {
	c.updateTarget(id, func(t *Target) { t.Interval = d })
}

func (c *Clicker) SetTargetClicks(id, n int) {
	c.updateTarget(id, func(t *Target) { t.Clicks = max(1, n) })
}

func (c *Clicker) SetTargetWait(id int, d time.Duration) {
	c.updateTarget(id, func(t *Target) { t.Wait = d })
}

func (c *Clicker) RemoveTarget(id int) {
	c.mu.Lock()
	for i := range c.targets {
		if c.targets[i].ID == id {
			c.targets = append(c.targets[:i], c.targets[i+1:]...)
			break
		}
	}
	c.mu.Unlock()
	c.changed()
}

func (c *Clicker) Clear() {
	c.mu.Lock()
	c.targets = nil
	c.mu.Unlock()
	c.changed()
}

func (c *Clicker) Cycles() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cycles
}

func (c *Clicker) MaxCycles() int { return c.maxCycles }

// CaptureCursor appends the current cursor position as a target and returns
// it with its 1-based index.
func (c *Clicker) CaptureCursor() (image.Point, int, error) {
	p, err := mouse.Position()
	if err != nil {
		return image.Point{}, 0, err
	}
	return p, c.AddTarget(p), nil
}

// Run drives the click loop until ctx is canceled. It clicks only while
// enabled with at least one target. Per target: move, click t.Clicks times
// with t.Interval between clicks (none after the last — the gap to the next
// target is t.Wait alone). Targets are read live by index, so a Clear or
// Remove takes effect mid-pass. Reaching the -iterations limit turns
// clicking back off rather than exiting, so the controls stay usable.
func (c *Clicker) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if !c.enabled.Load() || c.targetCount() == 0 {
			sleep(ctx, pollInterval)
			continue
		}
		interrupted := false
		clicked := 0
		slept := false
		for i := 0; !interrupted; i++ {
			t, ok := c.target(i)
			if !ok {
				break
			}
			for j := 0; j < t.Clicks; j++ {
				if !c.active(ctx) {
					interrupted = true
					break
				}
				if err := clickAt(t.Pos); err != nil {
					fmt.Println("click error:", err)
				}
				clicked++
				if j < t.Clicks-1 {
					slept = slept || t.Interval > 0
					if !c.pause(ctx, t.Interval) {
						interrupted = true
						break
					}
				}
			}
			if !interrupted {
				slept = slept || t.Wait > 0
				if !c.pause(ctx, t.Wait) {
					interrupted = true
				}
			}
		}
		if interrupted || clicked == 0 {
			continue
		}
		// A pass with every interval and wait at zero would otherwise spin
		// the CPU and click faster than F8 could plausibly stop it; floor
		// the cycle rate instead.
		if !slept {
			sleep(ctx, pollInterval)
		}
		c.mu.Lock()
		c.cycles++
		n := c.cycles
		done := c.maxCycles > 0 && c.cycles >= c.maxCycles
		c.mu.Unlock()
		if done {
			c.enabled.Store(false)
			fmt.Printf("completed %d cycle(s); clicking disabled (F8 or Start to run again)\n", n)
		}
		c.changed()
	}
}

func clickAt(p image.Point) error {
	if err := mouse.Move(p); err != nil {
		return err
	}
	return mouse.Click()
}

func (c *Clicker) active(ctx context.Context) bool {
	return ctx.Err() == nil && c.enabled.Load()
}

// pause waits d in pollInterval slices so that toggling off or quitting takes
// effect promptly. It reports whether the full duration elapsed with clicking
// still enabled.
func (c *Clicker) pause(ctx context.Context, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if !c.active(ctx) {
			return false
		}
		step := time.Until(deadline)
		if step > pollInterval {
			step = pollInterval
		}
		sleep(ctx, step)
	}
	return c.active(ctx)
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
