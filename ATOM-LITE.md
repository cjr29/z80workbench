# ATOM Lite serial firmware

On January 1 the original C008 ESP32-PICO-D4 rev 1.1 passed serial echo,
RGB and button tests on the previous main firmware. The new clock commands
have been tested in simulation and still need a board check.
Use the original **M5Stack ATOM Lite C008** (ESP32-PICO-D4, Xtensa LX6,
4 MB flash). The S3 and C3 have different peripherals and pin maps.

## Build on the Mac

With Go and TinyGo on the VS Code terminal PATH, choose **Tasks: Run Task**
and **Build for ATOM Lite**. The task only builds. The equivalent command
from the repository root is

```sh
tinygo build -target=esp32-mini32 -tags atomlite -size=short -o obj/z80workbench-atom-lite.bin .
```

The final dot selects the root [firmware entry point](atom_main.go).
Go includes that file only when all three build tags match. TinyGo supplies
`tinygo` and the board target supplies `esp32`. We supply `atomlite`.
The regular builds still use `./src`. The [guest bus](internal/atom/bus.go)
has no hardware imports, so `go test ./internal/atom -v` runs on a Mac.

TinyGo 0.45.0 with Go 1.27.5 produced a 231,704-byte ESP32 image.
The esp32-mini32 target inherits esp32-coreboard-v2 and esp32, using
the original Xtensa core and flash XIP. The image header selects DIO,
80 MHz and a 2 MB flash setting within the module's 4 MB. Verify boot on
the actual board. TinyGo reported 143,824 bytes flash sections and 77,036
bytes static RAM including 64 KiB guest RAM. Runtime memory usage varies.

## First board check

1. Use a USB data cable. Identify the new serial device by comparing
   `ls /dev/cu.*` before and after connection. Close Termius before flashing.
   Back up any existing firmware you want to keep. Flashing replaces it.
2. Only when ready, substitute the actual port below. TinyGo rebuilds and
   uses its ESP32 flasher to select the bootloader offset.

   ```sh
   tinygo flash -target=esp32-mini32 -tags atomlite -port /dev/cu.YOUR_PORT .
   ```

   If TinyGo flashing fails, close Screen or Termius first. For the original
   4 MB C008 only, replace the port below and use the slower fallback.

   ```sh
   tinygo build -target=esp32-mini32 -tags atomlite -o obj/z80workbench-atom-lite.bin .
   esptool --chip esp32 --port /dev/cu.YOUR_PORT --baud 57600 --no-stub write-flash --no-compress --flash-size 4MB 0x1000 obj/z80workbench-atom-lite.bin
   ```

3. In Termius on the Mac open that serial device at **115200, 8N1**,
   no flow control, local echo off. Reset the board. After any ROM boot
   text expect `Z80Workbench ATOM Lite`. UART0 uses TX GPIO1 and RX GPIO3
   via the USB serial bridge. The Mac supplies terminal input.
4. The embedded [monitor.o](sampleZ80code/monitor.o) starts at PC 0.
   No `!!run` is needed. Wait for `$ `, type Hello slowly and watch each key
   appear before Return. Press Return for a fresh prompt without a second echo. Try a blank line, 80 characters and 81 characters.
   The last should report `Line rejected`. Test the next valid line too.
5. Confirm TASK1 changes the pixel about once a second. Press and hold the
   button. Expect one `Detected a button state change.` message, then
   release and press again. Check that terminal input and rotation continue.

6. At the prompt enter `#HELP`, then `#TIME` (unset after boot).
   Enter `#SETTIME 2028-02-28 23:59:58`, wait three seconds and try
   `#TIME` again. Expect February 29. An invalid date must leave the
   clock running. See the [clock protocol](README.md#monitor-commands-and-clock).

## What the guest sees

Ports use the low address byte. Interrupt priority is timer, UART, button.
A wall-clock poll continues during HALT. The radio stays off.

| Port | IM 2 | Behavior |
|---|---|---|
| 0 | 00 | 500 ms initially. OUT sets units of 10 ms, zero stops future ticks. IN reads interval and acknowledges. Late ticks coalesce. |
| 1 | 02 | IN reads one byte. OUT sends serial text, expanding LF to CRLF. |
| 9 | none | OUT 0 legacy, 1 character mode, 3 pause terminal interrupts. |
| 10, 11 | none | RTC control/status and timestamp data. |
| 2 | none | Active-low OUT, logical IN. Writes never create interrupts. |
| 4 | 08 | Active-low GPIO39 with board pull-up. A 25 ms stable press requests service. IN reads current pressed level (1/0) and acknowledges. |
| 3, 5–8 | none | No switches, LCD, keypad or external IRQs. Reads return zero and writes are ignored. |

The [monitor selects character mode](README.md#follow-a-keystroke-through-the-monitor).
Older programs still start in line mode. Use `screen /dev/cu.YOUR_PORT 115200`
as an alternative to Termius. Keep local echo off. CR, LF and CRLF submit
once. Backspace and DEL edit in the guest. Test a blank Return, 78 characters
plus one more to force a wrap, and Backspace across that boundary.
The earlier line-mode firmware booted on an ESP32-WROOM-32 DevKit. Its
unconnected GPIO39 can float and report spurious button presses. This build
still needs a physical retest. On hardware RX errors press Enter to resynchronize and retype the line.
Pace input, especially pasted text, since there is no flow control.

The lowest lit bit selects red, orange, yellow, green, cyan, blue, magenta
or white in order from bit 0 to 7. Zero turns the pixel off. The firmware
uses RMT channel 0 on GPIO27 for the SK6812, with 24 GRB bits at 800 kHz.
Verify color order, pulse timing, reset behavior and sustained serial load
on hardware. No desktop UI, Pi drivers, Grove devices or networking are used.

References: [M5Stack button](https://github.com/m5stack/M5Atom/blob/master/src/M5Atom.h),
[pixel pins](https://github.com/m5stack/M5Atom/blob/master/src/utility/LED_DisPlay.h),
[GRB order](https://github.com/m5stack/M5Atom/blob/master/src/utility/LED_DisPlay.cpp),
[ESP32 signal matrix](https://github.com/espressif/esp-idf/blob/v5.4/components/soc/esp32/include/soc/gpio_sig_map.h)
and [RMT memory](https://github.com/espressif/esp-idf/blob/v5.4/components/soc/esp32/ld/esp32.peripherals.ld).
