package devices

import (
	"github.com/cjr29/z80workbench/internal/serialrx"
	"sync"
)

// TerminalDevice provides line-buffered keyboard input and byte-oriented output.
type TerminalDevice struct {
	rx           serialrx.FIFO
	mu           sync.RWMutex
	input        []byte
	outputWriter func(uint8)
	interrupt    *InterruptSource
}

func NewTerminalDevice() *TerminalDevice {
	return &TerminalDevice{}
}

func (d *TerminalDevice) SetInterruptSource(source *InterruptSource) {
	d.mu.Lock()
	d.interrupt = source
	if len(d.input) > 0 && source != nil {
		source.Request()
	}
	d.mu.Unlock()
}

// QueueLine adds a submitted keyboard line and its line feed to the input buffer.
func (d *TerminalDevice) QueueLine(line string) {
	d.mu.Lock()
	if d.rx.Enabled {
		for _, c := range []byte(line + "\n") {
			d.rx.Receive(c)
		}
	} else {
		d.input = append(d.input, line...)
		d.input = append(d.input, '\n')
	}
	d.signal()
	d.mu.Unlock()
}
func (d *TerminalDevice) signal() {
	if d.interrupt == nil {
		return
	}
	if !d.rx.Paused && (len(d.input) > 0 || d.rx.Available()) {
		d.interrupt.Request()
	} else {
		d.interrupt.Clear()
	}
}
func (d *TerminalDevice) Control(_ uint16, v byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.rx.Control(v)
	d.signal()
}
func (d *TerminalDevice) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.input = nil
	d.rx.Control(0)
	d.signal()
}
func (d *TerminalDevice) CharacterMode() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.rx.Enabled
}
func (d *TerminalDevice) Key(c byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.rx.Enabled {
		d.rx.Receive(c)
		d.signal()
	}
}

// HasInput reports whether unread keyboard characters remain.
func (d *TerminalDevice) HasInput() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.input) > 0 || d.rx.Available()
}

// In reads one queued keyboard character.
func (d *TerminalDevice) In(_ uint16) uint8 {
	d.mu.Lock()
	defer d.mu.Unlock()
	defer d.signal()
	if len(d.input) == 0 {
		return d.rx.Read()
	}
	character := d.input[0]
	d.input = d.input[1:]
	return character
}

// SetOutputHandler sets the callback for bytes written to the terminal port.
func (d *TerminalDevice) SetOutputHandler(handler func(uint8)) {
	d.mu.Lock()
	d.outputWriter = handler
	d.mu.Unlock()
}

// Out sends one byte written to the terminal port to its output handler.
func (d *TerminalDevice) Out(_ uint16, value uint8) {
	d.mu.RLock()
	handler := d.outputWriter
	d.mu.RUnlock()
	if handler != nil {
		handler(value)
	}
}
