# Autoclicker — Build-From-Scratch Specification

Self-contained brief for building a Windows autoclicker in Go. Supersedes the
2019 code in this repo (`autoclick.go`, `getpointer.go`), which should be
treated as historical reference only. All technical claims below were verified
empirically on 2026-06-11.

## Purpose

A small CLI tool that automates mouse clicks at user-chosen screen positions in
Windows desktop applications (originally: a point-and-click game). The user
captures one or more click targets at runtime, toggles clicking on/off with a
global hotkey, and the tool cycles through the targets clicking each one with a
configurable delay.

## Hard requirements

- **Deliverable:** a single static Windows x64 executable (`autoclicker.exe`).
- **Build environment:** cross-compiled entirely from WSL2/Linux with
  `CGO_ENABLED=0 GOOS=windows GOARCH=amd64` — no MinGW, no Windows Go
  toolchain, no C compiler anywhere.
- **Runtime control** (global hotkeys, must work while another window has focus):
  - `F8` — toggle clicking on/off (starts **off**)
  - `F9` — capture the current cursor position and append it to the target list
    (print the coordinates so the user sees what was captured)
  - `F10` — clear the target list
  - `Ctrl+C` in the console — clean shutdown
- **Per-target timing:** each target has its own *interval* (delay between
  clicks there — NOT applied after the last click), *clicks* (times to click
  per cycle, >= 1), and *wait* (delay before moving to the next target; this
  alone owns the post-target gap). New targets are seeded from editable
  defaults: interval = `-interval` flag, clicks = 1, wait = 0. Safety floor:
  a pass where every interval and wait is zero sleeps 50 ms per cycle so it
  cannot spin the CPU or outrun F8.
- **Control window** (Gio, see below) in addition to the hotkeys: target list
  with per-target Remove and interval/clicks/wait fields (commit on Enter or
  focus loss — never live, so the running loop can't latch onto a half-typed
  "500m" = 500 minutes; amber border = uncommitted, invalid reverts), a
  new-target defaults row (commits live as you type — defaults are only read
  at capture time, and requiring Enter loses the edit when the user switches
  to the game and presses F9; red border = unparseable, last valid value
  stays in effect), Start/Stop, Clear all,
  and a "capture in 3s" countdown button (click, hover the target, position
  is grabbed when the countdown ends — so even F9 is optional). Hotkeys stay
  registered regardless: while clicking is enabled the tool yanks the cursor
  to a target every interval, so F8 remains the practical stop switch.
- **CLI flags** (stdlib `flag`):
  - `-interval` (`time.Duration`, default `2s`) — default per-click delay for
    new targets; editable per target in the UI
  - `-iterations` (int, default `0` = run until quit) — stop clicking after N
    full cycles through the target list (auto-disables, does NOT exit;
    re-enabling resets the count and runs N more)
  - `-pos x,y` (repeatable) — preset targets, same list F9 appends to
  - `-no-ui` — run headless (hotkeys + console only)
- On start, print a banner listing the hotkeys and current settings; never
  click until the user enables it and at least one target exists.

## Dependency decisions (verified — do not relitigate without retesting)

**Do NOT use `github.com/go-vgo/robotgo`** (what the 2019 code used):
- Latest tag v1.0.2 (2026-03-25) requires CGo on Windows; cross-compiling from
  Linux would need mingw-w64. Its `-tags win` build fails: the pure-Go backend
  files are stubs (`undefined: Bitmap, Move, Location, Click, ...`).
- master (tested at pseudo-version `v1.0.3-0.20260606083721-d36e36fc3935`)
  documents a CGo-free `win` tag, but the build is broken: `TypeDelay` and
  `SetDelay` are redeclared between `windows_n.go` and `robotgo_pub.go`.
- The library is enormous relative to need (screen capture, OCR, OpenCV).

**Instead, call Win32 directly via `golang.org/x/sys/windows`** (pure Go):
- `user32.GetCursorPos` — read cursor position (virtual-screen pixel coords)
- `user32.SetCursorPos` — move cursor (same coordinate space, so
  capture-with-F9 → replay is consistent across multi-monitor/DPI setups)
- `user32.SendInput` with `MOUSEEVENTF_LEFTDOWN` then `MOUSEEVENTF_LEFTUP`
  (no `MOUSEEVENTF_MOVE`/`ABSOLUTE` flags) — click at the current position.
  This avoids the 0–65535 absolute-coordinate normalization entirely:
  `SetCursorPos(x, y)` first, then send down/up.
- Wrap these in a small internal package (~60–80 lines). Use
  `windows.NewLazySystemDLL("user32.dll")` + `NewProc`.
- Optional nicety: smooth movement = linear interpolation, ~20 `SetCursorPos`
  steps with 5–10 ms sleeps. Instant movement is acceptable.

**Global hotkeys: `golang.design/x/hotkey` v0.6.1** (verified pure Go on
Windows — `RegisterHotKey` via internal syscall package, no CGo):
- It locks its own OS thread internally; no `mainthread` setup needed on
  Windows (that requirement is macOS-only).
- Provides `KeyF1`–`KeyF20` constants; events arrive on the `hk.Keydown()`
  channel; consume each hotkey's channel in its own goroutine.
- `hk.Register()` returns an error if the key is already registered system-wide
  — fail fast at startup with a message naming the key (decided: no remap
  flags; keep scope tight).
- Plain F-keys need an empty modifier slice: `hotkey.New([]hotkey.Modifier{}, hotkey.KeyF8)`.

**UI: `gioui.org` v0.10.0** (verified 2026-06-11: builds with
`CGO_ENABLED=0 GOOS=windows GOARCH=amd64` from Linux; chosen over `lxn/walk`
— archived upstream, needs a comctl32 v6 manifest embedded — and WebView2
bindings, which need the WebView2 runtime on the host):
- Self-contained immediate-mode renderer: no manifest embedding, no runtime
  dependencies. The full app builds to a ~8.5 MB stripped exe (a minimal Gio
  window alone is ~6.5 MB).
- `app.Main()` must own the main goroutine; hotkey and click-loop goroutines
  run beside it. Window close = quit (cancel the root context); Ctrl+C asks
  the window to close via `w.Perform(system.ActionClose)`.
- Gio redraws only on input/invalidation: the clicker state exposes a notify
  hook wired to `w.Invalidate`, so hotkey-driven changes (e.g. F9 capture
  while a game has focus) appear in the window immediately.
- Build WITHOUT `-H windowsgui`: the console subsystem keeps the banner,
  capture logging, `-h` output, Ctrl+C, and the interop smoke test working.
  (Launching from Explorer therefore opens a console next to the window —
  intentional, documented in README.)

## Design sketch

```
go.mod                      module github.com/warricksothr/autoclicker, go 1.26
cmd/autoclicker/main.go     flags, banner, hotkey wiring, signal.NotifyContext,
                            app.Main()
internal/clicker/clicker.go shared state (targets, interval, enabled, cycles)
                            + click loop; notify hook for UI redraws
internal/mouse/mouse.go     GetCursorPos / SetCursorPos / SendInput wrappers
                            (//go:build windows)
internal/ui/ui.go           Gio control window
Makefile                    build/vet/smoke targets with the env vars below
.gitignore                  bin/
```

State model: a `clicker.Clicker` struct shared by the hotkey handlers and the
UI. Targets are `[]Target{ID, Pos, Interval, Clicks, Wait}` — IDs are stable
(monotonic counter) so UI rows keep their editor state when another target is
removed; targets, defaults, and the cycle count are guarded by `sync.Mutex`,
enabled is atomic. Per cycle, each target is: move, click `Clicks` times with
`Interval` between clicks, then `Wait` before the next target. The loop
reads targets live by index (so Remove/Clear take effect mid-pass) and slices
every sleep at 50 ms, checking ctx and the enabled flag, so toggling off is
prompt. A "cycle" is one full uninterrupted pass; hitting `-iterations`
stores enabled=false rather than exiting, keeping the window and hotkeys
usable.

## Build & verification recipe

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/autoclicker.exe ./cmd/autoclicker
./bin/autoclicker.exe -h        # WSL binfmt interop runs this ON THE WINDOWS HOST
```

That last line is the key smoke test: WSL executes Windows binaries via
interop, so `-h` output proves the exe launches on the host without leaving
the terminal.

Interop caveat (hit 2026-06-11 on this machine): if binfmt-support's Mono
`cli` handler is installed it shadows WSLInterop for the `MZ` magic and every
`.exe` fails with `run-detectors: unable to find an interpreter`. Either
disable it (`sudo update-binfmts --disable cli`) or dispatch interop directly
— `/init "$PWD/bin/autoclicker.exe" autoclicker.exe -h` — note `/init`
requires argv[0] passed explicitly after the path; omitting it silently eats
the first flag and launches the app for real. `make smoke` tries both forms. Full manual test (user-driven, on the host): start the exe,
hover something harmless (e.g. Notepad), press F9 (coords print), press F8,
observe clicks at the captured point at the configured interval, F8 again to
stop, Ctrl+C to exit.

Note: gopls/`go build` on Linux defaults will fail on the `windows`-tagged
files; set `GOOS=windows` for vet/build (as above) or in editor config.

## Known caveats (document in README, don't try to solve)

- **Anti-cheat / raw input:** `SendInput` is synthetic input; some games ignore
  it or flag it. Fine for ordinary Win32/browser games, not guaranteed against
  anti-cheat.
- **UIPI:** if the target window runs elevated (admin), a non-elevated clicker
  cannot send input to it — run the exe elevated in that case.
- **SmartScreen:** unsigned exe may need "More info → Run anyway" on first run.
- **Hotkey collisions:** F8/F9/F10 may be taken by other software;
  registration errors should say which key failed.
