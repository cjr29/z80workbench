package devices

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const invalidKey = 0xff

type debounce struct {
	candidate, stable byte
	since             time.Time
}

// Report only transitions from released to a valid press.
func (d *debounce) update(raw byte, now time.Time, delay time.Duration) bool {
	if raw != d.candidate {
		d.candidate = raw
		d.since = now
		return false
	}
	if raw == d.stable || now.Sub(d.since) < delay {
		return false
	}
	previous := d.stable
	d.stable = raw
	return previous == 0 && raw != 0 && raw != invalidKey
}

func (p *CPU1) releaseKeys() error { return p.bus.Tx(keypad, []byte{0xff}, nil) }

func (p *CPU1) scan() (key byte, err error) {
	defer func() { err = errors.Join(err, p.releaseKeys()) }()
	var sample [2]byte
	for i, drive := range []byte{0xf0, 0x0f} {
		if err = p.bus.Tx(keypad, []byte{drive}, nil); err != nil {
			return 0, err
		}
		if err = p.bus.Tx(keypad, nil, sample[i:i+1]); err != nil {
			return 0, err
		}
	}
	high, low := sample[0]>>4, sample[1]&15
	if high == 15 && low == 15 {
		return 0, nil
	}
	const oneLow = "\x0e\x0d\x0b\x07"
	x, y := strings.IndexByte(oneLow, high), strings.IndexByte(oneLow, low)
	if x < 0 || y < 0 {
		return invalidKey, nil
	}
	return legends[x+4*y], nil
}

// PCF8574 backpack: RS, RW, E, backlight, then D4..D7. RW stays low.
// Each I2C byte holds the enable level for a full bus byte time.
func (p *CPU1) pulse(nibble byte) error {
	v := nibble | 8
	return p.bus.Tx(lcd, []byte{v, v | 4, v}, nil)
}

func (p *CPU1) send(value, rs byte) error {
	if err := p.pulse(value&0xf0 | rs); err != nil {
		return err
	}
	if err := p.pulse(value<<4 | rs); err != nil {
		return err
	}
	p.sleep(50 * time.Microsecond)
	return nil
}

func (p *CPU1) command(value byte) error {
	err := p.send(value, 0)
	if value == 1 || value == 2 {
		p.sleep(2 * time.Millisecond)
	}
	return err
}

func (p *CPU1) initLCD() error {
	p.sleep(50 * time.Millisecond)
	for _, v := range []byte{0x30, 0x30, 0x30, 0x20} {
		if err := p.pulse(v); err != nil {
			return err
		}
		p.sleep(5 * time.Millisecond)
	}
	for _, v := range []byte{0x28, 8, 1, 6, 0x0c} {
		if err := p.command(v); err != nil {
			return err
		}
	}
	p.lcdReady = true
	return nil
}

func (p *CPU1) prepareDisplay() error {
	mhz := 0.0
	if p.rate != nil {
		mhz = p.rate.MHz()
	}
	lines := [4]string{
		fmt.Sprintf("CPU1 SW %08b", p.switches),
		fmt.Sprintf("Z80 %8.2f MHz", mhz),
		fmt.Sprintf("Flag %02X Capture %02X", p.flags, p.captured),
		fmt.Sprintf("Key %c  Button %s", p.lastKey, []string{"up", "down"}[p.button.stable]),
	}
	for i, line := range lines {
		p.target[i] = fmt.Sprintf("%-20.20s", line)
	}
	return nil
}

// Paint only changed spans. Resume at a known DDRAM address on each tick.
func (p *CPU1) paint(budget int) error {
	for i, base := range []byte{0, 0x40, 0x14, 0x54} {
		if p.rows[i] == p.target[i] {
			continue
		}
		if p.rows[i] == "" {
			p.rows[i] = strings.Repeat("\x00", 20)
		}
		row := []byte(p.rows[i])
		positioned := false
		for col := range row {
			if row[col] == p.target[i][col] {
				positioned = false
				continue
			}
			if !positioned {
				if err := p.command(0x80 | (base + byte(col))); err != nil {
					return err
				}
				positioned = true
			}
			if err := p.send(p.target[i][col], 1); err != nil {
				return err
			}
			row[col] = p.target[i][col]
			budget--
			if budget == 0 {
				p.rows[i] = string(row)
				return nil
			}
		}
		p.rows[i] = string(row)
	}
	return nil
}
