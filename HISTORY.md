# Project notes and history

[Current instructions](README.md) · [CPU1 wiring](CPU1.md)

These images and measurements record earlier builds. Use the current guest map before wiring hardware.

<img src="images/blockdiagram.png" alt="zen80g System Diagram" width="700">
## Screenshots
<img src="images/screen1.png" alt="zen80g Terminal Screen" width="700">

<img src="images/screen2.png" alt="zen80g Terminal Screen" width="700">

## Interactive timing check

Median milliseconds from sending `!!run` through receiving the final three
braces in a 160 × 50 xterm-compatible pseudo-terminal, three alternating
runs per case on shared Linux amd64 (AMD EPYC 9V74, Go 1.27.3).

| Guest | Virtual before optimization | Virtual updated | Mock CPU1 updated |
|---|---:|---:|---:|
| Counted loop | 1098 | 431 | 430 |
| 64 terminal A characters | 162 | 40 | 39 |

Build with `go build -o z80workbench ./src`. Create a raw file with the following
hex bytes, then launch `./z80workbench -program loop.bin` and enter `!!run`.

```sh
python3 -c 'open("loop.bin","wb").write(bytes.fromhex("3e7ed301d301d301 16400100000b78b1c20d0015c20a00 3e7dd301d301d30176"))'
```

Replace the middle group with `06403e41d30110fa` for the output case.
Both tests print three tildes first and halt after the braces. These times
include terminal rendering and redraw phase. The mock used an in-memory
register bus and simulated GPIO with the CPU1 poller running. Neither the
mock nor these host timings predict real Pi or I²C performance.

## Release notes

### Z80Workbench 3.0.8

The module, terminal title, logs and build targets now use Z80Workbench.
The three packaged executables are in `obj/`. Guest programs, interrupt
vectors and CPU1 wiring are unchanged. See [upgrading](README.md#building-and-upgrading).

### Z80Workbench 3.0.7

This repository starts with a source snapshot of the existing project.
The earlier name, zen80g, appears in screenshots and release notes.
The current monitor handles keypad lines in guest RAM. The host exposes
one unread key at a time. See the [current device map](README.md#guest-ports-and-interrupts).

### v3.0.0 — CPU1 hardware (historical)

#### Migrating a Pi installation

The legacy GPIO12 adapter has been removed. A Pi build now starts with virtual devices. To use the completed CPU1 panel, build with `go build -tags raspberrypi -o z80workbench ./src` on Linux ARM or ARM64 and start with `./z80workbench -hardware cpu1`. Update launch scripts accordingly. The old separate LED and switch boards are no longer supported.

Guest ports 0–3 and their interrupt assignments are unchanged. The MCP23017 at 0x21 drives the LEDs and reads the switches. In v3.0.0 the LCD, keypad and button were host-only.

Chris reported successful runs on macOS and the physical CPU1. The [bench checklist](CPU1.md#acceptance-checklist) remains available for detailed verification.

### Earlier releases

These notes describe earlier releases. GPIO12 and the separate switch block belong to the older design.

v2.4.0 - Activated the switch block service. 8 switches connected to a PCF8574 controller will generate an interrupt to Raspberry Pi port GPIO12. The zen80g software will latch that interrupt until it is handled by the program or cleared by the program. Switch states are reflected in the status lights on the virtual panel in the UI.

v2.3.0 - Supports Mac via virtual devices rather than physical I2C hardware. Current build supports I2C devices on Raspberry Pi arm and arm64 only. All other builds use virtual devices.

v2.0.0 - Simulated I/O devices use port 0 for the timer, port 1 for the terminal/keyboard, port 2 for the 8-LED controller, and port 3 for the 8-switch input.

v1.0.0 - The main branch is a stable release of the GUI front-end to zen80 simulator. The dev branch is being used to work on new features, including simulators for I/O devices like mass storage, LEDs, and switches. I am also working on implementing a full multi-tasking custom OS on top of the simulator. The monitor.asm is the first step, serving as a "boot-loader" and simulated ROM-based monitor. That is still under development.

This is, after all, a hobby project!

## Adding simulated devices

Register each source once in priority order. The controller presents the first pending vector when the CPU accepts INT. The vector selects a **table entry** containing the handler address. Reading the vector leaves the request pending.

### Example for an 8-switch input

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


## Assembler notes

I'm still learning the capabilities of z88dk. The following command tries out a bunch of the output features. Since this simulator is not based on any real model, I use the `-b` option to declare a raw binary with no special header on the file.
`z88dk-z80asm -l -b -m -g -o=monitor.o monitor.asm`

For a separate Pasmo build, run `pasmo -d monitor.asm test.bin test.map > test.lis` in `sampleZ80code`. The monitor is standalone.

The -b option tells the assembler to generate plain binary output without any system headers used by specific simulators.
### Historical assembler command line options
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
