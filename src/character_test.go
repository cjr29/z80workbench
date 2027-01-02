package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCharacterConsole(t *testing.T) {
	oldL, oldS := leds, switches
	defer func() { leds, switches = oldL, oldS }()
	selectDevices("virtual")
	if err := configureCPU(); err != nil {
		t.Fatal(err)
	}
	timerServiceInstance.Stop()
	data, err := os.ReadFile("../sampleZ80code/monitor.o")
	if err != nil {
		t.Fatal(err)
	}
	mem.Load(0, data)
	var out bytes.Buffer
	terminalDevice.SetOutputHandler(func(c byte) { out.WriteByte(c) })
	keys := func(s string) {
		for _, c := range []byte(s) {
			terminalDevice.Key(c)
		}
	}
	run := func(want string) {
		t.Helper()
		for i := 0; i < 150000; i++ {
			cpu.INT = interruptController.HasPendingInterrupt()
			if cpu.Halted && !cpu.INT && cpu.IFF1 {
				break
			}
			cpu.Step()
		}
		if !cpu.Halted || terminalDevice.HasInput() || out.String() != want {
			t.Fatalf("PC=%04x output=%q want=%q", cpu.PC, out.String(), want)
		}
		out.Reset()
	}
	// A complete line queued before the mode switch must still be delivered.
	terminalDevice.QueueLine("boot")
	run("$ boot\n$ ")
	keys("a")
	run("a")
	keys("\b\x7fB\x7fC\r")
	run("\b \bB\b \bC\n$ ")
	keys("\n")
	run("")
	keys(strings.Repeat("abc\n", 55))
	run(strings.Repeat("abc\n$ ", 55))
	full := strings.Repeat("x", 78)
	keys(full + "y\bZ\n")
	run(full + "\ny\n$ " + full + "\nZ\n$ ")
	keys(strings.Repeat("X", 300) + "\n")
	run(strings.Repeat("X", 78) + "\nXX\nLine rejected\n$ ")
	keys("OK\n")
	run("OK\n$ ")
	keys("partial")
	terminalDevice.Reset()
	if terminalDevice.CharacterMode() || interruptController.HasPendingInterrupt() || terminalDevice.HasInput() {
		t.Fatal("stale RX on reset")
	}
	keys("ignored")
	terminalDevice.QueueLine("old")
	for _, v := range []byte("old\n") {
		if !interruptController.HasPendingInterrupt() || terminalDevice.In(1) != v {
			t.Fatal("legacy line")
		}
	}
	if interruptController.HasPendingInterrupt() {
		t.Fatal("legacy ACK")
	}
}

// A real tick during a cooperative loan must not also schedule a light update.
func TestTickDuringBorrowedInput(t *testing.T) {
	oldL, oldS := leds, switches
	defer func() { leds, switches = oldL, oldS }()
	selectDevices("virtual")
	if err := configureCPU(); err != nil {
		t.Fatal(err)
	}
	timerServiceInstance.Stop()
	image, err := os.ReadFile("../sampleZ80code/monitor.o")
	if err != nil {
		t.Fatal(err)
	}
	mem.Load(0, image)
	m := monitorSymbols(t)
	var out bytes.Buffer
	terminalDevice.SetOutputHandler(func(c byte) { out.WriteByte(c) })
	step := func() { cpu.INT = interruptController.HasPendingInterrupt(); cpu.Step() }
	idle := func(task byte) {
		t.Helper()
		for i := 0; i < 10000; i++ {
			step()
			if cpu.Halted && !interruptController.HasPendingInterrupt() && cpu.IFF1 {
				if mem.Read(m["CURRENT_TASK"]) != task || mem.Read(m["BORROWED"]) != 0 {
					t.Fatal("unexpected task or outstanding loan")
				}
				return
			}
		}
		t.Fatal("idle timeout")
	}
	idle(0)
	timerServiceInstance.source.Request()
	idle(1)
	terminalDevice.Key('x')
	for i := 0; i < 2000 && out.String() != "$ x"; i++ {
		step()
	}
	if mem.Read(m["BORROWED"]) != 1 || out.String() != "$ x" {
		t.Fatal("no loan")
	}
	timerServiceInstance.source.Request()
	idle(0)
	if leds.LogicalState() != 2 {
		t.Fatal("extra rotation")
	}
	timerServiceInstance.source.Request()
	idle(1)
	if leds.LogicalState() != 4 {
		t.Fatal("missed rotation")
	}
}

func TestHostClockAndKeypad(t *testing.T) {
	oldL, oldS := leds, switches
	defer func() { leds, switches = oldL, oldS }()
	selectDevices("virtual")
	if err := configureCPU(); err != nil {
		t.Fatal(err)
	}
	timerServiceInstance.Stop()
	image, err := os.ReadFile("../sampleZ80code/monitor.o")
	if err != nil {
		t.Fatal(err)
	}
	mem.Load(0, image)
	var out bytes.Buffer
	terminalDevice.SetOutputHandler(func(c byte) { out.WriteByte(c) })
	idle := func() {
		for i := 0; i < 30000; i++ {
			cpu.INT = interruptController.HasPendingInterrupt()
			if cpu.Halted && !cpu.INT {
				return
			}
			cpu.Step()
		}
		t.Fatal("monitor did not settle")
	}
	idle()
	terminalDevice.QueueLine("#SETTIME 2027-01-01 21:30:00")
	idle()
	if !strings.HasSuffix(out.String(), "Host clock is read-only\n$ ") {
		t.Fatal(out.String())
	}
	out.Reset()
	const layout = "2006-01-02 15:04:05"
	before := time.Now().Format(layout)
	terminalDevice.QueueLine("#TIME")
	idle()
	after := time.Now().Format(layout)
	if out.String() != "#TIME\n"+before+"\n$ " && out.String() != "#TIME\n"+after+"\n$ " {
		t.Fatal(out.String())
	}
	for _, k := range []byte("7#") {
		if err := panelInputs.PressKey(k); err != nil {
			t.Fatal(err)
		}
		idle()
	}
	rows, guest, _ := panelInputs.LCD.Snapshot()
	if !guest || strings.TrimSpace(rows[1]) != "7" || strings.TrimSpace(rows[2]) != "7" || !strings.HasSuffix(out.String(), "\n7\n$ ") {
		t.Fatal(rows, out.String())
	}
}
