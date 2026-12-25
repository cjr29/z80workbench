package main

import (
	"bytes"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/ha1tch/zen80/memory"
	"github.com/ha1tch/zen80/z80"

	"github.com/cjr29/z80workbench/src/devices"
)

type testLEDStateReader struct {
	state  uint8
	err    error
	calls  int
	writes []byte
}

func (r *testLEDStateReader) GetState() (uint8, error) {
	r.calls++
	return r.state, r.err
}

func (r *testLEDStateReader) WriteState(state byte) error {
	r.writes = append(r.writes, state)
	return r.err
}

type testSwitchStateReader struct {
	state uint8
	err   error
}

func (r *testSwitchStateReader) Read() (uint8, error) {
	return r.state, r.err
}

func TestIOPortAssignments(t *testing.T) {
	if timerPort != 0 || terminalInPort != 1 || terminalOutPort != 1 ||
		ledBlockInPort != 2 || ledBlockOutPort != 2 || switchBlockInPort != 3 {
		t.Fatalf("I/O ports = timer:%d terminal:%d/%d LED:%d/%d switches:%d; want 0, 1/1, 2/2, 3",
			timerPort, terminalInPort, terminalOutPort, ledBlockInPort, ledBlockOutPort, switchBlockInPort)
	}
}

func TestConfigureCPURegistersTerminalOnPortOne(t *testing.T) {
	configureCPU()
	t.Cleanup(timerServiceInstance.Stop)
	terminalDevice.QueueLine("T")

	if got := interruptController.In(terminalInPort); got != 'T' {
		t.Fatalf("terminal input on port %d = %q, want T", terminalInPort, got)
	}
	if got := interruptController.In(timerPort); got != defaultTimerInterval {
		t.Fatalf("initial timer interval = %d, want %d", got, defaultTimerInterval)
	}
}

func TestTimerPortConfiguresIntervalAndAcknowledgesInterrupt(t *testing.T) {
	controller := devices.NewInterruptController()
	source, err := controller.RegisterInterruptSource("timer", timerVector)
	if err != nil {
		t.Fatal(err)
	}
	timer := newTimerService(source, defaultTimerInterval)
	t.Cleanup(timer.Stop)
	registerTimerIO(controller, timer, source)

	controller.Out(timerPort, 1)
	if got := controller.In(timerPort); got != 1 {
		t.Fatalf("configured timer interval = %d, want 1", got)
	}

	deadline := time.Now().Add(time.Second)
	for !source.IsPending() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !source.IsPending() {
		t.Fatal("timer did not request an interrupt")
	}
	if got := controller.GetInterruptVector(); got != timerVector {
		t.Fatalf("timer interrupt vector = %#02x, want %#02x", got, timerVector)
	}
	controller.In(timerPort)
	if source.IsPending() {
		t.Fatal("reading timer port should acknowledge the timer interrupt")
	}

	controller.Out(timerPort, 0)
	time.Sleep(20 * time.Millisecond)
	if source.IsPending() {
		t.Fatal("zero timer interval should disable timer interrupts")
	}
}

func TestPeripheralIOHandlersUseConfiguredPorts(t *testing.T) {
	controller := devices.NewInterruptController()
	ledBlock := &testLEDStateReader{state: 0xA5}
	switchBlock := &testSwitchStateReader{state: 0x09}
	switchSource, err := controller.RegisterInterruptSource("switch-block", switchBlockVector)
	if err != nil {
		t.Fatal(err)
	}

	registerLEDBlockIO(controller, ledBlock)
	registerSwitchBlockIO(controller, switchBlock, switchSource)

	if got := controller.In(ledBlockInPort); got != ledBlock.state {
		t.Fatalf("LED read = %#02x, want %#02x", got, ledBlock.state)
	}
	controller.Out(ledBlockOutPort, 0xFE)
	if len(ledBlock.writes) != 1 || ledBlock.writes[0] != 0xFE {
		t.Fatalf("LED writes = %v, want [254]", ledBlock.writes)
	}
	switchSource.Request()
	if got := controller.GetInterruptVector(); got != switchBlockVector {
		t.Fatalf("switch interrupt vector = %#02x, want %#02x", got, switchBlockVector)
	}
	if got := controller.In(switchBlockInPort); got != switchBlock.state {
		t.Fatalf("switch read = %#02x, want %#02x", got, switchBlock.state)
	}
	if switchSource.IsPending() {
		t.Fatal("reading the switch port should clear the interrupt request")
	}
}

func TestSwitchPortReadErrorKeepsInterruptPending(t *testing.T) {
	controller := devices.NewInterruptController()
	switchBlock := &testSwitchStateReader{err: errors.New("I2C unavailable")}
	switchSource, err := controller.RegisterInterruptSource("switch-block", switchBlockVector)
	if err != nil {
		t.Fatal(err)
	}
	registerSwitchBlockIO(controller, switchBlock, switchSource)
	switchSource.Request()

	controller.In(switchBlockInPort)
	if !switchSource.IsPending() {
		t.Fatal("failed switch read should leave the interrupt pending")
	}
}

func TestINFromStatusLEDPortLoadsStateIntoA(t *testing.T) {
	mem := memory.NewRAM()
	mem.Load(0, []uint8{0xDB, uint8(statusLEDsPort)}) // IN A,(STATUSLEDS_PORT)

	controller := devices.NewInterruptController()
	leds := &testLEDStateReader{state: 0xA5}
	registerStatusLEDReadHandler(controller, leds)

	cpu := z80.New(mem, controller)
	cpu.Step()

	if cpu.A != leds.state {
		t.Fatalf("A after IN = %#02x, want %#02x", cpu.A, leds.state)
	}
	if leds.calls != 1 {
		t.Fatalf("GetState calls = %d, want 1", leds.calls)
	}
}

func TestStatusLEDPortLogsReadError(t *testing.T) {
	mem := memory.NewRAM()
	mem.Load(0, []uint8{0xDB, uint8(statusLEDsPort)})

	controller := devices.NewInterruptController()
	leds := &testLEDStateReader{err: errors.New("I2C unavailable")}
	registerStatusLEDReadHandler(controller, leds)

	var output bytes.Buffer
	originalWriter := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(originalWriter)

	cpu := z80.New(mem, controller)
	cpu.Step()

	if cpu.A != 0 {
		t.Fatalf("A after failed GetState = %#02x, want returned state 0", cpu.A)
	}
	if leds.calls != 1 {
		t.Fatalf("GetState calls = %d, want 1", leds.calls)
	}
	if !strings.Contains(output.String(), "I2C unavailable") {
		t.Fatalf("logged error = %q, want it to contain the I2C error", output.String())
	}
}

func TestParseLEDNumber(t *testing.T) {
	tests := []struct {
		command string
		prefix  string
		want    int
	}{
		{command: "!!ledon4", prefix: "!!ledon", want: 4},
		{command: "!!ledoff5", prefix: "!!ledoff", want: 5},
	}

	for _, test := range tests {
		got, err := parseLEDNumber(test.command, test.prefix)
		if err != nil {
			t.Errorf("parseLEDNumber(%q, %q) error = %v", test.command, test.prefix, err)
			continue
		}
		if got != test.want {
			t.Errorf("parseLEDNumber(%q, %q) = %d, want %d", test.command, test.prefix, got, test.want)
		}
	}
}

func TestParseLEDNumberRejectsMalformedCommands(t *testing.T) {
	tests := []struct {
		command string
		prefix  string
	}{
		{command: "!!ledon", prefix: "!!ledon"},
		{command: "!!ledonx", prefix: "!!ledon"},
		{command: "!!ledoff", prefix: "!!ledoff"},
	}

	for _, test := range tests {
		if _, err := parseLEDNumber(test.command, test.prefix); err == nil {
			t.Errorf("parseLEDNumber(%q, %q) returned nil error", test.command, test.prefix)
		}
	}
}
