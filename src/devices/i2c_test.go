package devices

import (
	"errors"
	"testing"
	"time"
)

type fakeI2CBus struct {
	addresses           []uint16
	writes              [][]byte
	regs                [256]byte
	keyDrive, high, low byte
	err                 error
	fail                func(uint16, []byte) bool
	closed              int
}

func (b *fakeI2CBus) Close() error { b.closed++; return nil }
func (b *fakeI2CBus) Tx(addr uint16, w, r []byte) error {
	b.addresses = append(b.addresses, addr)
	b.writes = append(b.writes, append([]byte(nil), w...))
	if b.err != nil {
		return b.err
	}
	if b.fail != nil && b.fail(addr, w) {
		return errors.New("injected bus error")
	}
	switch addr {
	case 0x21:
		if len(w) == 2 {
			b.regs[w[0]] = w[1]
		} else {
			r[0] = b.regs[w[0]]
			if w[0] == 0x11 || w[0] == 0x13 {
				b.regs[0xf] = 0
			}
		}
	case 0x20:
		if len(w) > 0 {
			b.keyDrive = w[0]
		} else if b.keyDrive == 0xf0 {
			r[0] = b.high
		} else {
			r[0] = b.low
		}
	case 0x27:
	default:
		panic("unexpected address")
	}
	return nil
}

func noSleep(time.Duration) {}
func idle() PanelPins       { return PanelPins{} }

func TestLEDBlockWritesActiveLowBits(t *testing.T) {
	bus := &fakeI2CBus{}
	block := &LEDBlock{panel: &CPU1{bus: bus}, state: 0xff}

	if err := block.On(0); err != nil {
		t.Fatal(err)
	}
	if err := block.On(7); err != nil {
		t.Fatal(err)
	}
	if err := block.Off(0); err != nil {
		t.Fatal(err)
	}
	if err := block.OffAll(); err != nil {
		t.Fatal(err)
	}
	if err := block.OnAll(); err != nil {
		t.Fatal(err)
	}

	want := [][]byte{{0xfe}, {0x7e}, {0x7f}, {0xff}, {0x00}}
	if len(bus.writes) != 2*len(want) {
		t.Fatal(bus.writes)
	}
	for i, v := range want {
		j := 2 * i
		if bus.addresses[j] != 0x21 || bus.addresses[j+1] != 0x21 || len(bus.writes[j]) != 2 || bus.writes[j][0] != 0x14 || bus.writes[j][1] != v[0] || len(bus.writes[j+1]) != 1 || bus.writes[j+1][0] != 0x14 {
			t.Fatalf("expected OLATA write and readback for %02X, got %x", v, bus.writes[j:j+2])
		}
	}
}

func TestLEDBlockGetStateReadsActiveLowOutputs(t *testing.T) {
	bus := &fakeI2CBus{}
	bus.regs[0x14] = 0xf6
	block := &LEDBlock{panel: &CPU1{bus: bus}, state: 0xff}

	got, err := block.GetState()
	if err != nil {
		t.Fatal(err)
	}
	if want := uint8(0x09); got != want {
		t.Fatalf("GetState() = %#02x, want %#02x", got, want)
	}
	if block.state != bus.regs[0x14] {
		t.Fatalf("cached output state = %#02x, want %#02x", block.state, bus.regs[0x14])
	}
}

func TestLEDBlockDoesNotRequestInterruptWhenOutputLinesChange(t *testing.T) {
	bus := &fakeI2CBus{}
	block := &LEDBlock{panel: &CPU1{bus: bus}, state: 0xff}
	controller := NewInterruptController()
	source, err := controller.RegisterInterruptSource("led-block", 0x02)
	if err != nil {
		t.Fatal(err)
	}
	block.SetInterruptSource(source)

	if err := block.WriteState(0xff); err != nil {
		t.Fatal(err)
	}
	if source.IsPending() {
		t.Fatal("writing the unchanged state requested an interrupt")
	}

	if err := block.WriteState(0xfe); err != nil {
		t.Fatal(err)
	}
	if source.IsPending() {
		t.Fatal("changing an LED output requested an interrupt")
	}

	bus.regs[0x14] = 0xfc
	if _, err := block.GetState(); err != nil {
		t.Fatal(err)
	}
	if source.IsPending() {
		t.Fatal("detecting a changed LED output state requested an interrupt")
	}
}

func TestI2CBlockMethodsValidateAndPropagateErrors(t *testing.T) {
	bus := &fakeI2CBus{}
	led := &LEDBlock{panel: &CPU1{bus: bus}, state: 0xff}
	switches := &SwitchBlock{panel: &CPU1{bus: bus, switches: ^bus.regs[0x13]}}

	if err := led.On(8); err == nil {
		t.Fatal("on(8) returned nil error")
	}
	if _, err := switches.getState(-1); err == nil {
		t.Fatal("getState(-1) returned nil error")
	}

	bus.err = errors.New("bus failure")
	if err := led.OnAll(); err == nil {
		t.Fatal("onAll returned nil error on bus failure")
	}
	if _, err := led.GetState(); err == nil {
		t.Fatal("GetState returned nil error on bus failure")
	}
	switches.panel.closed = true
	if _, err := switches.getState(0); err == nil {
		t.Fatal("getState returned nil error after close")
	}
}

func TestSwitchBlockGetStateUsesActiveLowInputs(t *testing.T) {
	bus := &fakeI2CBus{}
	bus.regs[0x13] = 0b11111101
	block := &SwitchBlock{panel: &CPU1{bus: bus, switches: ^bus.regs[0x13]}}

	if active, err := block.getState(1); err != nil || !active {
		t.Fatalf("getState(1) = %t, %v; want true, nil", active, err)
	}
	if active, err := block.getState(0); err != nil || active {
		t.Fatalf("getState(0) = %t, %v; want false, nil", active, err)
	}
}

func TestSwitchBlockReadReturnsActiveLowBitmap(t *testing.T) {
	bus := &fakeI2CBus{}
	bus.regs[0x13] = 0b11110110
	block := &SwitchBlock{panel: &CPU1{bus: bus, switches: ^bus.regs[0x13]}}

	got, err := block.Read()
	if err != nil {
		t.Fatal(err)
	}
	if want := uint8(0b00001001); got != want {
		t.Fatalf("Read() = %#02x, want %#02x", got, want)
	}
}

func TestVirtualDevicesKeepStateInMemory(t *testing.T) {
	leds, switches := NewVirtualDevices()
	if got, err := leds.GetState(); err != nil || got != 0 {
		t.Fatalf("initial LED state = %#02x, %v; want 0, nil", got, err)
	}
	if err := leds.On(2); err != nil {
		t.Fatal(err)
	}
	if got, err := leds.GetState(); err != nil || got != 1<<2 {
		t.Fatalf("LED state after On(2) = %#02x, %v; want %#02x, nil", got, err, 1<<2)
	}
	if err := leds.Off(2); err != nil {
		t.Fatal(err)
	}
	if got, err := switches.Read(); err != nil || got != 0 {
		t.Fatalf("initial switch state = %#02x, %v; want 0, nil", got, err)
	}
}
