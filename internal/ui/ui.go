// Package ui implements the Gio control window: target list with per-target
// timing fields and removal, new-target defaults, Start/Stop, Clear all, and
// a countdown capture button (click, hover the target, position is grabbed
// when the countdown ends — so F9 is optional).
package ui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/font/gofont"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/warricksothr/autoclicker/internal/clicker"
)

// captureDelay is the countdown (seconds) between pressing the capture
// button and grabbing the cursor position.
const captureDelay = 3

// field is a single-line editor with two commit modes: live (defaults row)
// and deferred (per-target rows).
type field struct {
	ed      widget.Editor
	last    string // last committed text
	focused bool   // focus state last frame (deferred mode)
	bad     bool   // live mode: current text does not parse — red border
	dirty   bool   // deferred mode: text not yet committed — amber border
}

func newField(initial string) *field {
	f := &field{last: initial}
	f.ed.SingleLine = true
	f.ed.Submit = true
	f.ed.SetText(initial)
	return f
}

// live commits the current text whenever it parses. Used for the defaults
// row so a capture (F9 included) always sees what's in the boxes even if the
// user typed and switched straight to the game without pressing Enter.
func (f *field) live(gtx layout.Context, commit func(string) bool) {
	for {
		if _, ok := f.ed.Update(gtx); !ok {
			break
		}
	}
	s := strings.TrimSpace(f.ed.Text())
	if s == f.last {
		f.bad = false
		return
	}
	if commit(s) {
		f.last = s
		f.bad = false
	} else {
		f.bad = true
	}
}

// deferred commits on Enter or focus loss; invalid input reverts to the last
// committed value. Used for per-target fields so the running click loop can
// never latch onto a half-typed value (e.g. "500m" = 500 minutes while
// typing "500ms").
func (f *field) deferred(gtx layout.Context, commit func(string) bool) {
	apply := func(text string) {
		s := strings.TrimSpace(text)
		if s == f.last {
			return
		}
		if commit(s) {
			f.last = s
		} else {
			f.ed.SetText(f.last)
		}
	}
	for {
		ev, ok := f.ed.Update(gtx)
		if !ok {
			break
		}
		if se, submitted := ev.(widget.SubmitEvent); submitted {
			apply(se.Text)
		}
	}
	focused := gtx.Focused(&f.ed)
	if f.focused && !focused {
		apply(f.ed.Text())
	}
	f.focused = focused
	f.dirty = strings.TrimSpace(f.ed.Text()) != f.last
}

// targetRow holds the per-target widgets, keyed by Target.ID so editors keep
// their content when a target above them is removed.
type targetRow struct {
	remove   widget.Clickable
	interval *field
	clicks   *field
	wait     *field
}

type UI struct {
	w  *app.Window
	c  *clicker.Clicker
	th *material.Theme

	startStop widget.Clickable
	capture   widget.Clickable
	clearAll  widget.Clickable
	list      widget.List
	rows      map[int]*targetRow

	defInterval *field
	defClicks   *field
	defWait     *field

	countdown atomic.Int32 // seconds left in a capture countdown, 0 = idle
}

func New(c *clicker.Clicker) *UI {
	u := &UI{c: c, th: material.NewTheme(), rows: map[int]*targetRow{}}
	u.th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	u.list.Axis = layout.Vertical
	d := c.Defaults()
	u.defInterval = newField(d.Interval.String())
	u.defClicks = newField(strconv.Itoa(d.Clicks))
	u.defWait = newField(d.Wait.String())
	u.w = new(app.Window)
	u.w.Option(app.Title("Autoclicker"), app.Size(unit.Dp(480), unit.Dp(600)))
	c.SetNotify(u.w.Invalidate)
	return u
}

// Close asks the window to close, which makes Loop return.
func (u *UI) Close() { u.w.Perform(system.ActionClose) }

// Loop runs the window event loop until the window is closed.
func (u *UI) Loop() error {
	var ops op.Ops
	for {
		switch e := u.w.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			u.layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

func (u *UI) layout(gtx layout.Context) layout.Dimensions {
	u.handleClicks(gtx)
	u.updateDefaults(gtx)
	return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.statusRow),
			layout.Rigid(vspace),
			layout.Rigid(u.defaultsRow),
			layout.Rigid(vspace),
			layout.Rigid(u.actionsRow),
			layout.Rigid(vspace),
			layout.Rigid(material.Body1(u.th, "Targets  (fields apply on Enter or click-away; invalid reverts)").Layout),
			layout.Flexed(1, u.targetList),
			layout.Rigid(material.Caption(u.th, "Global hotkeys: F8 start/stop · F9 capture · F10 clear").Layout),
		)
	})
}

func (u *UI) handleClicks(gtx layout.Context) {
	if u.startStop.Clicked(gtx) {
		if u.c.Toggle() {
			fmt.Println("clicking ON (button)")
		} else {
			fmt.Println("clicking OFF (button)")
		}
	}
	if u.capture.Clicked(gtx) {
		u.startCapture()
	}
	if u.clearAll.Clicked(gtx) {
		u.c.Clear()
		fmt.Println("target list cleared (button)")
	}
}

func (u *UI) updateDefaults(gtx layout.Context) {
	u.defInterval.live(gtx, func(s string) bool {
		d, err := time.ParseDuration(s)
		if err != nil || d < 0 {
			return false
		}
		u.c.SetDefaultInterval(d)
		return true
	})
	u.defClicks.live(gtx, func(s string) bool {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return false
		}
		u.c.SetDefaultClicks(n)
		return true
	})
	u.defWait.live(gtx, func(s string) bool {
		d, err := time.ParseDuration(s)
		if err != nil || d < 0 {
			return false
		}
		u.c.SetDefaultWait(d)
		return true
	})
}

// startCapture launches the countdown goroutine; the CAS keeps a second
// press from starting a parallel countdown.
func (u *UI) startCapture() {
	if !u.countdown.CompareAndSwap(0, captureDelay) {
		return
	}
	go func() {
		for u.countdown.Load() > 0 {
			u.w.Invalidate()
			time.Sleep(time.Second)
			u.countdown.Add(-1)
		}
		if p, n, err := u.c.CaptureCursor(); err != nil {
			fmt.Println("capture failed:", err)
		} else {
			fmt.Printf("captured target #%d at (%d, %d) (button)\n", n, p.X, p.Y)
		}
		u.w.Invalidate()
	}()
}

func (u *UI) statusRow(gtx layout.Context) layout.Dimensions {
	status := "OFF"
	btnText := "Start"
	if u.c.Enabled() {
		status = "ON"
		btnText = "Stop"
	}
	cycles := fmt.Sprintf("cycles: %d", u.c.Cycles())
	if max := u.c.MaxCycles(); max > 0 {
		cycles = fmt.Sprintf("cycles: %d/%d", u.c.Cycles(), max)
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
		layout.Rigid(material.H6(u.th, fmt.Sprintf("Clicking: %s  (%s)", status, cycles)).Layout),
		layout.Rigid(material.Button(u.th, &u.startStop, btnText).Layout),
	)
}

func (u *UI) defaultsRow(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(material.Body1(u.th, "New-target defaults  (apply as you type)").Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.timingFields(gtx, u.defInterval, u.defClicks, u.defWait)
		}),
	)
}

// timingFields lays out the interval / clicks / wait editors used by both
// the defaults row and each target row.
func (u *UI) timingFields(gtx layout.Context, interval, clicks, wait *field) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(material.Caption(u.th, "interval ").Layout),
		layout.Rigid(u.fieldBox(interval, "2s", 64)),
		layout.Rigid(hspace),
		layout.Rigid(material.Caption(u.th, "clicks ").Layout),
		layout.Rigid(u.fieldBox(clicks, "1", 36)),
		layout.Rigid(hspace),
		layout.Rigid(material.Caption(u.th, "wait ").Layout),
		layout.Rigid(u.fieldBox(wait, "0s", 64)),
	)
}

func (u *UI) fieldBox(f *field, hint string, width unit.Dp) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Dp(width)
		gtx.Constraints.Max.X = gtx.Dp(width)
		borderColor := color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0xff}
		switch {
		case f.bad:
			borderColor = color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
		case f.dirty:
			borderColor = color.NRGBA{R: 0xc0, G: 0x90, B: 0x00, A: 0xff}
		}
		border := widget.Border{
			Color:        borderColor,
			Width:        unit.Dp(1),
			CornerRadius: unit.Dp(3),
		}
		return border.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(4)).Layout(gtx, material.Editor(u.th, &f.ed, hint).Layout)
		})
	}
}

func (u *UI) actionsRow(gtx layout.Context) layout.Dimensions {
	capText := fmt.Sprintf("Capture target in %ds", captureDelay)
	if n := u.countdown.Load(); n > 0 {
		capText = fmt.Sprintf("Capturing in %d… hover the target!", n)
	}
	return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
		layout.Rigid(material.Button(u.th, &u.capture, capText).Layout),
		layout.Rigid(hspace),
		layout.Rigid(material.Button(u.th, &u.clearAll, "Clear all").Layout),
	)
}

// row returns the widget set for target t, creating it on first sight and
// seeding the editors from the target's current values.
func (u *UI) row(t clicker.Target) *targetRow {
	r, ok := u.rows[t.ID]
	if !ok {
		r = &targetRow{
			interval: newField(t.Interval.String()),
			clicks:   newField(strconv.Itoa(t.Clicks)),
			wait:     newField(t.Wait.String()),
		}
		u.rows[t.ID] = r
	}
	return r
}

func (u *UI) targetList(gtx layout.Context) layout.Dimensions {
	targets := u.c.Targets()
	live := make(map[int]bool, len(targets))
	for _, t := range targets {
		live[t.ID] = true
	}
	for id := range u.rows {
		if !live[id] {
			delete(u.rows, id)
		}
	}
	return material.List(u.th, &u.list).Layout(gtx, len(targets), func(gtx layout.Context, i int) layout.Dimensions {
		t := targets[i]
		r := u.row(t)
		if r.remove.Clicked(gtx) {
			u.c.RemoveTarget(t.ID)
			fmt.Printf("removed target #%d (button)\n", i+1)
		}
		r.interval.deferred(gtx, func(s string) bool {
			d, err := time.ParseDuration(s)
			if err != nil || d < 0 {
				return false
			}
			u.c.SetTargetInterval(t.ID, d)
			return true
		})
		r.clicks.deferred(gtx, func(s string) bool {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 {
				return false
			}
			u.c.SetTargetClicks(t.ID, n)
			return true
		})
		r.wait.deferred(gtx, func(s string) bool {
			d, err := time.ParseDuration(s)
			if err != nil || d < 0 {
				return false
			}
			u.c.SetTargetWait(t.ID, d)
			return true
		})
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
						layout.Rigid(material.Body1(u.th, fmt.Sprintf("%d.  (%d, %d)", i+1, t.Pos.X, t.Pos.Y)).Layout),
						layout.Rigid(material.Button(u.th, &r.remove, "Remove").Layout),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return u.timingFields(gtx, r.interval, r.clicks, r.wait)
					})
				}),
			)
		})
	})
}

func vspace(gtx layout.Context) layout.Dimensions {
	return layout.Spacer{Height: unit.Dp(10)}.Layout(gtx)
}

func hspace(gtx layout.Context) layout.Dimensions {
	return layout.Spacer{Width: unit.Dp(10)}.Layout(gtx)
}
