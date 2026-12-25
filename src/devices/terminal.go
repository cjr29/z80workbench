package devices

import "sync"

// TerminalDevice provides line-buffered keyboard input and byte-oriented output.
type TerminalDevice struct {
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
	d.input = append(d.input, line...)
	d.input = append(d.input, '\n')
	if d.interrupt != nil {
		d.interrupt.Request()
	}
	d.mu.Unlock()
}

// HasInput reports whether unread keyboard characters remain.
func (d *TerminalDevice) HasInput() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.input) > 0
}

// In reads one queued keyboard character.
func (d *TerminalDevice) In(_ uint16) uint8 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.input) == 0 {
		return 0
	}

	character := d.input[0]
	d.input = d.input[1:]
	if len(d.input) == 0 && d.interrupt != nil {
		d.interrupt.Clear()
	}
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
