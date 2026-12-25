# zen80g cpu1
zen80g is a terminal-based GUI implementation of the zen80 Z80 microprocessor simulator that can run on Linux, MacOS, and Windows. Hardware devices are simulated, including I/O, interrupts, and memory.

I built cpu1 around a Raspberry Pi Zero 2 W. The box has eight switches, eight LEDs, a button, a hex keypad and a 20 × 4 LCD. The [wiring diagrams and bring-up checklist](CPU1.md) describe the working box. See the [simulator map, hardware review and next steps](REVIEW.md) for the original assessment and roadmap.

**Virtual devices are the default on every platform.** The old two-PCF8574 driver has been removed. The CPU1 backend requires both a Linux ARM/ARM64 build with the `raspberrypi` tag and an explicit `-hardware cpu1`. No autodetection or fallback. Follow the [bench procedure](CPU1.md#trying-the-go-backend) before selecting the hardware.

The terminal border identifies the selected backend. Use `!!panel` to check it.
At startup the LEDs match all eight switches (up is on). After that,
each observed switch change updates only its matching LED, even while
the guest is paused. Manual LED commands and guest OUT 02 remain in
effect on each bit until its switch changes. `!!switches` only inspects
the bank. In virtual mode use `!!setswitches 81` to simulate switches
7 and 0 up (one hexadecimal byte).

## CPU1 interrupt map

| Device | IM 2 vector (hex) | Guest port (decimal) | BCM or source | Guest read / acknowledgement |
|---|---|---|---|---|
| Timer | 0x00 | 0 | Simulated | Interval in 10 ms units |
| QWERTY terminal | 0x02 | 1 | Simulated | One byte, clear when empty |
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
The timer reads port 0 silently. Terminal input echoes through LF and
the keypad consumes one latched key per interrupt.

OUT 02 uses raw active-low bits, so FE lights LED 0 and IN 02 reads 01.
Only an independent assertion on GPIO17 requests vector 04. Neither an
LED write nor a switch change generates it. See the [bench notes](CPU1.md)
for the MCP23017 output limitation, polling and test procedure.

From the repository root with Go 1.27.3, run `go run ./src` and type `!!run` in Terminal Input to add 5 and 3 and halt. To try the experimental monitor instead, run `go run ./src -program sampleZ80code/monitor.o`. Type `!!run` to execute it. See [CPU1 checks](CPU1.md#monitor-interrupt-check).

## Guest LCD and keypad

This branch implements the port change in the 3.0.4 monitor. Reassemble
older guests with LCD 5, keypad 6 and external A/B 7/8. Vectors stay put.
The monitor reads IN 06 in its 0A handler. It echoes accepted keys to
the LCD and keeps up to 20 characters in guest RAM. Further characters
are ignored until #. The guest ends the typed row on # and echoes the
completed line once to the terminal and once more to the LCD.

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

### Interactive timing check

Median milliseconds from sending `!!run` through receiving the final three
braces in a 160 × 50 xterm-compatible pseudo-terminal, three alternating
runs per case on shared Linux amd64 (AMD EPYC 9V74, Go 1.27.3).

| Guest | Virtual 05a0ed9 | Virtual updated | Mock CPU1 updated |
|---|---:|---:|---:|
| Counted loop | 1098 | 431 | 430 |
| 64 terminal A characters | 162 | 40 | 39 |

Build with `go build -o zen80g ./src`. Create a raw file with the following
hex bytes, then launch `./zen80g -program loop.bin` and enter `!!run`.

```sh
python3 -c 'open("loop.bin","wb").write(bytes.fromhex("3e7ed301d301d301 16400100000b78b1c20d0015c20a00 3e7dd301d301d30176"))'
```

Replace the middle group with `06403e41d30110fa` for the output case.
Both tests print three tildes first and halt after the braces. These times
include terminal rendering and redraw phase. The mock used an in-memory
register bus and simulated GPIO with the CPU1 poller running. Neither the
mock nor these host timings predict real Pi or I²C performance.

# Release Notes

## v3.0.0 — CPU1 hardware (historical)

### Migrating a Pi installation

The legacy GPIO12 adapter has been removed. A Pi build now starts with virtual devices. To use the completed CPU1 panel, build with `go build -tags raspberrypi -o zen80g ./src` on Linux ARM or ARM64 and start with `./zen80g -hardware cpu1`. Update launch scripts accordingly. The old separate LED and switch boards are no longer supported.

Guest ports 0–3 and their interrupt assignments are unchanged. The MCP23017 at 0x21 drives the LEDs and reads the switches. In v3.0.0 the LCD, keypad and button were host-only.

Chris reported successful runs on macOS and the physical CPU1. The [bench checklist](CPU1.md#acceptance-checklist) remains available for detailed verification.

## Earlier releases

These notes describe earlier releases. GPIO12 and the separate switch block belong to the older design.

v2.4.0 - Activated the switch block service. 8 switches connected to a PCF8574 controller will generate an interrupt to Raspberry Pi port GPIO12. The zen80g software will latch that interrupt until it is handled by the program or cleared by the program. Switch states are reflected in the status lights on the virtual panel in the UI.

v2.3.0 - Supports Mac via virtual devices rather than physical I2C hardware. Current build supports I2C devices on Raspberry Pi arm and arm64 only. All other builds use virtual devices.

v2.0.0 - Simulated I/O devices use port 0 for the timer, port 1 for the terminal/keyboard, port 2 for the 8-LED controller, and port 3 for the 8-switch input.

v1.0.0 - The main branch is a stable release of the GUI front-end to zen80 simulator. The dev branch is being used to work on new features, including simulators for I/O devices like mass storage, LEDs, and switches. I am also working on implementing a full multi-tasking custom OS on top of the simulator. The monitor.asm is the first step, serving as a "boot-loader" and simulated ROM-based monitor. That is still under development.

This is, after all, a hobby project!
# Credits
zen80 emulator by [ha1tch](https://github.com/ha1tch/zen80)

Terminal UI [tview](https://github.com/rivo/tview) open source code

Z80 Assembler and Tools [z88dk](https://github.com/z88dk/z88dk)

# Project Summary
zen80g is a front-end to a Z80 8-bit mircorprocessor simulator. I'm using an excellent z80 simulator called zen80 written by [ha1tch](https://github.com/ha1tch/zen80.git), [website](https://ha1tch.github.io/zsp/projects/zen80/index.html).

Using a Z80 simulator is a nostalgic move by myself as I started my career in 1979 programming microcontrollers in Z80 assembly language and then moved on to programming Z80 based terminals by Wang Labs using PL/M-80 and assembly language. Yeah, I'm that old! Retired now, I like to play with retro tech. Go is my language of choice right now. It seems to have just the right mix of the simplicity of C and the structure of a higher level language without making things too complicated (I've used everything from Algol, CMS-2, FORTRAN, ADA, C, Pascal, Objective-C, Swift, to Java). Goroutines are especially interesting as they make it easy to implement threading.

You may notice I'm using **Simulator** instead of **Emulator**. I'm old-school, and back in the day when we were building and testing electronic systems, companies like Texas Instruments and Hewlett Packard sold expensive systems that could be used as pin-for-pin electrical signal compatible replacements for the actual microprocessor chips. These systems were what we knew as **emulators**. There were available software tools written in FORTRAN, Algol, Lisp. etc. that could provide reasonable simulation of assembled and linked object code in a hosted environment to assist in debugging and testing before burning up a real microprocessor. These were called **Simulators**. The difference is ingrained in me, and I'm maintaining the distinction in my project.

I'm doing this for fun and to contribute to the retro computing community. Feel free to borrow and change as you wish. Comments and suggestions are always welcome. Submit an Issue in GitHub. I'm always open to collaboration with others who enjoy retro microprocessors.

<img src="images/blockdiagram.png" alt="zen80g System Diagram" width="700">

# Operation
zen80g represents an imaginary Z80-based computer with a keyboard, display, eight input switches, and eight status lights. It has 64k bytes of memory.

Enter a recognized lowercase directive to control the simulator. Other lines, including those beginning with `#`, go to the guest with a trailing line feed. The guest decides how to echo or interpret them. There is no resident monitor at startup.

## Directives (to simulator)
The following directives are available to the user:

| Directive | Description and Action |
| ---------------  |  ---------------------------------------- |
| !!reset | Resets the CPU and clears RAM. Reload the program afterwards |
| !!run | Starts Z80 execution at the current Program Counter (PC) |
| !!pause | Pauses Z80 execution after the current instruction |
| !!step | Causes Z80 to get next instruction and execute it |
| !!exit | Halts program and exits the Z80 simulator |
| !!ledon3 | Turns on (Green) status light 3 |
| !!ledoff3 | Turns off (Red) status light 3 |
| !!switches | Reports closed bits without changing LEDs or acknowledging INTB |
| !!panel | Reports the backend and, on CPU1, the LED direction, output latch and IOCON |

## Commands (to Z80 monitor program)
[NOT YET IMPLEMENTED]
Proposed monitor commands follow.
| Command | Command and Action |
| ---------------  |  ---------------------------------------- |
| #d mmmm | (d)ump to the display the 256 bytes beginning at mmmm |
| #b mmmm | (b)reakpoint at the address mmmm |


# Design
Use the **Load at** field on the main screen to view or change the address for future program loads (default `0000`). Changing it does not move the program currently in memory. The **Display at** field changes the address shown in the memory view and remains independent of the program load address. The **Stack at** field changes the stack start address (i.e., bottom of stack) and updates the stack pointer (top of stack). The **PC** field sets the program counter immediately. The memory and stack panes are scrollable and will shrink and expand as you resize the main window. Use the **Load Program** button to load a raw Z80 binary from a file on the host at the selected program load address. A binary can also be loaded at startup with `-program <path>`. Relative paths start in the working directory.

## Terminal Pane and Z80 Programs

The **Terminal** pane combines Z80 output and the input line in one scrolling transcript. Press Enter to submit and echo the complete line, raise the terminal input interrupt, and return to a blank prompt at the bottom.

There are two ways I could have gone with the terminal. One would be to simulate the Z80 implementing its own terminal handler where it constantly polls the terminal port for the next character and then takes action. The second is to assume that we have an existing terminal device that supplies lines of text terminated by a newline (0x0A) character and an interrupt to notify the processer it has input. The first way would be fun, but not real interesting. The second way gets the entire terminal out of the way and lets us write other code that does moe complex things while exercising the interrupt handling of the simulator. I chose the second methof, so that the keyboard entry can send commands to either the simulator (zen80g) or to the Z80 itself. Recognized directives stay on the host. Starting with a '#' hash character will send it and subsequent characters to the Z80 interrupt handler with a Mode 2 maskable interrupt. It is up to the Z80 to handle the parsing and actions commanded by the line. If neither lead character is provided, the line is just sent to the Z80 with an interrupt and it can do what it wants -- use it as input data, etc.

Enter ordinary text in the **Terminal Input** field and press Enter to submit the complete line. The submitted line can be either a Directive to the zen80 simulator or a Command to the simulated Z80 processor (for instance, a monitor you loaded). The input device raises a maskable interrupt only after Enter submits the line. The Z80 program running in the simulator reads a line of characters when it receives a Mode 2 interrupt and reads the terminal from I/O port `01` using `IN A,(1)`. Each submitted line, including an empty line, ends with line feed (`0x0A`). The Z80 interrupt handler should write (echo) the byte in A to the Terminal Output with `OUT (1),A`. Directives such as `!!run`, `!!pause`, `!!step`, `!!reset`, and `!!exit` remain simulator commands and are not queued as text to the Z80. Therefore, simulator Directives do not generate an interrupt and are not seen by the Z80. Lines beginning with '#' are passed through to the Z80 code and should be handled as Commands to a simulated monitor in the Z80. All other keystrokes are passed on to the Z80 interrupt handler when Enter is pressed. A terminal input string passed to the Z80 always ends in a newline (0x0A), so it can be used to check for end of input by the interrupt handler. A sample z80 program with interrupt handler is provided in this distribution named [monitor.asm](sampleZ80code/monitor.asm).

Since this is a GUI-based project, the main() function will be the user presentation with a grid-style layout on the terminal so it can be run without having a desktop environment. Button widgets on the GUI will support Single-Step, Run, and other zen80 functions. A section of the grid display will provide hex and ASCII inspection of the Z80 memory. Z80 register content will be updated in real-time. Memory, Register, and Stack panes are updated every 100 milliseconds. I'm adding the ability to load assembled object code from a file directly into the Z80 memory at a specified address. I will attempt to keep this project linked to the z80 project to take advantage of any updates it provides.

Builds are included for MacOS and 32-bit and 64-bit Raspberry Pi processors.

## Interrupt Timer
Implemented the timer service in configurecpu.go. It starts automatically at 500 ms, requests Z80 interrupt vector 0x00 each tick, and uses port 0 to read or set the interval in 10 ms units (5 = 50 ms). Writing 0 disables future ticks; reading port 0 acknowledges a pending timer interrupt.

The service is stopped when the simulator exits. Added timer tests and updated README.md. Standard, Raspberry Pi-tagged, and race-detector test suites all pass.

# Development Environment
Development is in Visual Studio Code on a MacBook Air M4 running macOS Golden Gate 27.x using go 1.27.x.

Z80 assembly code is cross-compiled using the open source tool [z88dk](https://github.com/z88dk/z88dk.git). Code is composed in VSCode, assembled using z88db-z80asm from <filename>.asm into object code <filename>.o and listing <filename>.lis. The <filename>.o file is loaded into zen80g simulator and executed.

# Screenshots
<img src="images/screen1.png" alt="zen80g Terminal Screen" width="700">

<img src="images/screen2.png" alt="zen80g Terminal Screen" width="700">

# Assembling sample programs
I'm still learning the capabilities of z88dk. The following command tries out a bunch of the output features. Since this simulator is not based on any real model, I use the `-b` option to declare a raw binary with no special header on the file.
`z88dk-z80asm -l -b -m -g -o=monitor.o monitor.asm`

To regenerate the checked-in raw image, listing and symbols, run `pasmo -d monitor.asm monitor.o monitor.map > monitor.lis` in `sampleZ80code`. The monitor is standalone.

The -b option tells the assembler to generate plain binary output without any system headers used by specific simulators.
## Assembler command line options
```
% z88dk-z80asm -h

Z80 Macro Assembler 26608-d64554bf75-20261025
(c) InterLogic 1993-2009, Paulo Custodio 2011-2026

Usage:
  z80asm [options] { @<modulefile> | <filename> }

  [] = optional, {} = may be repeated, | = OR clause.

  To assemble 'fred.asm' use 'fred' or 'fred.asm'

  <modulefile> contains list of file names of all modules to be linked,
  one module per line.

  File types recognized or created by z80asm:
    .asm   = source file
    .o     = object file
    .lis   = list file
    .bin   = Z80 binary file
    .sym   = symbols file
    .map   = map file
    .reloc = reloc file
    .def   = global address definition file

Help Options:
  -h                    Show help options
  -v                    Be verbose

Preprocessor Options:
  -IXIY                 Swap IX and IY registers
  -I[=]DIR              Add directory to include search path
  -D[=]SYMBOL[=VALUE]   Define a static symbol in decimal or hex
  -ucase                Convert identifiers to upper case
  -raw-strings          Double-quoted strings may include any character
                        except double quotes
  -m4[=]OPTIONS         Pass options to the m4 subprocess

Code Generation Options:
  -m[=]CPU              Assemble for the specified CPU, default z80, one of:
                        *, 8080, 8080_strict, 8085, 8085_strict, 
                        ez80, ez80_strict, ez80_z80, ez80_z80_strict, 
                        gbz80, gbz80_strict, 
                        kc160, kc160_strict, kc160_z80, kc160_z80_strict, 
                        r2ka, r2ka_strict, r3k, r3k_strict, r4k, r4k_strict, 
                        r5k, r5k_strict, r6k, r6k_strict, 
                        r800, r800_strict, 
                        vm1, vm1_strict, 
                        z180, z180_strict, z80, z80_strict, z80n, z80n_strict
  -no-synth             Do not assemble synthetic opcodes
  -float[=]FORMAT       Set default float format, one of:
                        genmath, math48, ieee16, ieee32, ieee64,
                        z80, zx81, zx, z88, mbfs, mbf40, mbf64, am9511
  -opt-speed            Optimize for speed
  -debug                Add debug info to map file

Libraries:
  -L[=]DIR              Add directory to library search path
  -x[=]FILE[.lib]       Create a library file.lib
  -l[=]FILE[.lib]       Use library file.lib

Binary Output:
  -O[=]DIR              Output directory
  -o[=]FILE             Output binary file
  -b                    Assemble and link/relocate to file.bin
  -split-bin            Create one binary file per section
  -d                    Assemble only updated files
  -R                    Create relocatable code
  -reloc-info           Generate binary file relocation information
  -r[=]ADDR             Relocate binary file to given address in decimal or hex
  -f[=]BYTE             Default value to fill in DEFS in decimal or hex

Output File Options:
  -s                    Create symbol table file.sym
  -l                    Create listing file.lis
  -m                    Create address map file.map
  -g                    Create global definition file.def

Appmake Options:
  +zx81                 Generate ZX81 .P file, origin at 16514
  +zx                   Generate ZX Spectrum .tap file, origin defaults to
                        23760 (in a REM), but can be set with -rORG >= 24000
                        for above RAMTOP
```
# Running sample programs
`zen80g -program monitor.o`

# Adding simulated devices to the zen80g virtual machine

Register each source once in priority order. The controller presents the first pending vector when the CPU accepts INT. The vector selects a **table entry** containing the handler address. Reading the vector leaves the request pending.

## Example for an 8-switch input

In [configurecpu.go](src/configurecpu.go) the switch block uses port 3 and vector 0x06. Given a configured switch reader, controller and handler address, the equivalent setup inside a function returning an error is:

```go
switchIRQ, err := controller.RegisterInterruptSource("switches", 0x06)
if err != nil {
    return err
}
registerSwitchBlockIO(controller, switches, switchIRQ)
return controller.InstallMode2Handler(mem, cpu.I, 0x06, switchHandlerAddress)
```

Call `switchIRQ.Request()` on a switch event. The guest handler reads the byte with `IN A,(3)`. The registered read handler clears this source on success. A program that supplies its own table can put the handler word there directly.

# Physical Raspberry Pi Design

See the [CPU1 panel and power drawings](CPU1.md). See the [current port map](#cpu1-interrupt-map) for guest vectors and Pi pins.
