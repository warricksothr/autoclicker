// Command autoclicker cycles mouse clicks through a list of captured screen
// positions on Windows, controlled by global hotkeys and a small control
// window. See SPEC.md for the design.
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"gioui.org/app"
	"golang.design/x/hotkey"

	"github.com/warricksothr/autoclicker/internal/clicker"
	"github.com/warricksothr/autoclicker/internal/ui"
)

type posFlag []image.Point

func (p *posFlag) String() string {
	parts := make([]string, len(*p))
	for i, pt := range *p {
		parts[i] = fmt.Sprintf("%d,%d", pt.X, pt.Y)
	}
	return strings.Join(parts, " ")
}

func (p *posFlag) Set(s string) error {
	xs, ys, ok := strings.Cut(s, ",")
	if !ok {
		return fmt.Errorf("want x,y (e.g. 800,450), got %q", s)
	}
	x, errX := strconv.Atoi(strings.TrimSpace(xs))
	y, errY := strconv.Atoi(strings.TrimSpace(ys))
	if errX != nil || errY != nil {
		return fmt.Errorf("want integer x,y (e.g. 800,450), got %q", s)
	}
	*p = append(*p, image.Pt(x, y))
	return nil
}

func main() {
	interval := flag.Duration("interval", 2*time.Second, "default delay between clicks at a target for new targets (e.g. 500ms, 2s); per-target in the UI")
	iterations := flag.Int("iterations", 0, "disable clicking after N full cycles through the target list (0 = no limit)")
	noUI := flag.Bool("no-ui", false, "run without the control window (hotkeys + console only)")
	var presets posFlag
	flag.Var(&presets, "pos", "preset target as x,y in virtual-screen pixels (repeatable)")
	flag.Parse()

	if *interval <= 0 {
		fmt.Fprintln(os.Stderr, "-interval must be positive")
		os.Exit(2)
	}
	if *iterations < 0 {
		fmt.Fprintln(os.Stderr, "-iterations must be >= 0")
		os.Exit(2)
	}

	sctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithCancel(sctx)
	defer cancel()

	c := clicker.New(*interval, *iterations, presets)
	banner(c, *iterations, *noUI)

	if err := bindHotkeys(c); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	go c.Run(ctx)

	if *noUI {
		<-ctx.Done()
		fmt.Println("\nshutting down")
		return
	}

	w := ui.New(c)
	go func() {
		<-ctx.Done()
		fmt.Println("\nshutting down")
		w.Close()
		// If the window never opened (Ctrl+C during startup), Close is a
		// no-op and Loop never returns — force the exit after a grace period.
		time.Sleep(2 * time.Second)
		os.Exit(0)
	}()
	go func() {
		if err := w.Loop(); err != nil {
			fmt.Fprintln(os.Stderr, "ui:", err)
		}
		cancel()
		os.Exit(0)
	}()
	app.Main() // owns the main goroutine; never returns
}

func bindHotkeys(c *clicker.Clicker) error {
	bindings := []struct {
		key    hotkey.Key
		name   string
		action func()
	}{
		{hotkey.KeyF8, "F8", func() {
			if c.Toggle() {
				fmt.Println("clicking ON")
			} else {
				fmt.Println("clicking OFF")
			}
		}},
		{hotkey.KeyF9, "F9", func() {
			p, n, err := c.CaptureCursor()
			if err != nil {
				fmt.Println("capture failed:", err)
				return
			}
			fmt.Printf("captured target #%d at (%d, %d)\n", n, p.X, p.Y)
		}},
		{hotkey.KeyF10, "F10", func() {
			c.Clear()
			fmt.Println("target list cleared")
		}},
	}
	for _, b := range bindings {
		hk := hotkey.New([]hotkey.Modifier{}, b.key)
		if err := hk.Register(); err != nil {
			return fmt.Errorf("could not register global hotkey %s (already in use by another program?): %w", b.name, err)
		}
		go func() {
			for range hk.Keydown() {
				b.action()
			}
		}()
	}
	return nil
}

func banner(c *clicker.Clicker, iterations int, noUI bool) {
	d := c.Defaults()
	fmt.Println("autoclicker — clicking starts OFF; nothing is clicked until enabled with at least one target")
	fmt.Printf("  new-target defaults: %d click(s) %s apart, wait %s before next target\n", d.Clicks, d.Interval, d.Wait)
	if iterations > 0 {
		fmt.Printf("  iterations: disable after %d cycle(s)\n", iterations)
	} else {
		fmt.Println("  iterations: unlimited")
	}
	fmt.Printf("  targets:    %d preset\n", len(c.Targets()))
	fmt.Println()
	fmt.Println("global hotkeys (work while other windows have focus):")
	fmt.Println("  F8   toggle clicking on/off")
	fmt.Println("  F9   capture cursor position as a new target")
	fmt.Println("  F10  clear the target list")
	fmt.Println()
	if noUI {
		fmt.Println("Ctrl+C to quit")
	} else {
		fmt.Println("control window open — Ctrl+C here or close the window to quit")
	}
	fmt.Println()
}
