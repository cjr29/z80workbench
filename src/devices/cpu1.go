package devices

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	mcp      = 0x21
	keypad   = 0x20
	lcd      = 0x27
	iodirA   = 0x00
	iodirB   = 0x01
	ipolA    = 0x02
	ipolB    = 0x03
	enableA  = 0x04
	enableB  = 0x05
	intconB  = 0x09
	iocon    = 0x0a
	pullA    = 0x0c
	pullB    = 0x0d
	flagsB   = 0x0f
	captureB = 0x11
	gpioB    = 0x13
	latchA   = 0x14
)

// PanelBus is owned by the panel from OpenCPU1 until Close.
type PanelBus interface {
	Tx(address uint16, write, read []byte) error
	Close() error
}

// All transactions and publication of a switch snapshot share one lock.
// Guest reads never touch GPIOB (that would clear the hardware interrupt).
type CPU1 struct {
	guestLCD                    bool
	lcdEpoch                    uint64
	rate                        *ClockRate
	mu                          sync.Mutex
	leds                        *LEDBlock
	pendingLED                  byte
	bus                         PanelBus
	pins                        func() PanelPins
	sleep                       func(time.Duration)
	bankReady, closed, lcdReady bool
	switches, captured, flags   byte
	refresh                     bool
	key, button                 debounce
	lastKey                     byte
	nextKey, nextLCD            time.Time
	rows, target                [4]string
	firstPoll, intaLow          bool
}

func (p *CPU1) Blocks() (*LEDBlock, *SwitchBlock) {
	return p.leds, &SwitchBlock{panel: p}
}

func (p *CPU1) wr(reg, value byte) error {
	if err := p.bus.Tx(mcp, []byte{reg, value}, nil); err != nil {
		return fmt.Errorf("MCP write %02x: %w", reg, err)
	}
	return nil
}

func (p *CPU1) rd(reg byte) (byte, error) {
	var data [1]byte
	if err := p.bus.Tx(mcp, []byte{reg}, data[:]); err != nil {
		return 0, fmt.Errorf("MCP read %02x: %w", reg, err)
	}
	return data[0], nil
}

// LEDStatus reads configuration and the off/on latch without clearing IRQs.
func (p *CPU1) LEDStatus() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return "", errors.New("CPU1 closed")
	}
	dir, err := p.rd(iodirA)
	if err != nil {
		return "", err
	}
	latch, err := p.rd(latchA)
	if err != nil {
		return "", err
	}
	config, err := p.rd(iocon)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("CPU1 MCP 21 IODIRA=%02X OLATA=%02X IOCON=%02X", dir, latch, config), nil
}

func (p *CPU1) writeLEDLocked(raw byte) error {
	if p.closed {
		return errors.New("CPU1 closed")
	}
	if err := p.wr(latchA, raw); err != nil {
		return err
	}
	got, err := p.rd(latchA)
	if err != nil {
		return err
	}
	if got != raw {
		return fmt.Errorf("MCP OLATA read %02X after writing %02X", got, raw)
	}
	return nil
}

func OpenCPU1(bus PanelBus, pins func() PanelPins, sleep func(time.Duration)) (*CPU1, error) {
	p := &CPU1{bus: bus, pins: pins, sleep: sleep, lastKey: '-', firstPoll: true}
	p.leds = &LEDBlock{panel: p, state: 0xff}
	if err := p.init(); err != nil {
		return nil, errors.Join(err, p.Close())
	}
	return p, nil
}

func (p *CPU1) init() error {
	// 05 is IOCONA in BANK=1 and GPINTENB in BANK=0. Writing zero
	// selects the sequential map safely in either case.
	if err := p.wr(0x05, 0); err != nil {
		return err
	}
	p.bankReady = true
	for _, pair := range [][2]byte{
		{enableB, 0}, {enableA, 0}, {iodirA, 0xff}, {iodirB, 0xff},
		{ipolA, 0}, {ipolB, 0}, {iocon, 0x04}, {latchA, 0xff},
		{pullA, 0}, {pullB, 0xff}, {intconB, 0},
	} {
		if err := p.wr(pair[0], pair[1]); err != nil {
			return err
		}
	}
	for _, check := range [][2]byte{{iocon, 0x04}, {latchA, 0xff}} {
		got, err := p.rd(check[0])
		if err != nil {
			return err
		}
		if got != check[1] {
			return fmt.Errorf("MCP register %02x read %02x, expected %02x", check[0], got, check[1])
		}
	}
	if err := p.wr(iodirA, 0); err != nil {
		return err
	}
	dir, err := p.rd(iodirA)
	if err != nil {
		return err
	}
	if dir != 0 {
		return fmt.Errorf("MCP IODIRA=%02X, expected 00 for LED outputs", dir)
	}
	if err := p.releaseKeys(); err != nil {
		return err
	}
	if err := p.initLCD(); err != nil {
		return err
	}
	raw, err := p.rd(gpioB)
	if err != nil {
		return err
	}
	p.switches = ^raw
	if err := p.wr(enableB, 0xff); err != nil {
		return err
	}
	p.pendingLED = 0xff
	if err := p.followSwitches(); err != nil {
		return err
	}
	if err := p.prepareDisplay(); err != nil {
		return err
	}
	return p.paint(80)
}

func (p *CPU1) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	var err error
	if p.bankReady {
		err = errors.Join(p.wr(latchA, 0xff), p.wr(enableB, 0), p.wr(enableA, 0))
		raw, e := p.rd(latchA)
		if e == nil && raw != 0xff {
			e = fmt.Errorf("LED shutdown latch %02x", raw)
		}
		err = errors.Join(err, e)
	}
	err = errors.Join(err, p.releaseKeys())
	if p.lcdReady {
		err = errors.Join(err, p.command(1))
	}
	return errors.Join(err, p.bus.Close())
}

// INTFB is the latched evidence for B even if a GPIO sample missed INTB.
// A low wire alone never fabricates a switch change. Retry a failed snapshot
// after INTCAPB has cleared the hardware flag.
func (p *CPU1) serviceSwitches(low bool, irq *InterruptSource) error {
	flags, err := p.rd(flagsB)
	if err != nil {
		return err
	}
	if flags != 0 {
		p.refresh = true
		p.flags = flags
		first, err := p.rd(captureB)
		if err != nil {
			return err
		}
		p.captured = ^first
	}
	if !low && !p.refresh && !p.firstPoll {
		return nil
	}
	raw, err := p.rd(gpioB)
	if err != nil {
		return err
	}
	p.firstPoll = false
	changed := p.switches ^ (^raw)
	p.pendingLED |= changed
	p.switches = ^raw
	if p.refresh || changed != 0 {
		irq.Request()
	}
	p.refresh = false
	return nil
}

// Called under the same lock as guest OUT and terminal commands.
// Keep failed bits for retry, but let later explicit writes supersede them.
func (p *CPU1) followSwitches() error {
	if p.pendingLED == 0 {
		return nil
	}
	return p.leds.writeMaskedLocked(^p.switches, p.pendingLED)
}

func (p *CPU1) poll(now time.Time, inputs *PanelInputs) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return errors.New("CPU1 closed")
	}
	pins := p.pins()
	if pins.INTA && !p.intaLow {
		inputs.LED.Request()
	}
	p.intaLow = pins.INTA
	err := p.serviceSwitches(pins.INTB, inputs.Switch)
	if err == nil {
		err = p.followSwitches()
	}
	var button byte
	if pins.Button {
		button = 1
	}
	p.button.update(button, now, 30*time.Millisecond)
	inputs.sample(p.button.stable != 0, pins.ExternalA, pins.ExternalB)
	if !now.Before(p.nextKey) {
		p.nextKey = now.Add(20 * time.Millisecond)
		key, e := p.scan()
		if e != nil {
			p.key.since = now
			err = errors.Join(err, e)
		} else if p.key.update(key, now, 40*time.Millisecond) {
			p.lastKey = key
			err = errors.Join(err, inputs.PressKey(key))
		}
	}
	rows, guest, epoch := inputs.LCD.Snapshot()
	if guest {
		if epoch != p.lcdEpoch {
			if e := p.command(1); e != nil {
				return errors.Join(err, e)
			}
			// Clear already blanked DDRAM. Paint the first character on this tick.
			for i := range p.rows {
				p.rows[i] = blankLCDRow
			}
			p.lcdEpoch = epoch
		}
		p.target = rows
	} else if p.guestLCD || !now.Before(p.nextLCD) {
		p.nextLCD = now.Add(200 * time.Millisecond)
		err = errors.Join(err, p.prepareDisplay())
	}
	p.guestLCD = guest
	// Bound display traffic so switch and keypad sampling take priority.
	return errors.Join(err, p.paint(2))
}

// Start returns a synchronous stop function. Call it before closing the bus.
func (p *CPU1) Start(inputs *PanelInputs, report func(error)) func() {
	p.mu.Lock()
	p.rate = &inputs.LED.controller.Rate
	p.mu.Unlock()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		var nextReport time.Time
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				now := time.Now()
				if err := p.poll(now, inputs); err != nil && !now.Before(nextReport) {
					report(err)
					nextReport = now.Add(time.Second)
				}
			}
		}
	}()
	return func() { close(stop); <-done }
}
