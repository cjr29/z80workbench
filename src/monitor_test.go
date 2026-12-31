package main

import (
	"bytes"
	"github.com/cjr29/z80workbench/src/devices"
	"os"
	"testing"
	"time"
)

// Exercise the actual raw image and CPU, with every source pending before EI.
func TestMonitorIM2(t *testing.T) {
	oldLED, oldSW := leds, switches
	defer func() { leds, switches = oldLED, oldSW }()
	bus := &portBus{}
	bus.regs[19] = 255
	p, e := devices.OpenCPU1(bus, func() devices.PanelPins {
		return devices.PanelPins{INTA: true, INTB: true, Button: true, ExternalA: true, ExternalB: true}
	}, func(time.Duration) {})
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	leds, switches = p.Blocks()
	if err := configureCPU(); err != nil {
		t.Fatal(err)
	}
	timerServiceInstance.Stop()
	bus.regs[15], bus.regs[17], bus.regs[19] = 1, 254, 254
	stop := p.Start(panelInputs, func(e error) { t.Error(e) })
	deadline := time.Now().Add(time.Second)
	for !panelInputs.Keypad.IsPending() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	stop()
	timerServiceInstance.source.Request()
	terminalDevice.QueueLine("Hello")
	image, err := os.ReadFile("../sampleZ80code/monitor.o")
	if err != nil {
		t.Fatal(err)
	}
	mem.Load(0, image)
	var output bytes.Buffer
	terminalDevice.SetOutputHandler(func(v byte) { output.WriteByte(v) })
	var vectors []byte
	for i := 0; i < 12000; i++ {
		cpu.INT = interruptController.HasPendingInterrupt()
		v := interruptController.GetInterruptVector()
		enabled := cpu.IFF1
		cycles := cpu.Step()
		if enabled && cpu.INT && !cpu.IFF1 && cycles == 19 {
			vectors = append(vectors, v)
		}
		if (cpu.Halted && cpu.IFF1) && !interruptController.HasPendingInterrupt() && len(vectors) > 0 {
			break
		}
	}
	if !bytes.Equal(vectors, []byte{0, 2, 2, 2, 2, 2, 2, 4, 6, 8, 10, 12, 14}) || !cpu.Halted || cpu.SP != monitorSymbols(t)["TCB_TASK1@STACK_TOP"] || !cpu.IFF1 || interruptController.HasPendingInterrupt() {
		t.Fatalf("entries=%d first vectors=%x PC=%04x SP=%04x output=%q", len(vectors), vectors[:min(12, len(vectors))], cpu.PC, cpu.SP, output.String())
	}
	// Switch back from TASK1 after checking the eight original vectors.
	timerServiceInstance.source.Request()
	for i := 0; i < 4000; i++ {
		cpu.INT = interruptController.HasPendingInterrupt()
		cpu.Step()
		if cpu.Halted && cpu.IFF1 && !cpu.INT {
			break
		}
	}
	if !cpu.Halted || cpu.SP != monitorSymbols(t)["TCB_TASK0@STACK_TOP"] {
		t.Fatal("TASK0 failed to resume")
	}
	checkMonitorLCD(t)
	want := "$ \nStatus LEDs have changed.\n$ \nDetected a switch state change.\n$ \nDetected a button state change.\n$ \nExternal interrupt A received.\n$ \nExternal interrupt B received.\n$ Hello\n$ "
	if output.String() != want || leds.LogicalState() != 2 {
		t.Fatal(output.String(), leds.LogicalState())
	}
	// A later press must return to WAIT again.
	panelInputs.Button.Request()
	for i := 0; i < 2000; i++ {
		cpu.INT = interruptController.HasPendingInterrupt()
		cpu.Step()
		if (cpu.Halted && cpu.IFF1) && !cpu.INT {
			break
		}
	}
	if !(cpu.Halted && cpu.IFF1) || output.String() != want+"\nDetected a button state change.\n$ " {
		t.Fatal(output.String())
	}
}

func checkMonitorLCD(t *testing.T) {
	t.Helper()
	rows, guest, _ := panelInputs.LCD.Snapshot()
	const blank = "                    "
	// D echoes immediately while the guest waits for #.
	if !guest || rows != [4]string{blank, blank, blank, "D" + blank[1:]} {
		t.Errorf("guest=%v LCD=%q", guest, rows)
	}
}
