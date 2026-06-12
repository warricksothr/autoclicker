//go:build windows

// Package mouse wraps the three user32 calls needed to move the cursor and
// synthesize left clicks. All coordinates are virtual-screen pixels — the
// same space GetCursorPos reports — so captured positions replay exactly
// across multi-monitor and DPI setups.
package mouse

import (
	"fmt"
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	procGetCursorPos = user32.NewProc("GetCursorPos")
	procSetCursorPos = user32.NewProc("SetCursorPos")
	procSendInput    = user32.NewProc("SendInput")
)

const (
	inputMouse          = 0
	mouseEventfLeftDown = 0x0002
	mouseEventfLeftUp   = 0x0004
)

// mouseInput mirrors MOUSEINPUT. input mirrors INPUT restricted to the mouse
// arm of its union; the blank field reproduces the 4-byte padding that aligns
// the union to 8 bytes on x64, keeping unsafe.Sizeof(input{}) == 40.
type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type input struct {
	typ uint32
	_   uint32
	mi  mouseInput
}

// Position returns the cursor position in virtual-screen coordinates.
func Position() (image.Point, error) {
	var p struct{ x, y int32 }
	r, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	if r == 0 {
		return image.Point{}, fmt.Errorf("GetCursorPos: %w", err)
	}
	return image.Pt(int(p.x), int(p.y)), nil
}

// Move places the cursor at p.
func Move(p image.Point) error {
	r, _, err := procSetCursorPos.Call(uintptr(p.X), uintptr(p.Y))
	if r == 0 {
		return fmt.Errorf("SetCursorPos(%d,%d): %w", p.X, p.Y, err)
	}
	return nil
}

// Click sends a left-button down/up pair at the current cursor position.
// No MOVE/ABSOLUTE flags: position the cursor with Move first, which avoids
// SendInput's 0-65535 normalized coordinate space entirely.
func Click() error {
	events := [2]input{
		{typ: inputMouse, mi: mouseInput{dwFlags: mouseEventfLeftDown}},
		{typ: inputMouse, mi: mouseInput{dwFlags: mouseEventfLeftUp}},
	}
	n, _, err := procSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		unsafe.Sizeof(events[0]),
	)
	if n != uintptr(len(events)) {
		return fmt.Errorf("SendInput: %w", err)
	}
	return nil
}
