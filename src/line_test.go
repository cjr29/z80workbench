package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestGuestLines(t *testing.T) {
	oldL, oldS := leds, switches
	defer func() { leds, switches = oldL, oldS }()
	selectDevices("virtual")
	if e := configureCPU(); e != nil {
		t.Fatal(e)
	}
	timerServiceInstance.Stop()
	file := "../sampleZ80code/monitor.o"
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	mem.Load(0, data)
	var out bytes.Buffer
	terminalDevice.SetOutputHandler(func(b byte) { out.WriteByte(b) })
	run := func() {
		for i := 0; i < 4000; i++ {
			cpu.INT = interruptController.HasPendingInterrupt()
			cpu.Step()
		}
	}
	run()
	t.Logf("idle PC=%04x SP=%04x flags=%02x irqEnabled=%v", cpu.PC, cpu.SP, cpu.F, cpu.IFF1)
	key := func(c byte) {
		if e := panelInputs.PressKey(c); e != nil {
			t.Fatal(e)
		}
		run()
	}
	expect := func(a, b, c, term string) {
		r, g, _ := panelInputs.LCD.Snapshot()
		if !g || strings.TrimSpace(r[1]) != a || strings.TrimSpace(r[2]) != b || strings.TrimSpace(r[3]) != c || out.String() != "$ "+term || interruptController.HasPendingInterrupt() {
			t.Fatalf("pc=%04x sp=%04x LCD=%q term=%q pending=%v", cpu.PC, cpu.SP, r, out.String()[:min(80, out.Len())], interruptController.HasPendingInterrupt())
		}
	}
	key('1')
	expect("", "", "1", "")
	key('2')
	expect("", "", "12", "")
	key('#')
	expect("12", "12", "", "\n12\n$ ")
	full := "12345678901234567890"
	for _, c := range full + "A" {
		key(byte(c))
	}
	expect("12", "12", full, "\n12\n$ ")
	key('#')
	want := "\n12\n$ " + "\n" + full + "\n$ "
	expect(full, full, "", want)
	key('#')
	expect("", "", "", want+"\n\n$ ")
	key('D')
	key('#')
	expect("D", "D", "", want+"\n\n$ \nD\n$ ")
	terminalDevice.QueueLine("Hello")
	run()
	expect("D", "D", "", want+"\n\n$ \nD\n$ Hello\n$ ")

	// Latch the next key while the guest is printing the previous line.
	injected := false
	terminalDevice.SetOutputHandler(func(b byte) {
		out.WriteByte(b)
		if !injected {
			injected = true
			if err := panelInputs.PressKey('B'); err != nil {
				t.Fatal(err)
			}
		}
	})
	key('A')
	key('#')
	expect("A", "A", "B", want+"\n\n$ \nD\n$ Hello\n$ \nA\n$ ")
	key('#')
	expect("B", "B", "", want+"\n\n$ \nD\n$ Hello\n$ \nA\n$ \nB\n$ ")
}
