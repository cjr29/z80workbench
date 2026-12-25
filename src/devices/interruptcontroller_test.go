package devices

import (
	"testing"

	"github.com/ha1tch/zen80/memory"
	"github.com/ha1tch/zen80/z80"
)

func TestInterruptControllerMode2Dispatch(t *testing.T) {
	mem := memory.NewRAM()
	controller := NewInterruptController()
	const (
		iRegister     = 0xE0
		vector        = 0xE3
		handler       = 0x1234
		returnAddress = 0x4567
	)
	if err := controller.SetMode2Handler(mem, iRegister, vector, handler); err != nil {
		t.Fatal(err)
	}

	cpu := z80.New(mem, controller)
	cpu.IM = 2
	cpu.I = iRegister
	cpu.IFF1 = true
	cpu.IFF2 = true
	cpu.INT = true
	cpu.PC = returnAddress
	cpu.SP = 0xFFFF

	if cycles := cpu.Step(); cycles != z80.IM2_CYCLES {
		t.Fatalf("Step() cycles = %d, want %d", cycles, z80.IM2_CYCLES)
	}
	if cpu.PC != handler {
		t.Fatalf("PC = %#04x, want handler %#04x", cpu.PC, handler)
	}
	if cpu.SP != 0xFFFD {
		t.Fatalf("SP = %#04x, want %#04x", cpu.SP, 0xFFFD)
	}
	if got, want := mem.Read(cpu.SP), uint8(returnAddress&0xFF); got != want {
		t.Fatalf("stack low byte = %#02x, want %#02x", got, want)
	}
	if got, want := mem.Read(cpu.SP+1), uint8(returnAddress>>8); got != want {
		t.Fatalf("stack high byte = %#02x, want %#02x", got, want)
	}
}

func TestInterruptControllerMode2RequiresMemory(t *testing.T) {
	controller := NewInterruptController()
	if err := controller.SetMode2Handler(nil, 0xE0, 0xFF, 0x1234); err == nil {
		t.Fatal("SetMode2Handler(nil, ...) returned nil error")
	}
}

func TestInterruptSourcesArbitrateByRegistrationOrder(t *testing.T) {
	controller := NewInterruptController()
	controller.SetInterruptVector(0x01)
	first, err := controller.RegisterInterruptSource("switches", 0x12)
	if err != nil {
		t.Fatal(err)
	}
	second, err := controller.RegisterInterruptSource("timer", 0x24)
	if err != nil {
		t.Fatal(err)
	}
	terminal := NewTerminalDevice()
	if _, err := controller.RegisterDevice("terminal", 0x01, 0x00, 0x00, terminal); err != nil {
		t.Fatal(err)
	}
	terminal.QueueLine("T")

	first.Request()
	second.Request()
	if got := controller.GetInterruptVector(); got != 0x12 {
		t.Fatalf("GetInterruptVector() = %02X, want first source vector 12", got)
	}
	first.Clear()
	if got := controller.GetInterruptVector(); got != 0x24 {
		t.Fatalf("GetInterruptVector() = %02X, want second source vector 24", got)
	}
	second.Clear()
	if got := controller.GetInterruptVector(); got != 0x01 {
		t.Fatalf("GetInterruptVector() = %02X, want terminal vector 01", got)
	}
	controller.In(0)
	controller.In(0)
	if controller.HasPendingInterrupt() {
		t.Fatal("no interrupt sources should remain pending")
	}
	if got := controller.GetInterruptVector(); got != 0x01 {
		t.Fatalf("GetInterruptVector() with no pending source = %02X, want default vector 01", got)
	}
}

func TestInterruptSourceRejectsDuplicateNames(t *testing.T) {
	controller := NewInterruptController()
	if _, err := controller.RegisterInterruptSource("switches", 0x12); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.RegisterInterruptSource("switches", 0x24); err == nil {
		t.Fatal("registering a duplicate interrupt source returned nil error")
	}
	if _, err := controller.RegisterInterruptSource("terminal", 0x24); err != nil {
		t.Fatalf("registering a non-reserved source name returned error: %v", err)
	}
}

func TestPendingInterruptSourceSelectsMode2Handler(t *testing.T) {
	mem := memory.NewRAM()
	controller := NewInterruptController()
	const (
		iRegister       = 0xE0
		terminalVector  = 0x01
		switchVector    = 0x12
		terminalHandler = 0x1100
		switchHandler   = 0x2200
		returnAddress   = 0x4567
	)
	if err := controller.InstallMode2Handler(mem, iRegister, terminalVector, terminalHandler); err != nil {
		t.Fatal(err)
	}
	terminal := NewTerminalDevice()
	if _, err := controller.RegisterDevice("terminal", terminalVector, 0, 0, terminal); err != nil {
		t.Fatal(err)
	}
	switchSource, err := controller.RegisterInterruptSource("switches", switchVector)
	if err != nil {
		t.Fatal(err)
	}
	if err := controller.InstallMode2Handler(mem, iRegister, switchVector, switchHandler); err != nil {
		t.Fatal(err)
	}
	switchSource.Request()

	cpu := z80.New(mem, controller)
	cpu.IM = 2
	cpu.I = iRegister
	cpu.IFF1 = true
	cpu.IFF2 = true
	cpu.INT = controller.HasPendingInterrupt()
	cpu.PC = returnAddress
	cpu.SP = 0xFFFF

	cpu.Step()
	if cpu.PC != switchHandler {
		t.Fatalf("PC = %#04x, want switch handler %#04x", cpu.PC, switchHandler)
	}
}

func TestInterruptControllerReadsTerminalInputOneByteAtATime(t *testing.T) {
	controller := NewInterruptController()
	terminal := NewTerminalDevice()
	if _, err := controller.RegisterDevice("terminal", 0x01, 0, 0, terminal); err != nil {
		t.Fatal(err)
	}
	terminal.QueueLine("Hi")

	for _, want := range []uint8{'H', 'i', '\n'} {
		if got := controller.In(0x4100); got != want {
			t.Fatalf("In(0x4100) = %02X, want %02X", got, want)
		}
	}
	if terminal.HasInput() {
		t.Fatal("terminal input remains after all queued characters were read")
	}
	if got := controller.In(0); got != 0 {
		t.Fatalf("empty terminal input read = %02X, want 00", got)
	}
	if got := controller.In(0x0001); got != 0xFF {
		t.Fatalf("unmapped port read = %02X, want FF", got)
	}
}

func TestInterruptControllerCanUseConfiguredPorts(t *testing.T) {
	controller := NewInterruptController()
	terminal := NewTerminalDevice()
	if _, err := controller.RegisterDevice("terminal", 0x01, 0x1234, 0xABCD, terminal); err != nil {
		t.Fatal(err)
	}
	terminal.QueueLine("P")

	if got := controller.In(0x1234); got != 'P' {
		t.Fatalf("In(0x1234) = %02X, want %02X", got, 'P')
	}
	if got := controller.In(0x0034); got != 0xFF {
		t.Fatalf("In(0x0034) = %02X, want unmapped value FF", got)
	}

	var output []uint8
	terminal.SetOutputHandler(func(value uint8) {
		output = append(output, value)
	})
	controller.Out(0xABCD, 'Q')
	controller.Out(0x00CD, 'R')
	if len(output) != 1 || output[0] != 'Q' {
		t.Fatalf("terminal output = %q, want %q", output, []uint8{'Q'})
	}
}

func TestInterruptControllerConfiguredEightBitPortsMatchLowByte(t *testing.T) {
	controller := NewInterruptController()
	terminal := NewTerminalDevice()
	if _, err := controller.RegisterDevice("terminal", 0x01, 0x42, 0x43, terminal); err != nil {
		t.Fatal(err)
	}
	terminal.QueueLine("X")

	if got := controller.In(0xAB42); got != 'X' {
		t.Fatalf("In(0xAB42) = %02X, want %02X", got, 'X')
	}

	var output uint8
	terminal.SetOutputHandler(func(value uint8) {
		output = value
	})
	controller.Out(0xAB43, 'Y')
	if output != 'Y' {
		t.Fatalf("terminal output = %02X, want %02X", output, 'Y')
	}
}

func TestMode2HandlerCanReadTerminalInput(t *testing.T) {
	mem := memory.NewRAM()
	controller := NewInterruptController()
	const (
		iRegister     = 0x20
		vector        = 0x02
		handler       = 0x2100
		returnAddress = 0x0300
	)
	if err := controller.SetMode2Handler(mem, iRegister, vector, handler); err != nil {
		t.Fatal(err)
	}
	mem.Write(handler, 0xDB) // IN A,(0)
	mem.Write(handler+1, 0x00)
	terminal := NewTerminalDevice()
	if _, err := controller.RegisterDevice("terminal", vector, 0, 0, terminal); err != nil {
		t.Fatal(err)
	}
	terminal.QueueLine("K")

	cpu := z80.New(mem, controller)
	cpu.IM = 2
	cpu.I = iRegister
	cpu.IFF1 = true
	cpu.IFF2 = true
	cpu.INT = true
	cpu.PC = returnAddress
	cpu.SP = 0xFFFF

	cpu.Step() // Accept the Mode 2 interrupt.
	if cpu.PC != handler {
		t.Fatalf("PC after interrupt = %#04x, want %#04x", cpu.PC, handler)
	}
	cpu.Step() // Execute IN A,(0).
	if cpu.A != 'K' {
		t.Fatalf("A after IN = %02X, want %02X", cpu.A, 'K')
	}
	if !terminal.HasInput() {
		t.Fatal("newline terminator should still be buffered")
	}
}
