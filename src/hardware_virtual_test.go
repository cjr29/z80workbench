package main

import (
	"testing"
	"time"

	"github.com/cjr29/z80workbench/src/devices"
)

func TestConfigureDevicesUsesVirtualDevices(t *testing.T) {
	panel, err := selectDevices("virtual")
	if err != nil || panel != nil {
		t.Fatal(panel, err)
	}
	if _, err := selectDevices("legacy"); err == nil {
		t.Fatal("accepted legacy adapter")
	}
	initialLEDState, err := leds.GetState()
	if err != nil {
		t.Fatal(err)
	}
	if initialLEDState != 0 {
		t.Fatalf("initial LED state = %#02x, want 0", initialLEDState)
	}
	if leds == nil || switches == nil {
		t.Fatal("virtual LED and switch devices were not initialized")
	}
	if err := leds.On(0); err != nil {
		t.Fatal(err)
	}
	if got, err := leds.GetState(); err != nil || got != 1 {
		t.Fatalf("virtual LED state = %#02x, %v; want 1, nil", got, err)
	}
	if got, err := switches.Read(); err != nil || got != 0 {
		t.Fatalf("virtual switch state = %#02x, %v; want 0, nil", got, err)
	}
}

// Exercise the real registration path without opening any physical adapter.
func TestPanelGuestPorts(t *testing.T) {
	bus := &portBus{}
	bus.regs[0x13] = 0xfd
	panel, err := devices.OpenCPU1(bus, func() devices.PanelPins { return devices.PanelPins{} }, func(time.Duration) {})
	if err != nil {
		t.Fatal(err)
	}
	defer panel.Close()
	oldLEDs, oldSwitches := leds, switches
	defer func() { leds, switches = oldLEDs, oldSwitches }()
	leds, switches = panel.Blocks()
	if err := configureCPU(); err != nil {
		t.Fatal(err)
	}
	defer timerServiceInstance.Stop()
	interruptController.Out(0, 0)
	panelInputs.Switch.Request()
	if got := interruptController.GetInterruptVector(); got != 6 {
		t.Fatal(got)
	}
	mem.Load(0, []byte{0xdb, 3, 0x2f, 0xd3, 2, 0xdb, 2})
	cpu.Step()
	if cpu.A != 2 || panelInputs.Switch.IsPending() {
		t.Fatal("IN 03 failed to acknowledge")
	}
	cpu.Step()
	cpu.Step()
	if bus.regs[0x14] != 0xfd {
		t.Fatal("wrong raw LED bits")
	}
	cpu.Step()
	if cpu.A != 2 || interruptController.HasPendingInterrupt() {
		t.Fatal("IN 02 or unexpected event")
	}
}

type portBus struct {
	regs  [256]byte
	drive byte
}

func (*portBus) Close() error { return nil }
func (b *portBus) Tx(address uint16, w, r []byte) error {
	if address == 0x20 {
		if len(w) > 0 {
			b.drive = w[0]
		} else if b.drive == 0xf0 {
			r[0] = 0xe0
		} else {
			r[0] = 0x0e
		}
	}
	if address == 0x21 {
		if len(w) == 2 {
			b.regs[w[0]] = w[1]
		} else {
			r[0] = b.regs[w[0]]
			if w[0] == 17 || w[0] == 19 {
				b.regs[15] = 0
			}
		}
	}
	return nil
}

func TestEightVectorPriority(t *testing.T) {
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
	terminalDevice.QueueLine("")
	for port, want := range []byte{50, 10, 1, 1, 1, 'D', 1, 1} {
		if got := interruptController.GetInterruptVector(); !interruptController.HasPendingInterrupt() || got != byte(2*port) {
			t.Fatalf("port %d vector %02x", port, got)
		}
		if port >= 5 {
			port++
		}
		if got := interruptController.In(uint16(port) | 0xa500); got != want {
			t.Fatalf("port %d got %02x want %02x", port, got, want)
		}
	}
	if interruptController.HasPendingInterrupt() {
		t.Fatal("still pending")
	}
}

func TestVirtualInputsIdle(t *testing.T) {
	if _, err := selectDevices("virtual"); err != nil {
		t.Fatal(err)
	}
	if err := configureCPU(); err != nil {
		t.Fatal(err)
	}
	timerServiceInstance.Stop()
	for i := uint16(3); i <= 8; i++ {
		if i == 5 {
			continue
		}
		interruptController.Out(i, 0xff)
		if v := interruptController.In(i); v != 0 {
			t.Fatal(i, v)
		}
	}
	if interruptController.HasPendingInterrupt() {
		t.Fatal("unexpected IRQ")
	}
}
