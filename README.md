# Z80Workbench

Version [3.0.8](HISTORY.md#z80workbench-308)

I wanted to write Z80 assembly again and see what happened when I flipped
a real switch. With this project I can start on my Mac, step through a
program, watch its registers and then run the same Z80 binary on a Raspberry Pi
with a front panel I built. I call my particular machine **CPU1**.

The program creates an instance of [ha1tch’s zen80](https://github.com/ha1tch/zen80)
and adds 64 KiB of RAM, a graphical interface that runs in a terminal,
port-mapped devices and an interrupt controller. You can run it on macOS,
Linux or Windows without wiring anything.

[Try a program](#quickstart) · [Find a port](#guest-ports-and-interrupts) · [Build a panel](CPU1.md) · [Read the monitor](sampleZ80code/monitor.asm)

[Build for the original M5Stack ATOM Lite](ATOM-LITE.md) (experimental serial firmware)

## Quickstart

With Git and Go 1.27.3 installed, clone the public repository and run the supplied monitor.

```sh
git clone https://github.com/cjr29/z80workbench.git
cd z80workbench
go run ./src -program sampleZ80code/monitor.o
```

1. Check for **Virtual: simulated I/O** in the terminal border. Enter `!!run` in Terminal Input.
2. Press **F2** to return to Terminal Input. Submit `!!key 1` and `!!key 2`
   separately. Enter `!!lcdshow`. The bottom row should read `12`.
3. Enter `!!key #`. The Z80 monitor finishes the line and prints `12` to
   the terminal. Enter `!!lcdshow` again. Rows two and three show `12`,
   once as typed and once as echoed. Row four is ready for another line.
4. Try `!!setswitches 81`. Watch LEDs 7 and 0 light and the monitor report
   a switch change. Use `!!exit` to quit.

For a shorter first program, run `go run ./src` without a file.
Step through `LD A,5`, `LD B,3`, `ADD A,B` and `HALT`. Look for `08` in A.
There is no resident monitor. The `.o` above is a flat binary loaded at 0000.

### Building and upgrading

Run `go build -trimpath -o z80workbench ./src` for a local virtual build.
For Windows use `-o z80workbench.exe`. From VS Code, **Build all Z80Workbench targets**
cross-compiles these three executables. The Pi builds default to virtual mode.

| Target | Output |
|---|---|
| Apple silicon | `obj/z80workbench-macos-arm64` |
| 64-bit Raspberry Pi Linux | `obj/z80workbench-pi-arm64` |
| 32-bit Raspberry Pi Linux | `obj/z80workbench-pi-armv6` |

Update launch scripts that used `zen80g` to point to the new file.
On the Pi, follow the [Mac transfer instructions](CPU1.md#trying-the-go-backend).
Logs now go to `~/log/z80workbench/z80workbench.log`. Older logs stay in place.
The module is `github.com/cjr29/z80workbench`. The Z80 core, guest ports,
interrupt vectors and raw program format are unchanged.

### Optional TinyGo builds

In VS Code choose **Tasks: Run Task** and search for `TinyGo (experimental)`.
Check that `tinygo version` and `go version` work in the integrated terminal.
The three tasks build Apple Silicon macOS or Raspberry Pi Linux (ARMv6 or
ARM64) into `obj/z80workbench-tinygo-*`. Both Pi tasks include the
`raspberrypi` tag. Use `-hardware cpu1` only on the wired panel.
The default build still uses Go.

TinyGo 0.45.0 with Go 1.27.5 built all three on Apple Silicon. The macOS
binary ran the virtual FIFO demo. Pi runtime and hardware testing are pending.

Both TinyGo Pi executables are tracked under `obj/`. The macOS TinyGo build
stays local. On CPU1, stop the running program and run these commands from
the repository root on the branch containing the binaries. No compiler is
needed on the Pi.

```sh
git pull --ff-only
getconf LONG_BIT
# For 64-bit Raspberry Pi OS
./obj/z80workbench-tinygo-pi-arm64 -hardware cpu1 -program sampleZ80code/monitor.o
# For 32-bit Raspberry Pi OS, use this command instead
./obj/z80workbench-tinygo-pi-armv6 -hardware cpu1 -program sampleZ80code/monitor.o
```

Enter `!!run` to start the monitor. The packaged Linux builds use TinyGo
0.45.0 with Go 1.27.3 and have debug symbols stripped. After rebuilding,
commit and push both Pi files before pulling the update on CPU1.

## From a switch to a Z80 interrupt

On CPU1, closing switch 0 grounds GPB0 on the MCP23017. The Pi samples
the change, updates LED 0 and requests vector `06`. With IM 2 enabled
and I set to `01`, the CPU fetches the handler address from `0106–0107`.
The handler reads port 3 to get the switch bank and acknowledge the request.
In virtual mode `!!setswitches 01` exercises the same guest interface.

```mermaid
flowchart TD
  ui["Terminal UI · run, step, inspect"] --> cpu["zen80 · Z80 registers and instruction execution"]
  cpu <--> ram["64 KiB RAM · 0000–FFFF"]
  cpu <-->|"IN and OUT"| io["Go devices · ports 0–8"]
  io --> irq["Pending requests · IM 2 priority"]
  irq -->|INT| cpu
  virtual["Virtual controls"] --> io
  io <-->|"Local Pi backend"| panel["CPU1 · GPIO and I²C"]
```

**Virtual mode** is the default even on the Pi. You can set switches,
write LEDs, enter keypad presses and inspect the LCD. The action button
and external inputs have guest ports but stay idle without hardware.

**CPU1 mode** runs the simulator on the Pi itself. It can operate
independently of a Mac. The physical panel provides real peripherals
for the locally running Z80 program. A Mac can build and copy the files.
There is no built-in Mac-to-Pi device bridge.

I used a Raspberry Pi Zero 2 W, eight LEDs, eight SPST switches, a momentary
action button, a 16-key pad and a 20 × 4 LCD. Start with the
[power and I²C drawing](CPU1.md#power-and-i²c), [panel wiring](CPU1.md#front-panel)
and [bench checklist](CPU1.md#acceptance-checklist). Keep the Pi side at
3.3 V and use a bidirectional level shifter for the 5 V LCD bus.
**Keep old LED drivers that write to 0x20 off this bus.** That address
belongs to the keypad. To select the panel, use a tagged Linux ARM or
ARM64 build and `-hardware cpu1`. See [build and transfer](CPU1.md#trying-the-go-backend).
There is no automatic detection or fallback.

## Operating the simulator

Use the **Load at** field on the main screen to view or change the address for future program loads (default `0000`). Changing it does not move the program currently in memory. The **Display at** field changes the address shown in the memory view and remains independent of the program load address. The **Stack at** field changes the stack start address (i.e., bottom of stack) and updates the stack pointer (top of stack). The **PC** field sets the program counter immediately. The memory and stack panes are scrollable and will shrink and expand as you resize the main window. Use the **Load Program** button to load a raw Z80 binary from a file on the host at the selected program load address. A binary can also be loaded at startup with `-program <path>`. Relative paths start in the working directory.

Older guests start in line mode. Enter sends the line and LF, even when
empty. The supplied monitor selects character input. After `!!run`, press
F2, look for `$ ` in the terminal output and type. The **guest** echoes
each key. The desktop field holds a possible first `!` until the next key
so that `!!` directives still work. The keypad has its own register.
Use this branch's executable with its monitor. Earlier hosts may lack terminal control or clock ports.

| Directive | Action |
|---|---|
| `!!run`, `!!pause`, `!!step` | Run from PC, pause or execute one step |
| `!!reset` | Reset CPU and clear RAM. Reload the program afterwards |
| `!!exit` | Stop execution and exit |
| `!!ledon3`, `!!ledoff3` | Set or clear LED 3. Valid numbers are 0–7 |
| `!!switches`, `!!panel` | Inspect switches or backend status without guest acknowledgement |
| `!!setswitches 81`, `!!key D` | Set virtual switches or press one virtual key |
| `!!lcdshow`, `!!lcd` | Inspect the guest screen or restore live statistics |


The terminal border identifies the selected backend. Use `!!panel` to check it.
At startup the LEDs match all eight switches (up is on). After that,
each observed switch change updates only its matching LED, even while
the guest is paused. Manual LED commands and guest OUT 02 remain in
effect on each bit until its switch changes. `!!switches` only inspects
the bank. In virtual mode use `!!setswitches 81` to simulate switches
7 and 0 up (one hexadecimal byte).

## Guest ports and interrupts

The guest sees these ports in both modes. BCM numbers describe my panel.

| Device | IM 2 vector (hex) | Guest port (decimal) | BCM or source | Guest read / acknowledgement |
|---|---|---|---|---|
| Timer | 0x00 | 0 | Simulated | Interval in 10 ms units |
| QWERTY terminal | 0x02 | 1 | Simulated | One byte, clear when empty |
| Terminal control | — | 9 | Simulated | OUT 0 legacy, 1 character RX, 3 pause RX interrupts |
| Clock | — | 10, 11 | Virtual | Control/status and timestamp data |
| Status LEDs × 8 | 0x04 | 2 | GPIO17, MCP INTA | Logical on bits, clear on successful read |
| Switches × 8 | 0x06 | 3 | GPIO27, MCP INTB | Logical closed bits, clear on successful read |
| Pushbutton | 0x08 | 4 | GPIO25 | Debounced level |
| LCD | — | 5 | I²C 0x27 | OUT only, LF scrolls |
| Hex keypad | 0x0A | 6 | I²C 0x20, polled | ASCII legend, zero if empty, acknowledge on read |
| External INTA | 0x0C | 7 | GPIO24 | Asserted level |
| External INTB | 0x0E | 8 | GPIO23 | Asserted level |

Priority follows table order. Each input has its own pending bit. Read the
corresponding port to acknowledge. Ports 4, 7 and 8 return 1 for asserted
and 0 for released. A press or assertion requests service once until release.
The keypad has a one-byte register, separate from terminal input. Ports 3, 4 and 6–8
are read-only. Install handlers for all active vectors before enabling INT.
The sample monitor installs all eight IM 2 words at 0100–010F. Each
handler reads its own port before EI / RETI. A vector fetch or RETI alone
leaves a pending source asserted and can starve lower priorities.
The timer handler reads port 0 silently. The terminal ISR reads one byte and
the keypad consumes one latched key per interrupt.

OUT 02 uses raw active-low bits, so FE lights LED 0 and IN 02 reads 01.
Only an independent assertion on GPIO17 requests vector 04. Neither an
LED write nor a switch change generates it. See the [bench notes](CPU1.md)
for the MCP23017 output limitation, polling and test procedure.


The timer starts at 500 ms. OUT 00 sets the interval in 10 ms units.
Writing 5 selects 50 ms. Writing zero stops future ticks. IN 00 clears
an outstanding request. OUT 01 writes a terminal character.

## Follow a keystroke through the monitor

1. Reset starts the host in line mode so older guests can still read
   through LF in one interrupt. In [monitor.asm](sampleZ80code/monitor.asm),
   MAIN writes 1 to port 9. Now one byte is enough to assert vector 02h.
   Port 1 still reads and writes data. Writing 0 to port 9 discards pending
   character input and restores legacy mode.
2. IHDLR_TERMINAL reads one byte, pushes it into a 32-word guest FIFO
   with interrupts masked and returns. When full, it writes 3 to port 9
   to pause only terminal interrupts. TASK0 writes 1 after popping a word.
   This prevents a continuously asserted interrupt from starving the consumer.
3. TASK0 handles editing. When TASK1 would otherwise HALT with input waiting,
   it lends TASK0 the CPU using the timer's stack-switch code. TASK0 returns
   the borrowed time when idle. A real tick during the loan starts TASK0's
   normal slice. No polling task or faster timer is needed.
4. EDIT_CHAR echoes printable ASCII to port 1, handles BS and DEL and
   maintains an EOS-terminated line. CR, LF and CRLF produce one LF each.
   Return runs PROCESS_TERMINAL_LINE in TASK0, then displays a fresh prompt.

The prompt occupies two columns. A hard line break precedes input byte 79
without submitting the line. Backspacing across it redraws the prompt and
text on a fresh row. A command can hold 80 bytes independent of wrapping.
Byte 81 invalidates the line through Enter, which prints `Line rejected`.
The host RX ring reserves two of 256 slots for CAN and LF to cancel a line
on invalid serial data or overrun. Under sustained overload it drops input
through a delimiter with space for that cancellation. Pace large pastes.
Guest notices redraw the prompt and unfinished text. Desktop diagnostics
share the same output pane and can move the visible cursor.

## Monitor commands and clock

At the guest `$ ` prompt try these uppercase commands, one per line.

```text
#HELP
#TIME
#SETTIME 2027-01-01 21:30:00
#TIME
```

On macOS, Linux (including CPU1) and Windows, #TIME displays the host's
local calendar and #SETTIME reports a read-only clock. No host clock is
changed. On the ATOM, #TIME initially reports an unset clock. Set it once
per firmware boot. The date advances with elapsed monotonic milliseconds,
independent of guest timer speed and HALT. A guest reset keeps the clock.
Board reset or power loss clears it. Treat the entered time as local wall
time with no automatic time-zone, daylight-saving or network adjustments.

Use exactly one space after #SETTIME and the 19 characters shown.
Valid years are 0001–9999 with Gregorian leap days and 24-hour time
(00:00:00–23:59:59). Invalid input leaves the clock unchanged. Ordinary
text remains echo-only. Keypad # still ends a keypad line. Desktop !! commands
stay on the host.

### How to extend the monitor

Follow PROCESS_TERMINAL_LINE in [monitor.asm](sampleZ80code/monitor.asm).
It checks the first character for #. MATCH_COMMAND compares one whole
keyword and leaves HL at its delimiter. Add another keyword and handler
in DISPATCH_COMMAND and update HELP_MSG. Return to CLEAR_COMMAND after
printing. Interrupt handlers do not parse commands.

The [clock device](internal/rtc/rtc.go) has no interrupt. One task owns a
transaction. The port numbers below are decimal.

- OUT 10,1 takes a snapshot. Read status with IN 10. On success read
  exactly 19 ASCII bytes from IN 11. Extra reads return zero. The snapshot
  stays fixed even if another second ticks while TASK0 is preempted.
- OUT 10,2 starts a write. Send 19 bytes through OUT 11, then OUT 10,3
  commits. IN 10 reports 0 unset, 1 OK, 2 invalid transaction or date,
  3 read-only or 4 clock error (including rollover past year 9999).
- The Clock interface separates the protocol from calendar storage. A
  future DS3231 backend could supply Read and Set without changing the guest.

## Guest LCD and keypad

The port map changed in 3.0.4. Reassemble
older guests with LCD 5, keypad 6 and external A/B 7/8. Vectors stay put.
The monitor reads IN 06 in its 0A handler. It echoes accepted keys to
the LCD and keeps up to 20 characters in guest RAM. Further characters
are ignored until #. The guest ends the typed row on #. TASK0 prints
each queued line to the terminal and replays it on the LCD unless a new
partial line already occupies the bottom row. While TASK1 is rotating the
LEDs, completed lines wait until TASK0 next runs.

- IN 06 reads one raw ASCII legend (0–9, A–D, * or #), or zero if empty.
  Each accepted press asserts vector 0A immediately. Reading clears the
  register and request together. Overrun preserves the unread key and
  reports the discarded press. The host does no keypad line processing.
- OUT 05 takes control on the first byte, clearing all four logical rows.
  CPU1 sends a clear command on the next panel poll and paints incrementally.
  Each printable ASCII byte appears immediately on row four, starting
  at column one. The first 20 characters stay visible. Extra characters
  and CR are ignored. LF (0A) moves rows two through four up, discards
  row one and opens a blank bottom row, even on consecutive LFs. CRLF
  scrolls once. The LCD treats `#` literally and generates no interrupt.
- Press F2 to focus Terminal Input during execution. Enter `!!lcdshow` for
  a snapshot or `!!lcd` to discard guest text and restore live statistics,
  including MHz. A new OUT 05 starts with a fresh screen. A guest writing
  continuously can retake the screen immediately.
- In virtual mode use one command per key, for example `!!key 1`,
  `!!key 2`, then `!!key #`. Run the guest first. On CPU1 use the keypad.

### Following one line through the monitor

1. Before enabling interrupts, the guest puts ten addresses from
   `STRING_HEAP` into the free FIFO. Each 82-byte record holds a source
   port byte and 81 bytes for text including EOS, enough for a future
   terminal line. Terminal editing uses a separate buffer.
2. On # the masked keypad handler pops a free address with `fq_pop_di`,
   writes source 6, copies up to 20 characters plus EOS, then publishes
   the address to `IQDESC` with `fq_push_di`. It resets the typing buffer
   even on failure. If publication fails, it returns the address first.
3. TASK0 removes a ready address under DI. The task owns that record
   across timer switches. Only the short LCD replay is masked to protect
   immediate key echo. Terminal output can be preempted and other ISR
   messages can interleave. TASK0 releases the address with `fq_push_task`
   and checks again. On empty, EI followed by HALT closes the wakeup gap.

If all ten records are busy, the newest completed line is dropped.
`KEYPAD_DROPS` counts drops modulo 256 at guest address 087Ah in this
build. Check [monitor.map](sampleZ80code/monitor.map) after reassembly.
An in-progress line being printed counts as one busy record.

Rebuild from `sampleZ80code` using
`z88dk-z80asm -b -l -m -o=monitor.bin monitor.asm && mv monitor.bin monitor.o`.
Run `go test ./src -run TestKeypadPool -count=1` from the repository root
to step the assembled image through queue exhaustion and timer switches.

### Keypad echo check

Create a 15-byte test guest on the Mac. It polls IN 06, skips zero,
converts only `#` to LF and writes each byte to OUT 05. This policy
belongs to this test guest. The separate IM 2 monitor also echoes the completed line.

```sh
printf '\333\006\267\050\373\376\043\040\002\076\012\323\005\030\361' > /tmp/key-lcd.bin
go run ./src -program /tmp/key-lcd.bin
```

Enter `!!run`, press F2 and enter `!!key D`, `!!key #` and `!!key A`
separately. Use `!!lcdshow`. Expect D on row three and A on row four. See the
[Mac build and CPU1 checks](CPU1.md#trying-the-go-backend).

## Actual Z80 MHz

Run executes at host speed. The terminal border and CPU1 LCD row 2 show
the same measured rate. Each sample divides the change in zen80's guest
T-state counter by elapsed wall seconds and by one million. Samples cover
at least 250 ms of continuous running, including UI contention and synchronous
device access. Pause and HALT discard partial windows and show 0.00, as do
single steps and runs too short for a sample. Resume starts a fresh window.
A backwards counter (reset or wrap) invalidates the sample. An interrupt-driven
monitor that spends most of its time halted can therefore show zero.

The worker checks the interrupt level on every instruction. An atomic count
tracks asserted sources and the ordered vector lookup still determines priority.
HALT waits for a wake signal or cancellation and rechecks the level. With DI,
only cancellation ends that wait. UI and clock bookkeeping run in batches of
up to 256 instructions. A 50 ms display tick coalesces output and scrolls,
with CPU snapshots at least 100 ms apart during continuous execution. Output
also flushes at 4096 bytes, on input and on stop. These are best-effort
intervals. A slow terminal or physical I/O can still delay execution.


## Writing your own programs

I develop on a MacBook Air M4 in VS Code. The current build tasks target macOS ARM64 and 32-bit and 64-bit Pi Linux. The simulator loads raw bytes,
so check your assembler’s output format. With [z88dk](https://github.com/z88dk/z88dk.git),
run this from the repository root to build a separate test image.

```sh
z88dk-z80asm -b -o=monitor.bin sampleZ80code/monitor.asm
go run ./src -program monitor.bin
```

For a multitasking example, try the [reentrant Z80 FIFO](sampleZ80code/FIFO.md).

See [assembler notes, sample timings and release history](HISTORY.md)
and [how to register a device](HISTORY.md#example-for-an-8-switch-input).
The [original design review](REVIEW.md) describes an earlier implementation.

## Where I’d like to take it

- **Storage.** I’d like a Z80 program to read and write sectors in a
  random-access disk image on the Mac’s drive or the Pi’s local storage.
  A guest filesystem could follow. The image would live outside the
  64 KiB address space. The disk interface is still a design question.
- **Expansion.** CPU1 has a front-panel I²C connector and two interrupt
  inputs. A maker adding a device needs to verify the voltage, pull-ups
  and address, then supply a driver and decide how the guest accesses
  its data. Ports 7 and 8 report interrupt levels only.
- **Programming and control.** Someday I’d like to ask an AI assistant
  to help load a program and observe how my machine responds. That
  would need an explicit, permission-controlled interface. The current
  project has no AI integration or remote control service.

## Why I call it a simulator

I started my career in 1979 programming microcontrollers in Z80 assembly language and then moved on to programming Z80-based terminals by Wang Labs using PL/M-80 and assembly language. Yeah, I'm that old! Retired now, I like to play with retro tech. Go is my language of choice right now. It seems to have just the right mix of the simplicity of C and the structure of a higher level language without making things too complicated (I've used everything from Algol, CMS-2, FORTRAN, ADA, C, Pascal, Objective-C, Swift, to Java). Goroutines are especially interesting as they make it easy to implement threading.

You may notice I'm using **Simulator** instead of **Emulator**. I'm old-school, and back in the day when we were building and testing electronic systems, companies like Texas Instruments and Hewlett Packard sold expensive systems that could be used as pin-for-pin electrical signal compatible replacements for the actual microprocessor chips. These systems were what we knew as **emulators**. We also used software tools written in FORTRAN, Algol and Lisp to run assembled code on a host and debug it before trying it on real hardware. These were called **Simulators**. The difference is ingrained in me, and I'm maintaining the distinction in my project.

I'm doing this for fun and to contribute to the retro computing community. Feel free to borrow and change as you wish. Comments and suggestions are always welcome. Submit an Issue in GitHub. I'm always open to collaboration with others who enjoy retro microprocessors.

## Credits and license

- [ha1tch’s zen80 core](https://github.com/ha1tch/zen80.git) · [project website](https://ha1tch.github.io/zsp/projects/zen80/index.html)
- [tview](https://github.com/rivo/tview) and [tcell](https://github.com/gdamore/tcell) for the terminal interface
- [periph.io](https://periph.io/) for GPIO and I²C on the Pi
- [z88dk](https://github.com/z88dk/z88dk) for Z80 assembly and tools
- [MIT license](LICENSE) · Chris Riddick
