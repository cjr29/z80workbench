package main

import (
	"strings"
	"testing"
)

func TestKeypadToLCD(t *testing.T) {
	oldLED, oldSW := leds, switches
	defer func() { leds, switches = oldLED, oldSW }()
	if _, err := selectDevices("virtual"); err != nil {
		t.Fatal(err)
	}
	if err := configureCPU(); err != nil {
		t.Fatal(err)
	}
	timerServiceInstance.Stop()
	const keys = "0123456789ABCD*#"
	// IN 06, OUT 05, LD A,LF, OUT 05
	mem.Load(0, []byte{0xdb, 6, 0xd3, 5, 0x3e, 10, 0xd3, 5})
	for i := range keys {
		if panelInputs.PressKey(keys[i]) != nil || panelInputs.PressKey('A') == nil {
			t.Fatal("overrun")
		}
		if interruptController.GetInterruptVector() != 10 {
			t.Fatal(i)
		}
		cpu.PC = 0
		cpu.Step()
		if cpu.A != keys[i] {
			t.Fatal(i, cpu.A)
		}
		for j := 0; j < 3; j++ {
			cpu.Step()
		}
		if interruptController.HasPendingInterrupt() {
			t.Fatal(i)
		}
	}
	rows, guest, _ := panelInputs.LCD.Snapshot()
	if !guest || strings.Join(strings.Fields(strings.Join(rows[:], "")), "") != "D*#" || interruptController.In(6) != 0 {
		t.Fatal(rows)
	}
}
