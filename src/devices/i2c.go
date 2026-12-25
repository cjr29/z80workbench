package devices

import (
	"fmt"
	"sync"
)

const blockSize = 8

// A nil panel selects the in-memory device.
type LEDBlock struct {
	panel     *CPU1
	mu        sync.Mutex
	state     byte
	interrupt *InterruptSource
}

type SwitchBlock struct {
	panel   *CPU1
	virtual *LEDBlock
	state   byte
}

func NewVirtualDevices() (*LEDBlock, *SwitchBlock) {
	l := &LEDBlock{state: 0xff}
	return l, &SwitchBlock{virtual: l}
}

// Physical switch updates and LED read-modify-write operations share one lock.
func (l *LEDBlock) lock() *sync.Mutex {
	if l.panel != nil {
		return &l.panel.mu
	}
	return &l.mu
}

func (l *LEDBlock) SetInterruptSource(source *InterruptSource) {
	l.lock().Lock()
	l.interrupt = source
	l.lock().Unlock()
}

func (l *LEDBlock) OnAll() error {
	return l.WriteState(0x00)
}

func (l *LEDBlock) On(ledNumber int) error {
	if err := validateBlockNumber(ledNumber); err != nil {
		return fmt.Errorf("LED: %w", err)
	}
	l.lock().Lock()
	defer l.lock().Unlock()
	return l.writeMaskedLocked(0, 1<<ledNumber)
}

func (l *LEDBlock) OffAll() error {
	return l.WriteState(0xff)
}

func (l *LEDBlock) Off(ledNumber int) error {
	if err := validateBlockNumber(ledNumber); err != nil {
		return fmt.Errorf("LED: %w", err)
	}
	l.lock().Lock()
	defer l.lock().Unlock()
	return l.writeMaskedLocked(255, 1<<ledNumber)
}

// LogicalState lets the UI repaint guest writes without reading the bus.
func (l *LEDBlock) LogicalState() byte {
	l.lock().Lock()
	defer l.lock().Unlock()
	return ^l.state
}

// GetState returns a logical bitmap from the output latch.
func (l *LEDBlock) GetState() (byte, error) { return l.read(false) }

// ReadAndClear acknowledges INTA only after a successful guest IN 02.
func (l *LEDBlock) ReadAndClear() (byte, error) { return l.read(true) }

func (l *LEDBlock) read(ack bool) (byte, error) {
	l.lock().Lock()
	defer l.lock().Unlock()
	if l.panel != nil {
		if l.panel.closed {
			return 0, fmt.Errorf("CPU1 closed")
		}
		raw, err := l.panel.rd(latchA)
		if err != nil {
			return 0, err
		}
		l.state = raw
	}
	if ack && l.interrupt != nil {
		l.interrupt.Clear()
	}
	return ^l.state, nil
}

func (l *LEDBlock) WriteState(state byte) error {
	l.lock().Lock()
	defer l.lock().Unlock()
	return l.writeMaskedLocked(state, 255)
}

func (l *LEDBlock) writeMaskedLocked(value, mask byte) error {
	state := l.state&^mask | value&mask
	if l.panel != nil {
		if err := l.panel.writeLEDLocked(state); err != nil {
			return fmt.Errorf("write LED state: %w", err)
		}
		l.panel.pendingLED &^= mask
	}
	l.state = state
	return nil
}

func (s *SwitchBlock) getState(switchNumber int) (bool, error) {
	if err := validateBlockNumber(switchNumber); err != nil {
		return false, fmt.Errorf("switch: %w", err)
	}
	state, err := s.Read()
	return state&(1<<switchNumber) != 0, err
}

// Read is a host observation. Only IN 03 acknowledges the guest request.
func (s *SwitchBlock) Read() (byte, error) { return s.ReadAndClear(nil) }

func (s *SwitchBlock) ReadAndClear(source *InterruptSource) (byte, error) {
	if s.panel != nil {
		s.panel.mu.Lock()
		defer s.panel.mu.Unlock()
		if s.panel.closed {
			return 0, fmt.Errorf("CPU1 closed")
		}
	}
	if s.virtual != nil {
		s.virtual.mu.Lock()
		defer s.virtual.mu.Unlock()
	}
	if source != nil {
		source.Clear()
	}
	if s.panel != nil {
		return s.panel.switches, nil
	}
	return s.state, nil
}

func validateBlockNumber(number int) error {
	if number < 0 || number >= blockSize {
		return fmt.Errorf("number %d is out of range; expected 0 to %d", number, blockSize-1)
	}
	return nil
}

// SetVirtual applies a simulated bank change without touching the physical bus.
func (s *SwitchBlock) SetVirtual(next byte, irq *InterruptSource) error {
	if s.panel != nil || s.virtual == nil {
		return fmt.Errorf("virtual switches only")
	}
	l := s.virtual
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := s.state ^ next
	if changed == 0 {
		return nil
	}
	s.state = next
	irq.Request()
	return l.writeMaskedLocked(^next, changed)
}
