// Package atom implements the guest bus for the original ATOM Lite.
// One loop owns all state. Poll receives monotonic milliseconds.
package atom

import (
	"github.com/cjr29/z80workbench/internal/rtc"
	"github.com/cjr29/z80workbench/internal/serialrx"
)

const MaxLine = 80

type frame struct {
	data [MaxLine + 1]byte
	n    int
}

type Bus struct {
	clock                      rtc.Device
	rx                         serialrx.FIFO
	TX                         func(byte)
	LED                        byte
	interval                   byte
	now, next, changed         int64
	tick, button, raw, pressed bool
	line                       frame
	ready                      [2]frame
	head, count, pos           int
	cr, discard                bool
}

func New(tx func(byte)) *Bus {
	b := &Bus{TX: tx, interval: 50, next: 500}
	b.clock.Clock = &rtc.Manual{Millis: func() int64 { return b.now }}
	return b
}

func (b *Bus) Poll(ms int64, down bool) {
	b.now = ms
	if b.interval != 0 && ms >= b.next {
		b.tick = true
		period := int64(b.interval) * 10
		b.next += ((ms-b.next)/period + 1) * period
	}
	if down != b.raw {
		b.raw = down
		b.changed = ms
	}
	if b.raw != b.pressed && ms-b.changed >= 25 {
		b.pressed = b.raw
		if b.pressed {
			b.button = true
		}
	}
}

// Corrupt input cannot be repaired. Discard through the next delimiter.
func (b *Bus) Lost() {
	if b.rx.Enabled {
		b.rx.Lost()
		return
	}
	b.discard = true
	b.cr = false
	b.line.n = 0
}

// Receive returns false on the first rejected byte or a dropped frame.
// Legacy mode publishes complete frames. Character mode queues individual bytes.
func (b *Bus) Receive(c byte) bool {
	if b.rx.Enabled {
		skip := b.cr && c == 10
		b.cr = false
		if skip {
			return true
		}
		b.rx.Receive(c)
		return true
	}
	skip := b.cr && c == '\n'
	b.cr = c == '\r'
	if skip {
		return true
	}
	if c == '\r' || c == '\n' {
		defer func() { b.line.n = 0; b.discard = false }()
		if b.discard {
			return true
		}
		if b.count == len(b.ready) {
			return false
		}
		b.line.data[b.line.n] = '\n'
		b.line.n++
		b.ready[(b.head+b.count)%len(b.ready)] = b.line
		b.count++
		return true
	}
	if b.discard {
		return true
	}
	if c == 8 || c == 127 {
		if b.line.n > 0 {
			b.line.n--
		}
		return true
	}
	if c < 32 || c > 126 || b.line.n == MaxLine {
		b.Lost()
		return false
	}
	b.line.data[b.line.n] = c
	b.line.n++
	return true
}

func (b *Bus) terminalIRQ() bool { return !b.rx.Paused && (b.count != 0 || b.rx.Available()) }
func (b *Bus) Pending() bool     { return b.tick || b.terminalIRQ() || b.button }
func (b *Bus) GetInterruptVector() byte {
	if b.tick {
		return 0
	}
	if b.terminalIRQ() {
		return 2
	}
	if b.button {
		return 8
	}
	return 0
}
func (b *Bus) GetMode0Instruction() []byte { return nil }
func (b *Bus) In(port uint16) byte {
	switch byte(port) {
	case rtc.Control, rtc.Data:
		return b.clock.In(port)
	case 0:
		b.tick = false
		return b.interval
	case 1:
		if b.count == 0 {
			return b.rx.Read()
		}
		f := &b.ready[b.head]
		c := f.data[b.pos]
		b.pos++
		if b.pos == f.n {
			b.head = (b.head + 1) % len(b.ready)
			b.count--
			b.pos = 0
		}
		return c
	case 2:
		return b.LED
	case 4:
		b.button = false
		if b.pressed {
			return 1
		}
	}
	return 0
}
func (b *Bus) Out(port uint16, v byte) {
	switch byte(port) {
	case rtc.Control, rtc.Data:
		b.clock.Out(port, v)
	case 0:
		b.interval = v
		b.next = b.now + int64(v)*10
	case 9:
		// UART bytes may arrive while the guest is still booting. Drain
		// published legacy frames first, then the unfinished edit line.
		starting := !b.rx.Enabled && v == 1
		b.rx.Control(v)
		if starting {
			for _, c := range b.line.data[:b.line.n] {
				b.rx.Receive(c)
			}
			if b.discard {
				b.rx.Lost()
			}
			b.line.n = 0
			b.discard = false
		}
	case 1:
		b.TX(v)
	case 2:
		b.LED = ^v
	}
}

// Lowest lit bit wins. Values are already in SK6812 wire order (GRB).
func (b *Bus) Pixel() uint32 {
	for i, c := range [...]uint32{0x001000, 0x081000, 0x101000, 0x100000, 0x100010, 0x000010, 0x001010, 0x101010} {
		if b.LED&(1<<i) != 0 {
			return c
		}
	}
	return 0
}
