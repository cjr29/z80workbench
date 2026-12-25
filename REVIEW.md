# From the simulator to CPU1

All findings and line references below apply to [main at 3e72376](https://github.com/cjr29/zen80g/tree/3e7237625304eea809124fb3a210a2f61d7c6799).
There was no remote dev branch at review time. [CPU1 wiring](CPU1.md)
describes the working hardware separately.

> **Historical baseline.** The [CPU1 backend](CPU1.md#trying-the-go-backend)
> now replaces the GPIO12 adapter and implements the first roadmap stage.
> The [current map](README.md#cpu1-interrupt-map) extends the guest inputs.
> The tables and diagram below describe the historical revision only.

## Simulator at the reviewed commit

```mermaid
flowchart TB
  ui["Host · tview / tcell"] -->|step or run| cpu["Guest · zen80 Z80"]
  ui -->|load raw image| ram["0000–FFFF · RAM"]
  cpu <--> ram
  cpu <-->|IN and OUT| io["Go port handlers"]
  ui -->|submit line| term["Terminal"]
  io <--> term
  io <--> timer["Host timer"]
  io <--> panel["LED and switch blocks"]
  panel <--> virt["Default · memory"]
  panel <--> old["Pi tag · older I2C devices"]
  old -->|GPIO12| watch["Edge watcher"]
  watch --> irq["Pending sources"]
  term --> irq
  timer --> irq
  irq -->|INT and selected vector| cpu
```

Go 1.27.3 builds the host. The UI drives execution and the pinned
[zen80 v0.5.7 core](https://github.com/ha1tch/zen80/blob/v0.5.7/z80/z80.go#L718-L737)
executes instructions and accepts interrupts. periph is imported even by
the common device package. Only the tagged path initializes the physical
bus. Selection is by build tag alone, without an OS, architecture or board
probe (src/hardware_virtual.go:1–14, src/hardware_pi.go:1–25).
Device setup precedes flag parsing (src/main.go:50–61).

### Guest memory and boot

| Hex range | Default use, all writable |
|---|---|
| 0000–00FF | Entry at 0000. Demo or beginning of raw image |
| 0100–01FF | Conventional IM 2 table when I=01. The sample supplies four words |
| 0200–FFFF | Remaining RAM for code, data and stack. Monitor entry jumps to 0201 |

These boundaries describe a convention inside **one 64 KiB** space.
Nothing protects the table. The host initializes IM=2 and I=01 but does
not populate handlers or enable guest interrupts. Without `-program`
the demo adds 5 and 3 then halts. The UI can load elsewhere. Reset clears
RAM, so reload and initialize the guest, including SP, I, IM and interrupt
enables (src/main.go:61–85,276–317, src/configurecpu.go:167–208,
src/uifunctions/buttonfunctions.go:165–186). z88dk is needed to rebuild
the sample assembly, independently of building the Go UI.

### Separate I/O space

Ports decode the low byte. Vectors and table locations below are hex.
Sources have priority in registration order, top first.

| Port | Vector → word at I=01 | Guest operation and acknowledgement |
|---|---|---|
| 00 | 00 → 0100 | IN returns interval and clears pending. OUT sets 10 ms units, default 50 (500 ms), zero stops future ticks |
| 01 | 02 → 0102 | IN consumes one byte. Empty queue clears the request after the last byte. OUT writes a character |
| 02 | 04 → 0104 | OUT writes raw active-low bits. IN returns logical on bits. No working change IRQ |
| 03 | 06 → 0106 | IN returns logical closed bits. Only a successful guest read clears the switch request |

See src/configurecpu.go:41–53,119–155,180–249 and
src/devices/terminal.go:26–58. For example OUT 02 with FE lights bit 0
and IN 02 reads 01. Preserve this asymmetry for existing programs.
Host directives bypass guest I/O. Unrecognized input including # lines
queues with LF (src/main.go:143–238).

A pending bit holds a request and coalesces repeats. The UI samples their
OR around steps. On acceptance the core pushes PC and selects a little-endian
handler word at (I << 8) | (vector & 0xFE). The low-bit mask describes this
core. Use even vectors. With no waits, IM 2 entry takes 19 T-states
(7 acknowledge + 6 stack + 6 table), excluding handler instructions.
The vector fetch and RETI leave the software source pending until serviced.
The host timer follows wall time, independent of guest T-states.
See src/devices/interruptcontroller.go:43–51,108–159,
src/uifunctions/buttonfunctions.go:31–75,114–116 and the
[Zilog CPU manual](https://www.zilog.com/docs/z80/um0080.pdf).

## Findings in priority order

1. **Block physical use of the legacy adapter on CPU1.** It opens
   /dev/i2c-1 for single-byte PCF8574 transfers to 0x20 and 0x24.
   An LED write would drive keypad lines. Neither address selects the
   register-based MCP at 0x21. The initial LED read cannot validate board
   identity. There is no MCP latch preload, direction setup, B capture
   service, verified all-off teardown, keypad scan, LCD or button adapter.
   See src/devices/i2c.go:13–20,57–85,135–195 and src/main.go:583–609.
2. **Separate physical capture from guest service.** GPIO12 currently
   requests a switch interrupt and the callback mirrors state onto LEDs
   (src/hardware_pi.go:27–60, src/main.go:214–235,583–609). This can
   overwrite a guest display. The virtual watcher does nothing. On CPU1
   service both mirrored pins once, clear the MCP promptly and cache
   state even during pause. Keep vector 06 pending until IN 03 consumes
   the snapshot. Guard against losing a newer change during that read.
   Make mirroring an explicit diagnostic mode. BCM17 is no LED vector.
3. **Fix monitor starvation before adding commands.** The timer and
   switch routines in sampleZ80code/monitor.asm:88–95,136–143 return
   without IN 00 or IN 03. In monitor.o the entries at 021C and 0240
   both contain F3 F5 00 00 F1 FB ED 4D. Timer priority can starve
   terminal input. Read the appropriate port before EI / RETI and
   regression-test simultaneous requests. Run sleeps in 10 ms increments while
   halted without INT, then checks again (src/uifunctions/buttonfunctions.go:63–69).
4. **Treat vector 04 as reserved.** Registration exists but
   writeStateLocked never requests an interrupt and the read handler
   never clears one (src/devices/i2c.go:102–106,157–165,
   src/configurecpu.go:191–197,220–237). Define an opt-in software
   change event and acknowledgement before advertising it.

### Review checks

On Linux amd64, run `go test ./...`, `go test -race ./...` and
`go test -tags raspberrypi ./...`. All passed here. See
TestSwitchPortReadErrorKeepsInterruptPending, TestInterruptLineTracksAllPendingSources
and TestInterruptControllerMode2Dispatch. The latter compares to the core's
own cycle constant. Both Linux arm and arm64 compiled with CGO disabled
and `go build -tags raspberrypi ./src`. No physical device was exercised.

A pseudo-terminal smoke test stepped and exited both the default image
and the bundled monitor. To reproduce the separate headless failure probe,
load monitor.o at zero with SP=FFFF, step eight instructions, then assert
one source (00 or 06) with its clearing IN handler installed. Refresh INT
from pending before each of 32 steps. Each isolated run entered its ISR
four times and ended pending. This probe used a temporary Go test overlay.

## Suggested order of work

1. **Portable panel first.** Put bus, edge and clock access behind small
   interfaces. Keep virtual as default and require explicit CPU1 selection
   before opening hardware. Serialize bus work, deliver events to one
   simulator owner and test startup, failed reads, cancellation and
   cleanup with a fake bus. Agree guest interfaces for new peripherals
   separately. Run the [bench checks](CPU1.md) on an authorized build.
2. **Lock down IM 2.** With I=01 and vector 06 put 34 12 at 0106.
   Expect PC=1234, SP reduced by two, saved PC low byte at SP, both
   IFFs clear and exactly 19 T-states. Check DI, EI plus one instruction,
   HALT wakeup, RETI return, repeated ticks, simultaneous terminal and
   switch events, failed reads and reset with pending sources.
3. **Simulated ROM monitor.** Add an optional boot map with protected
   low ROM, a deliberate vector policy and writable buffers and stack.
   Support loading, examining memory, breakpoints, stepping and resuming.
   Retain today's flat image mode and host controls.
4. **Memory-mapped sectors.** In a new profile only, for example reserve
   F000–F0FF for command, sector number, status and errors and F100–F2FF
   for a proposed 512-byte window. This replaces 768 bytes of RAM.
   Exclude it from loads and stacks. Bank or remap backing RAM explicitly
   if needed. Sector numbers select disk contents within the fixed window.
   Test bounds, busy state, write protection and failed transfers on images.
5. **Guest filesystem, then OS.** Build allocation, directory and recovery
   tests over sectors. Add a timer-driven scheduler with per-task stacks,
   saved registers and serialized device access once interrupt fairness
   and storage recovery are repeatable.
