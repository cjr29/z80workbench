package devices

import (
	"sync"
)

// PanelPins reports active-low inputs as true when asserted.
type PanelPins struct{ INTA, INTB, Button, ExternalA, ExternalB bool }

// PanelInputs belongs to one controller. The CPU1 lock serializes LED and
// switch reads with polling. The other ports share this smaller snapshot
// lock, so publishing an event cannot race with a read clearing its source.
type PanelInputs struct {
	LED, Switch, Button, Keypad, ExternalA, ExternalB *InterruptSource
	mu                                                sync.Mutex
	pressed, a, b                                     bool
	key                                               byte
	LCD                                               LCDDisplay
}

func (s *PanelInputs) sample(pressed, a, b bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pressed && !s.pressed {
		s.Button.Request()
	}
	if a && !s.a {
		s.ExternalA.Request()
	}
	if b && !s.b {
		s.ExternalB.Request()
	}
	s.pressed, s.a, s.b = pressed, a, b
}

func (s *PanelInputs) readLevel(level *bool, irq *InterruptSource) byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	irq.Clear()
	if *level {
		return 1
	}
	return 0
}
func (s *PanelInputs) ReadButton(uint16) byte    { return s.readLevel(&s.pressed, s.Button) }
func (s *PanelInputs) ReadExternalA(uint16) byte { return s.readLevel(&s.a, s.ExternalA) }
func (s *PanelInputs) ReadExternalB(uint16) byte { return s.readLevel(&s.b, s.ExternalB) }
