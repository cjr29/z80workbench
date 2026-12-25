package uifunctions

/*
	statuslights.go implements a Z80 status lights display that renders eight independently controllable indicators.
	It provides methods to set the state of each light by index or by bitmask, and to clear all lights.
	The LEDStatusLights struct uses a tview.TextView to render the lights in a terminal UI.
*/

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/rivo/tview"
)

// LEDCount is the number of indicators rendered by LEDStatusLights.
const LEDCount = 8

// LEDStatusLights renders eight independently controllable red/green indicators.
type LEDStatusLights struct {
	*tview.TextView
	mu    sync.RWMutex
	state uint8
}

// NewLEDStatusLights creates a row of eight unlit red indicators.
func NewLEDStatusLights() *LEDStatusLights {
	lights := &LEDStatusLights{
		TextView: tview.NewTextView().
			SetDynamicColors(true).
			SetTextAlign(tview.AlignLeft),
	}
	lights.SetLabel("CPU Status LEDs ")
	lights.renderLocked()
	return lights
}

// SetStatusLED sets one light by bit index, with bit 0 at the right.
func (l *LEDStatusLights) SetStatusLED(index int, on bool) error {
	if index < 0 || index >= LEDCount {
		return fmt.Errorf("LED index %d is out of range; expected 0 to %d", index, LEDCount-1)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	mask := uint8(1 << index)
	if on {
		l.state |= mask
	} else {
		l.state &^= mask
	}
	l.renderLocked()
	return nil
}

// SetStatusState sets all lights from a bitmask, with bit 0 mapped to the rightmost light.
func (l *LEDStatusLights) SetStatusState(state uint8) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.state = state
	l.renderLocked()
}

// ClearStatus turns off all eight indicators.
func (l *LEDStatusLights) ClearStatus() {
	l.SetStatusState(0)
}

// SetStatus turns on all eight indicators.
func (l *LEDStatusLights) SetStatus() {
	l.SetStatusState(0xff)
}

// GetState returns the current indicator bitmask.
func (l *LEDStatusLights) GetState() uint8 {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.state
}

func (l *LEDStatusLights) renderLocked() {
	var text strings.Builder
	for index := LEDCount - 1; index >= 0; index-- {
		if index < LEDCount-1 {
			text.WriteByte(' ')
		}
		text.WriteString(strconv.Itoa(index))
		if l.state&(1<<index) != 0 {
			text.WriteString(":[green]●[-]")
		} else {
			text.WriteString(":[red]●[-]")
		}
	}
	l.TextView.SetText(text.String())
}
