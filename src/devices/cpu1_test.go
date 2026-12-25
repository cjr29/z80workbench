package devices

import (
	"reflect"
	"testing"
	"time"
)

func panelFixture(t *testing.T) (*CPU1, *fakeI2CBus, *PanelInputs) {
	t.Helper()
	b := &fakeI2CBus{high: 0xf0, low: 0xf}
	b.regs[0x13] = 0xfe
	p, e := OpenCPU1(b, idle, noSleep)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := p.Close(); e != nil {
			t.Error(e)
		}
	})
	c := NewInterruptController()
	source := func(name string, v byte) *InterruptSource {
		src, err := c.RegisterInterruptSource(name, v)
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	irq := &PanelInputs{LED: source("led", 4), Switch: source("switch", 6), Button: source("button", 8), Keypad: source("keypad", 10), ExternalA: source("extA", 12), ExternalB: source("extB", 14)}
	return p, b, irq
}

func TestCPU1StartStop(t *testing.T) {
	p, b, _ := panelFixture(t)
	want := [][]byte{{5, 0}, {5, 0}, {4, 0}, {0, 255}, {1, 255}, {2, 0}, {3, 0}, {10, 0x04}, {20, 255}, {12, 0}, {13, 255}, {9, 0}, {10}, {20}, {0, 0}, {0}, {19}, {5, 255}, {20, 254}, {20}}
	var transactions [][]byte
	for i, a := range b.addresses {
		switch a {
		case 0x21:
			transactions = append(transactions, b.writes[i])
		case 0x20:
			if !reflect.DeepEqual(b.writes[i], []byte{255}) {
				t.Fatal("unexpected keypad write")
			}
		case 0x27:
		default:
			t.Fatal(a)
		}
	}
	if !reflect.DeepEqual(transactions, want) {
		t.Fatalf("MCP startup %x", transactions)
	}
	led, sw := p.Blocks()
	if got, e := sw.Read(); e != nil || got != 1 {
		t.Fatal(got, e)
	}
	if got, e := led.GetState(); e != nil || got != 1 {
		t.Fatal(got, e)
	}
	if e := led.On(7); e != nil || b.regs[20] != 0x7e {
		t.Fatal(e, b.regs)
	}
	if e := p.Close(); e != nil {
		t.Fatal(e)
	}
	if b.closed != 1 || b.regs[20] != 255 || b.regs[5] != 0 || b.keyDrive != 255 {
		t.Fatal("unsafe cleanup")
	}
	if led.On(0) == nil {
		t.Fatal("write after close")
	}
}

func TestCPU1SwitchIRQ(t *testing.T) {
	p, b, irq := panelFixture(t)
	_, sw := p.Blocks()
	p.pins = func() PanelPins { return PanelPins{INTB: true, Button: true} }
	b.regs[0xf], b.regs[0x11], b.regs[0x13] = 2, 0xfc, 0xf8
	n := len(b.writes)
	now := time.Now()
	if e := p.poll(now, irq); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(b.writes[n:n+3], [][]byte{{15}, {17}, {19}}) || p.captured != 3 {
		t.Fatal("capture order")
	}
	if irq.LED.IsPending() {
		t.Fatal("INTB requested INTA")
	}
	if got, e := sw.Read(); e != nil || got != 7 || !irq.Switch.IsPending() {
		t.Fatal(got, e)
	}
	if got, e := sw.ReadAndClear(irq.Switch); e != nil || got != 7 || irq.Switch.IsPending() {
		t.Fatal(got, e)
	}
	if e := p.poll(now.Add(30*time.Millisecond), irq); e != nil || irq.Switch.IsPending() || p.button.stable != 1 {
		t.Fatal("duplicate or button debounce", e)
	}
	if b.regs[20] != 248 {
		t.Fatal("switches did not update lamps")
	}
	p.pins = idle
	b.regs[15] = 4
	b.fail = func(a uint16, w []byte) bool { return a == 0x21 && w[0] == 19 }
	if p.poll(now, irq) == nil || irq.Switch.IsPending() {
		t.Fatal("failed snapshot published")
	}
	b.fail = nil
	if e := p.poll(now, irq); e != nil || !irq.Switch.IsPending() {
		t.Fatal("missing retry after capture", e)
	}
}

func TestCPU1FailureCleanup(t *testing.T) {
	b := &fakeI2CBus{fail: func(a uint16, w []byte) bool { return a == 0x27 }}
	if _, e := OpenCPU1(b, idle, noSleep); e == nil || b.closed != 1 || b.regs[20] != 255 || b.regs[5] != 0 || b.keyDrive != 255 {
		t.Fatal("startup cleanup", e)
	}
	p, b, _ := panelFixture(t)
	b.fail = func(a uint16, w []byte) bool { return a == 0x21 && w[0] == 20 }
	if e := p.Close(); e == nil || b.closed != 1 || b.regs[5] != 0 || b.keyDrive != 255 {
		t.Fatal("shutdown cleanup", e)
	}
}

func TestTK85(t *testing.T) {
	p, b, _ := panelFixture(t)
	if key, e := p.scan(); e != nil || key != 0 {
		t.Fatal(key, e)
	}
	for i, key := range []byte("D#0*C987B654A321") {
		b.high = ^(byte(0x10) << uint(i%4))
		b.low = ^(byte(1) << uint(i/4))
		if got, e := p.scan(); e != nil || got != key || b.keyDrive != 255 {
			t.Fatal(i, got, e)
		}
	}
	b.low = 3
	if got, e := p.scan(); e != nil || got != invalidKey {
		t.Fatal(got, e)
	}
	b.fail = func(a uint16, w []byte) bool { return a == 0x20 && len(w) == 0 }
	if _, e := p.scan(); e == nil || b.keyDrive != 255 {
		t.Fatal("failed scan did not release")
	}
}

func TestPanelDebounce(t *testing.T) {
	var d debounce
	now := time.Now()
	for _, v := range []struct {
		ms    int
		raw   byte
		press bool
	}{
		{0, '1', false}, {20, 0, false}, {40, '1', false}, {79, '1', false}, {80, '1', true}, {120, '1', false},
		{140, invalidKey, false}, {180, invalidKey, false}, {200, '2', false}, {240, '2', false},
		{260, 0, false}, {300, 0, false}, {320, '2', false}, {360, '2', true},
	} {
		if d.update(v.raw, now.Add(time.Duration(v.ms)*time.Millisecond), 40*time.Millisecond) != v.press {
			t.Fatal(v)
		}
	}
}

func TestLCDWireFormat(t *testing.T) {
	p, b, _ := panelFixture(t)
	var pulses []byte
	for i, a := range b.addresses {
		if a != 0x27 {
			continue
		}
		w := b.writes[i]
		if len(w) != 3 || w[0]&0xe != 8 || w[1] != w[0]|4 || w[2] != w[0] {
			t.Fatal(w)
		}
		pulses = append(pulses, w[0])
	}
	if !reflect.DeepEqual(pulses[:4], []byte{0x38, 0x38, 0x38, 0x28}) {
		t.Fatal(pulses[:4])
	}
	pulses = pulses[14:]
	for row, addr := range []byte{0x80, 0xc0, 0x94, 0xd4} {
		if len(p.rows[row]) != 20 {
			t.Fatal(p.rows)
		}
		for i, v := range append([]byte{addr}, []byte(p.rows[row])...) {
			rs := byte(0)
			if i != 0 {
				rs = 1
			}
			if pulses[0]&1 != rs || pulses[1]&1 != rs || pulses[0]&0xf0|pulses[1]>>4 != v {
				t.Fatal(row, i, v)
			}
			pulses = pulses[2:]
		}
	}
	if len(pulses) != 0 {
		t.Fatal(pulses)
	}
}

func TestConcurrentPanelShutdown(t *testing.T) {
	p, _, irq := panelFixture(t)
	led, sw := p.Blocks()
	stop := p.Start(irq, func(err error) { t.Error(err) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			led.WriteState(byte(i))
			sw.ReadAndClear(irq.Switch)
		}
	}()
	time.Sleep(12 * time.Millisecond)
	stop()
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	<-done
}

func TestPanelButtonAndKeypadEvents(t *testing.T) {
	p, b, irq := panelFixture(t)
	now := time.Now()
	b.high, b.low = 0xe0, 0x0e
	p.pins = func() PanelPins { return PanelPins{Button: true} }
	for i := 0; i <= 80; i++ {
		if err := p.poll(now.Add(time.Duration(i)*5*time.Millisecond), irq); err != nil {
			t.Fatal(err)
		}
	}
	if irq.Switch.IsPending() || p.rows[3] != "Key D  Button down  " {
		t.Fatal(p.rows[3], irq.Switch.IsPending())
	}
	if !irq.Button.IsPending() || !irq.Keypad.IsPending() || irq.ReadButton(4) != 1 || irq.ReadKey(6) != 'D' || irq.ReadKey(6) != 0 || irq.Button.IsPending() || irq.Keypad.IsPending() {
		t.Fatal("button/keypad acknowledgement")
	}
	if b.regs[20] != 254 {
		t.Fatal("keypad or button changed LEDs")
	}
}

func TestIndependentPanelLines(t *testing.T) {
	p, b, s := panelFixture(t)
	led, sw := p.Blocks()
	led.SetInterruptSource(s.LED)
	var pins PanelPins
	p.pins = func() PanelPins { return pins }
	now := time.Now()
	poll := func() {
		t.Helper()
		now = now.Add(5 * time.Millisecond)
		if err := p.poll(now, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := led.On(7); err != nil {
		t.Fatal(err)
	}
	poll()
	if s.LED.controller.HasPendingInterrupt() {
		t.Fatal("write or startup raised IRQ")
	}
	pins = PanelPins{INTA: true, INTB: true, ExternalA: true, ExternalB: true}
	b.regs[15], b.regs[17], b.regs[19] = 2, 0xfc, 0xfc
	poll()
	if !s.LED.IsPending() || !s.Switch.IsPending() || !s.ExternalA.IsPending() || !s.ExternalB.IsPending() {
		t.Fatal("missing simultaneous source")
	}
	if got, err := led.GetState(); err != nil || got != 131 || !s.LED.IsPending() {
		t.Fatal("host read cleared IRQ or lost output")
	}
	b.fail = func(a uint16, w []byte) bool { return a == 0x21 && w[0] == 20 }
	if _, err := led.ReadAndClear(); err == nil || !s.LED.IsPending() {
		t.Fatal("failed read cleared IRQ")
	}
	b.fail = nil
	if v, e := led.ReadAndClear(); e != nil || v != 131 || s.LED.IsPending() || !s.Switch.IsPending() {
		t.Fatal("INTA ack", v, e)
	}
	if v, e := sw.ReadAndClear(s.Switch); e != nil || v != 3 || s.Switch.IsPending() {
		t.Fatal("INTB ack", v, e)
	}
	if s.ReadExternalA(6) != 1 || s.ExternalA.IsPending() || !s.ExternalB.IsPending() || s.ReadExternalB(7) != 1 {
		t.Fatal("external ack")
	}
	poll()
	if s.LED.controller.HasPendingInterrupt() {
		t.Fatal("held line retriggered")
	}
	pins = PanelPins{}
	poll()
	pins = PanelPins{INTA: true, ExternalB: true}
	poll()
	pins = PanelPins{}
	poll()
	if !s.LED.IsPending() || !s.ExternalB.IsPending() || s.Switch.IsPending() || s.ExternalA.IsPending() || s.ReadExternalB(7) != 0 {
		t.Fatal("release or rearm")
	}
}

func TestKeypadRegisterAndButtonBounce(t *testing.T) {
	p, b, s := panelFixture(t)
	var pressed bool
	p.pins = func() PanelPins { return PanelPins{Button: pressed} }
	now := time.Now()
	sample := func(ms int) {
		now = now.Add(time.Duration(ms) * time.Millisecond)
		if err := p.poll(now, s); err != nil {
			t.Fatal(err)
		}
	}
	pressed = true
	sample(5)
	pressed = false
	sample(10)
	pressed = true
	sample(10)
	sample(29)
	if s.Button.IsPending() {
		t.Fatal("bounce")
	}
	sample(1)
	if !s.Button.IsPending() || s.ReadButton(4) != 1 {
		t.Fatal("stable press")
	}
	pressed = false
	sample(5)
	sample(30)
	if s.Button.IsPending() || s.ReadButton(4) != 0 {
		t.Fatal("release")
	}
	for i := 0; i < 16; i++ {
		b.high = ^(byte(0x10) << uint(i%4))
		b.low = ^(byte(1) << uint(i/4))
		sample(20)
		sample(40)
		sample(40)
		b.high, b.low = 255, 255
		sample(20)
		sample(40)
		if !s.Keypad.IsPending() || s.ReadKey(6) != "D#0*C987B654A321"[i] || s.Keypad.IsPending() {
			t.Fatal(i)
		}
	}
	if s.Keypad.IsPending() || s.ReadKey(6) != 0 {
		t.Fatal("queue not drained")
	}
}

func TestLEDStatusAndReadbackFailure(t *testing.T) {
	p, b, s := panelFixture(t)
	l, _ := p.Blocks()
	l.SetInterruptSource(s.LED)
	if err := l.On(0); err != nil {
		t.Fatal(err)
	}
	s.LED.Request()
	if got, e := p.LEDStatus(); e != nil || got != "CPU1 MCP 21 IODIRA=00 OLATA=FE IOCON=04" || !s.LED.IsPending() {
		t.Fatal(got, e)
	}
	b.fail = func(addr uint16, w []byte) bool {
		if addr == mcp && len(w) == 1 && w[0] == latchA {
			b.regs[latchA] = 0xfe
		}
		return false
	}
	if err := l.Off(0); err == nil || l.LogicalState() != 1 {
		t.Fatal("unverified latch reported as successful")
	}
	b.fail = nil
}

func TestINTBRequiresFlagsAndRecoversAfterError(t *testing.T) {
	p, b, s := panelFixture(t)
	p.pins = func() PanelPins { return PanelPins{INTB: true} }
	now := time.Now()
	if err := p.poll(now, s); err != nil || s.Switch.IsPending() || s.LED.IsPending() {
		t.Fatal("unconfirmed INTB", err)
	}
	b.regs[flagsB] = 1
	b.fail = func(a uint16, w []byte) bool { return a == mcp && w[0] == flagsB }
	if p.poll(now, s) == nil || s.Switch.IsPending() || s.LED.IsPending() {
		t.Fatal("flag read failure requested interrupt")
	}
	b.fail = nil
	p.pins = idle
	if err := p.poll(now, s); err != nil || !s.Switch.IsPending() || s.LED.IsPending() {
		t.Fatal("latched B not serviced independently", err)
	}
}

func TestPausedSwitchFollow(t *testing.T) {
	p, b, s := panelFixture(t)
	l, sw := p.Blocks()
	poll := func() {
		t.Helper()
		if err := p.poll(time.Now(), s); err != nil {
			t.Fatal(err)
		}
	}
	poll()
	if l.LogicalState() != 1 || s.LED.controller.HasPendingInterrupt() {
		t.Fatal("startup")
	}
	if err := l.On(7); err != nil {
		t.Fatal(err)
	}
	for _, v := range []byte{7, 4, 0, 3} {
		b.regs[flagsB] = v ^ p.switches
		b.regs[gpioB] = ^v
		poll()
		if b.regs[latchA] != ^(v|128) || !s.Switch.IsPending() || s.LED.IsPending() {
			t.Fatal(v, b.regs[latchA])
		}
	}
	if got, _ := sw.Read(); got != 3 || !s.Switch.IsPending() {
		t.Fatal("host ack")
	}
	sw.ReadAndClear(s.Switch)
	if err := l.WriteState(0xff); err != nil {
		t.Fatal(err)
	}
	poll()
	if l.LogicalState() != 0 || s.Switch.IsPending() {
		t.Fatal("guest override lost")
	}
	b.regs[flagsB] = 4
	b.regs[gpioB] = ^byte(7)
	b.fail = func(a uint16, w []byte) bool { return a == mcp && w[0] == latchA }
	if p.poll(time.Now(), s) == nil || !s.Switch.IsPending() {
		t.Fatal("lost INTB on LED failure")
	}
	b.fail = nil
	sw.ReadAndClear(s.Switch)
	poll()
	if l.LogicalState() != 4 || s.LED.controller.HasPendingInterrupt() {
		t.Fatal("retry")
	}
}

func TestVirtualSwitchFollow(t *testing.T) {
	l, sw := NewVirtualDevices()
	irq, _ := NewInterruptController().RegisterInterruptSource("switch", 6)
	l.On(7)
	sw.SetVirtual(3, irq)
	if l.LogicalState() != 131 || !irq.IsPending() {
		t.Fatal("initial change")
	}
	sw.ReadAndClear(irq)
	l.Off(0)
	sw.SetVirtual(3, irq)
	if irq.IsPending() || l.LogicalState() != 130 {
		t.Fatal("unchanged")
	}
	sw.SetVirtual(1, irq)
	if v, _ := sw.ReadAndClear(irq); v != 1 || l.LogicalState() != 128 || irq.IsPending() {
		t.Fatal("changed bits")
	}
}
