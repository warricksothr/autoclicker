# autoclicker

A small Windows autoclicker: capture one or more screen positions, then cycle
through them clicking each one on a configurable interval. Controlled by
global hotkeys and a small control window. Cross-compiled entirely from
WSL2/Linux — pure Go, no CGo, single static `autoclicker.exe`.

## Build (from WSL2/Linux)

```sh
make          # vet + build -> bin/autoclicker.exe
make smoke    # also runs `autoclicker.exe -h` on the Windows host via interop
```

Requires Go 1.26+. No Windows Go toolchain, MinGW, or C compiler needed.

## Usage

```
autoclicker.exe [-interval 2s] [-iterations N] [-pos x,y]... [-no-ui]
```

- `-interval` — default delay after each click for new targets (e.g.
  `500ms`, `2s`). Default `2s`; editable per target in the UI.
- `-iterations` — disable clicking after N full cycles through the target
  list (`0` = no limit, the default). Re-enabling resets the count and runs N
  more.
- `-pos x,y` — preset a target in virtual-screen pixels (repeatable); F9
  appends to the same list.
- `-no-ui` — run without the control window (hotkeys + console only).

Every target has its own timing, shown as three fields in its row:

- **interval** — delay between clicks at that position (not applied after
  the last click)
- **clicks** — how many times to click there per cycle (>= 1)
- **wait** — delay before moving on to the next target (default `0s`); the
  gap after a target's last click is wait alone

So `clicks=3, interval=500ms, wait=2s` does click·½s·click·½s·click, then 2s
before the next target. If every interval and wait is zero, cycles are
floored at 50 ms so the clicker stays stoppable with F8.

New targets (F9, the capture button, or `-pos`) start from the **New-target
defaults** row, which applies **as you type** — so you can set it up and
switch straight to the game and F9 without pressing Enter (a red border
means the text doesn't parse and the last valid value is still in effect).
Per-target fields commit on **Enter or click-away** instead, so a running
click loop never picks up a half-typed value; an amber border marks an
uncommitted edit, and invalid input snaps back to the last accepted value.

Global hotkeys (registered system-wide, work while any window has focus):

- **F8** — toggle clicking on/off (starts **off**; nothing is clicked until
  enabled with at least one target)
- **F9** — capture the current cursor position as a new target
- **F10** — clear the target list
- **Ctrl+C** in the console — quit (or close the control window)

The control window shows the target list with per-target **Remove** and
timing fields, the **New-target defaults** row, **Start/Stop**, **Clear
all**, and **Capture target in 3s** — click it, hover the spot you want, and
the position is grabbed when the countdown ends. That makes every hotkey optional in principle, but keep using **F8** to
stop: while clicking is enabled the tool yanks the cursor to a target every
interval, so pressing a UI button mid-run is a race you'll usually lose.

Typical flow: start the exe, hover something harmless, press F9 (coordinates
print to the console), press F8, watch it click on the interval, F8 to stop.

## Caveats

- **Anti-cheat / raw input:** `SendInput` is synthetic input; some games
  ignore or flag it. Fine for ordinary Win32/browser games, not guaranteed
  against anti-cheat.
- **UIPI:** if the target window runs elevated (admin), a non-elevated
  clicker cannot send input to it — run the exe elevated in that case.
- **SmartScreen:** the unsigned exe may need "More info → Run anyway" on
  first launch.
- **Hotkey collisions:** if F8/F9/F10 is already registered by other
  software, startup fails with a message naming the key.
- **Console on purpose:** launched from Explorer, a console window opens
  alongside the control window — the banner, capture logging, and Ctrl+C
  live there.
