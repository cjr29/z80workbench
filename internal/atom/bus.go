// Package atom implements the guest bus for the original ATOM Lite.
// One loop owns all state. Poll receives monotonic milliseconds.
package atom

const MaxLine = 80

type frame struct {
	data [MaxLine + 1]byte
	n    int
}

type Bus struct {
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

func New(tx func(byte)) *Bus { return &Bus{TX: tx, interval: 50, next: 500} }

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
func (b *Bus) Lost() { b.discard = true; b.cr = false; b.line.n = 0 }

// Receive returns false on the first rejected byte or a dropped frame.
// Publish only complete frames so the guest's synchronous IN loop sees LF.
func (b *Bus) Receive(c byte) bool {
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

func (b *Bus) Pending() bool { return b.tick || b.count != 0 || b.button }
func (b *Bus) GetInterruptVector() byte {
	if b.tick {
		return 0
	}
	if b.count != 0 {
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
	case 0:
		b.tick = false
		return b.interval
	case 1:
		if b.count == 0 {
			return 0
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
	case 0:
		b.interval = v
		b.next = b.now + int64(v)*10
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
