package devices

import (
	"errors"
	"strings"
)

const legends = "D#0*C987B654A321"

// PressKey latches one raw legend until IN 06. Overrun preserves the unread byte.
func (s *PanelInputs) PressKey(key byte) error {
	if strings.IndexByte(legends, key) < 0 {
		return errors.New("use one keypad legend 0-9 A-D * #")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.key != 0 {
		return errors.New("keypad overrun: new press discarded")
	}
	s.key = key
	s.Keypad.Request()
	return nil
}

func (s *PanelInputs) ReadKey(uint16) byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.key
	s.key = 0
	s.Keypad.Clear()
	return key
}
