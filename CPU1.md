# CPU1 on the bench

CPU1 is my Raspberry Pi Zero 2 W build of [Z80Workbench](README.md).
The Pi runs the Z80 simulation and owns the bus. I build on a Mac and
transfer the files, then run on the Pi without the Mac. Use a local
terminal or an SSH session to interact with the program.

I’ve checked LED commands, switch tracking, keypad interrupts, LCD
scrolling, statistics restoration and the corrected keypad line handling
on CPU1. The clock loop measured about 15–16 simulated MHz on my box.
Use the checklist below to verify your wiring and any external devices.

**Power down before rewiring.** Older binaries that use a separate LED
block at 0x20 must stay off this bus. They can drive the keypad lines.

## Power and I²C

```mermaid
flowchart TB
  supply["Regulated 5 V"] -->|PWR micro-USB| pi["Pi Zero 2 W"]
  pi -->|3.3 V| lv["3.3 V domain"]
  supply --> hv["5 V domain"]
  pi <-->|"I2C-1 · SDA 3 · SCL 5"| bus["3.3 V bus"]
  bus <--> keys["TK85 · PCF8574 · 0x20"]
  bus <--> panel["MCP23017 · 0x21"]
  bus <--> shift["Bidirectional SDA and SCL shifter"]
  shift <-->|5 V bus| lcd["Hosyond 20 × 4 · PCF8574 · 0x27"]
  lv --> keys
  lv --> panel
  lv -->|LV| shift
  hv -->|HV| shift
  hv --> lcd
  ground["Common ground"] --- pi
  ground --- keys
  ground --- panel
  ground --- shift
  ground --- lcd
```

Arrows show supply domains and signal paths. Verify actual rail taps,
fusing, meter routing and pull-ups on each side of the shifter on your build.
Keep 5 V pull-ups away from Pi GPIO. Addresses below are seven-bit.

## Front panel

```mermaid
flowchart LR
  rail["3.3 V"] --> r["One resistor per LED"] --> leds["LEDs 0…7"] -->|sink low| a["GPA0…7"]
  b["GPB0…7 with pull-ups"] --- sw["SPST switches 0…7"] --- g["GND"]
  subgraph mcp["0x21"]
    a
    b
    b --> change["Change on B"]
    ia["INTA · A interrupt disabled"]
    change --> ib["INTB"]
  end
  ia -->|open drain| p17["BCM17 · pin 11"]
  ib -->|open drain| p27["BCM27 · pin 13"]
  xa["Connector INTA"] --> p24["BCM24 · input"]
  xb["Connector INTB"] --> p23["BCM23 · input"]
  p25["BCM25 · pin 22"] --- button["Momentary"] --- g
```

| Connection | Header or device | Meaning |
|---|---|---|
| I²C-1 SDA / SCL | BCM2 / BCM3, pins 3 / 5 | 3.3 V at Pi |
| LEDs | 0x21 GPA0–7 | Low lights the corresponding LED |
| Switches | 0x21 GPB0–7 | Closed to ground reads low, logical 1 |
| INTA / INTB | BCM17 / BCM27, pins 11 / 13 | Separate open-drain active-low inputs |
| External INTA / INTB | BCM24 / BCM23 | Separate pulled-up inputs, active low |
| Button | BCM25, pin 22 | Pulled up, pressed low, 30 ms debounce |
| Keypad | 0x20 | Polled 4 × 4 matrix |
| LCD | 0x27 | 20 columns × 4 rows on translated side |

### Adding a device

The front connector brings out I²C and two interrupt inputs. Verify the
connector pin order, supply, common ground, logic levels and pull-ups on
your own panel before connecting a module. The drawing gives the Pi
signals, not a mating connector pinout. Keep addresses 0x20, 0x21 and
0x27 free for the existing devices. Use a compatible active-low signal
on each populated interrupt input. Never drive a Pi GPIO with 5 V.

IN 07 and IN 08 acknowledge simulated requests and read sampled levels.
Your driver still needs to read the peripheral and clear its own interrupt
condition. The current guest ports do not provide arbitrary I²C transactions.

## Guest map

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

An
assertion latches a request. IN 04, 07 or 08 returns the current level
(1 asserted, 0 released) and clears only that source, even if the pulse
has already ended. A held input must release before requesting again.
Only the button gets 30 ms debounce. IN 06 consumes one latched key.
An unread key is retained on overrun and the new press is discarded with an error.
No key enters the terminal queue. Writes to ports 3, 4 and 6–8 have no effect.
Virtual mode provides the same ports. Use `!!key D` and `!!setswitches 81`
for test input. Button and external levels stay idle.

IM 2 priority follows this table. With I=01, provide eight little-endian
handler addresses at 0100–010F. Multiple events on one line coalesce until
acknowledged. A vector fetch or RETI alone leaves the source pending.
GPIO sampling is nominally every 5 ms. Short pulses can be missed. Hold
external requests long enough to be sampled and verify 3.3 V compatibility,
ground and pull-ups first. The Pi configures these pins as inputs only.

### Independent interrupt setup

1. Start from reset in BANK=0. Disable both interrupt enables, make both
   ports inputs and clear polarity inversion. Set IOCON=0x04 (MIRROR clear,
   open drain). Leave GPINTENA=0. Preload OLATA=0xFF **before** enabling A outputs. Enable
   pull-ups on B only, set INTCONB=0, sample GPIOB then enable GPINTENB=0xFF.
2. Read INTFB before clearing anything. For a pending change read INTCAPB
   for the first snapshot (clears the interrupt), then GPIOB for current
   levels (also a clearing read). Check again for changes. INTFB is latched evidence of
   a B interrupt even if the GPIO sample missed the assertion. GPIO27
   alone without flags causes a refresh, never a fabricated request.
3. GPIO17 alone requests vector 04 on a sampled assertion. GPA0–7 are
   outputs and cannot generate interrupt-on-change on ordinary LED writes.
   This line is normally idle. Never switch GPA to input to generate a test
   interrupt. See [Microchip sections 3.6.1 and 3.6.4](https://ww1.microchip.com/downloads/en/DeviceDoc/20001952C.pdf#page=24).
   The earlier standalone mirror test used active-low LEDs and matching
   switch bits. Go follows switch changes without linking the interrupt lines.
4. Poll the keypad every 20 ms. Write 0xF0 and read the upper nibble, then write
   0x0F and read the lower. Decode E,D,B,7 as indices 0,1,2,3 respectively.
   Index `D#0*C987B654A321` by upper index + 4 × lower index. Require
   40 ms stable, reject ambiguous patterns and require release for a new press.
5. On orderly exit including SIGINT/SIGTERM, write and verify OLATA=0xFF,
   disable B interrupts, release keypad lines with 0xFF, clear the LCD
   and close resources. Report failures. LEDs went out on termination
   on the working box. A hard kill or lost bus cannot guarantee this.

## Trying the Go backend

Run the wiring checks below first. Use an authorized bench session with
exclusive access to the bus and GPIO lines. Stop other panel programs.
Confirm I²C-1 is enabled and your account can access the bus and GPIO.
Verify the backpack matches the PCF8574 layout used here (P0 RS, P1 RW,
P2 enable, P3 backlight high, P4–7 data). The code cannot detect swapped
modules or incorrect voltages.

Use the monitor and host from the same checkout. Keep test copies in a
separate directory so you can compare with a previous build. To run both
checks, create [the polling guest](README.md#keypad-echo-check) on the Mac
first. Quit the virtual program before proceeding. For 64-bit
Pi Linux, run on the Mac (replace cpu1 with the SSH destination as needed):

```sh
git rev-parse HEAD
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags raspberrypi -o /tmp/z80workbench ./src
go version -m /tmp/z80workbench
shasum -a 256 /tmp/z80workbench /tmp/key-lcd.bin sampleZ80code/monitor.o
ssh cpu1 'mkdir -p ~/panel-test'
scp /tmp/z80workbench /tmp/key-lcd.bin sampleZ80code/monitor.o cpu1:~/panel-test/
```

For 32-bit Pi Linux substitute `GOARCH=arm GOARM=6` for `GOARCH=arm64`.
On CPU1 compare the checksum before launching. No Go installation is needed.

```sh
cd ~/panel-test
sha256sum z80workbench key-lcd.bin monitor.o
chmod +x ~/panel-test/z80workbench
~/panel-test/z80workbench -hardware cpu1 -program ~/panel-test/key-lcd.bin
```

### Polling check with key-lcd.bin

This 15-byte guest polls port 6. It translates `#` to LF and writes port 5.
It has no interrupt handlers and sends no line to the terminal. This check
isolates the keypad scan and display from the monitor.

Enter `!!run`, press and release 1 through 5 and watch 12345 grow
on row four without scrolling. Press `#` to move 12345 to row three. Press
`#` again to scroll a blank line. Type 21 digits and check that only the
first 20 remain. Press `#` and verify that the next key starts at column one.
Press F2 and enter `!!lcd`. Verify live statistics, then press D and expect
a fresh display with just D on the bottom row. Exit before testing the monitor.
If the UI looks old, check the running process with `sha256sum /proc/PID/exe`
using its numeric PID. Launching without `-hardware cpu1` selects virtual mode.
A setup error stops the program. Check the error and wiring before retrying.
Service errors are logged to `~/log/z80workbench/z80workbench.log`.

| Function | Go behaviour |
|---|---|
| Start | Write zero to MCP register 05 (IOCONA in BANK=1, GPINTENB in BANK=0), then use BANK=0. Verify IOCON and the off latch before driving A. Then sample GPIOB and apply the full pattern to OLATA without requesting a guest interrupt |
| LED bank | OUT 02 writes raw active-low bits. IN 02 returns logical on bits from OLATA. Try `!!ledon0` and `!!ledoff0` through bit 7 |
| Switch bank | Poll both active-low pins and INTFB on a nominal 5 ms tick. Capture and clear hardware independently of guest execution. Recheck on the next tick, including after a failed snapshot |
| Guest ACK | A single pending vector 06 coalesces changes. IN 03 consumes the latest logical snapshot and clears the pending bit under the same lock. Host reads leave it pending |
| Host inspection | `!!switches` reads the snapshot. `!!panel` reads configuration and latch status. Neither writes LEDs or acknowledges a guest request |
| Host display | Four rows show CPU1 and logical switches, measured Z80 MHz, last flags and first capture, last accepted key and debounced button level. Changed text is painted incrementally. Rapid transitions may coalesce |
| Exit | `!!exit`, Exit, SIGINT, SIGHUP or SIGTERM stop polling before cleanup. Verify LEDs off, interrupts disabled, keypad released and LCD cleared. Check errors on stderr |

The keypad releases its lines after each scan, including failures.
See [guest LCD output](README.md#guest-lcd-and-keypad) for OUT 05 and statistics mode. Timing is best effort under Linux.
### Monitor interrupt check

On CPU1 run `~/panel-test/z80workbench -hardware cpu1 -program ~/panel-test/monitor.o`,
then enter `!!run`. TASK0 drains the terminal and keypad FIFOs. Timer ticks
are acknowledged silently by IN 00. Press F2 and verify each character echoes before Return, then look for the next `$ ` prompt
(IN 01). A genuine GPIO17 assertion alone reports status LEDs (IN 02).
Flip a switch (IN 03), press the button (IN 04) and tap a keypad key
(IN 06). The switch and button report in the terminal. The keypad ISR
handles vector 0A and echoes each accepted character on row four.
Press `1`, `2`, then `#`. The guest ends the typed row, prints `12` once
to the terminal and echoes it again to the LCD. Expect `12` on rows two
and three with row four blank. Try `D#` to check that the buffer reset.
If you get only one copy on the LCD and no terminal line, check which
guest you loaded. External
A and B report independently via IN 07 and IN 08 with compatible hardware.
Use mocks for INTA testing. LED writes do not trigger it. The guest must
be running to print messages. While paused, requests can coalesce even
though the panel continues tracking switches.

### Diagnosing a dark panel

Check for **Physical: CPU1, Raspberry Pi 2W** in the terminal border. **Virtual: simulated I/O** means LED
commands affect only memory, even on a tagged Pi build. With execution
paused, enter `!!panel`. Expect IODIRA=00 and IOCON=04. With all switches down at
startup, OLATA should read FF, then FE after `!!ledon0`, then FF after
`!!ledoff0`. The driver checks each latch write. An unchanged or unexpected
value warrants checking bus errors, competing programs and MCP setup.
A correct latch only verifies the register. Check output levels, supply,
polarity and LED wiring separately. Stop and power down before rewiring.

### Acceptance checklist

- [ ] Power off. Check ground continuity, LED orientation, resistor values
  against LED and expander current limits, address straps and shifter wiring.
  Verify idle voltages and pull-ups before connecting Pi signals.
- [ ] With one bus owner, verify 0x20, 0x21 and 0x27. Check for startup
  flashes and verify startup with switches 0 and 7 up. Expect OLATA=7E.
- [ ] Close each switch alone, then several. Check GPIO27, INTFB and
  vector 06. GPIO17 must stay idle. Run `!!switches` and confirm commanded
  LEDs stay unchanged by inspection. Turn on LED 5 manually with its switch down, flip switch 0 and verify LED 5 stays on. Move switch 5 up then down and verify LED 5 turns off. Use a mock for independent INTA assertion.
- [ ] Check all 16 legends via IN 06, held keys, release, ambiguous keys,
  button bounce, all four LCD rows and separate external requests on ports
  7 and 8 with compatible equipment. Verify independent acknowledgements.
  Repeat shutdown and restart under load.
- [ ] Compare guest port reads and writes to virtual traces. For a one-shot
  mirror test load the raw hex bytes `DB 03 2F D3 02 76` (IN, CPL, OUT,
  HALT) at 0000. Change a switch while paused and step three times.
  Verify the logical switch byte in A after IN and matching lights after OUT.
  With an instrumented handler, check that vector 06 stays pending until
  IN 03 even if another source is pending. Use a timer ACK or disable
  periodic ticks in interrupt-driven test code.

References for replication include the [Pi header](https://www.raspberrypi.com/documentation/computers/raspberry-pi.html#gpio),
[Microchip register descriptions](https://ww1.microchip.com/downloads/en/DeviceDoc/20001952C.pdf)
and [simulator interface](README.md).

### Clock display bench check

With the tagged build and wiring checked, create a continuous JP 0000 loop
using `printf '\303\000\000' > clock-loop.bin`. Start
`~/panel-test/z80workbench -hardware cpu1 -program clock-loop.bin` and enter `!!run`.
Check for a nonzero Z80 MHz reading on LCD row 2 and the terminal border
after one second. Allow for incremental LCD refresh between samples.
Press Pause and check both settle at 0.00. Toggle a switch while paused,
verify the matching LED, resume and check the rate returns. Exit and verify
cleanup. Repeat the monitor interrupt check above. HALT between short
handlers normally reads zero. See [measurement details](README.md#actual-z80-mhz).
