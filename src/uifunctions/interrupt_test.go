package uifunctions

import (
	"testing"

	"github.com/rivo/tview"

	"github.com/cjr29/z80workbench/src/devices"
	"github.com/ha1tch/zen80/memory"
	"github.com/ha1tch/zen80/z80"
)

func TestInterruptLineTracksAllPendingSources(t *testing.T) {
	controller := devices.NewInterruptController()
	cpu := z80.New(memory.NewRAM(), controller)
	switchSource, err := controller.RegisterInterruptSource("switches", 0x02)
	if err != nil {
		t.Fatal(err)
	}
	terminal := devices.NewTerminalDevice()
	if _, err := controller.RegisterDevice("terminal", 0x01, 0, 0, terminal); err != nil {
		t.Fatal(err)
	}

	updateInterruptLine(cpu, controller)
	if cpu.INT {
		t.Fatal("interrupt line should be low when no source is pending")
	}

	terminal.QueueLine("A")
	switchSource.Request()
	updateInterruptLine(cpu, controller)
	if !cpu.INT {
		t.Fatal("pending sources should assert the interrupt")
	}
	controller.In(0)
	controller.In(0)
	updateInterruptLine(cpu, controller)
	if !cpu.INT {
		t.Fatal("draining terminal input should not clear another source's interrupt")
	}
	switchSource.Clear()
	updateInterruptLine(cpu, controller)
	if cpu.INT {
		t.Fatal("clearing the final pending source should deassert the interrupt")
	}
}

func TestZ80OutWritesAccumulatorToTerminal(t *testing.T) {
	mem := memory.NewRAM()
	controller := devices.NewInterruptController()
	status := tview.NewTextView()
	output := NewTerminalOutputWriter(status)
	terminal := devices.NewTerminalDevice()
	terminal.SetOutputHandler(output.WriteCharacter)
	if _, err := controller.RegisterDevice("terminal", 0x01, 0, 0, terminal); err != nil {
		t.Fatal(err)
	}
	mem.Load(0x0100, []uint8{0xD3, 0x00}) // OUT (0),A
	cpu := z80.New(mem, controller)
	cpu.PC = 0x0100
	cpu.A = 'Z'

	cpu.Step()
	output.Flush()
	if got, want := status.GetText(true), "Z"; got != want {
		t.Fatalf("terminal text = %q, want %q", got, want)
	}
}
