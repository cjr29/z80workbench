package devices

import (
	"sync"
)

// LCDDisplay is the guest's 20x4 screen. Only the panel poller touches I2C.
type LCDDisplay struct {
	mu    sync.Mutex
	guest bool
	epoch uint64
	rows  [4]string
	line  [20]byte
	n     int
}

const blankLCDRow = "                    "

func (d *LCDDisplay) Out(_ uint16, v byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.guest {
		d.guest = true
		d.epoch++
		for i := range d.rows {
			d.rows[i] = blankLCDRow
		}
	}
	switch {
	case v == '\n':
		copy(d.rows[:], d.rows[1:])
		d.rows[3] = blankLCDRow
		d.n = 0
	case v >= 32 && v <= 126 && d.n < len(d.line):
		d.line[d.n] = v
		d.n++
		d.rows[3] = string(d.line[:d.n]) + blankLCDRow[d.n:]
	}
}

func (d *LCDDisplay) Stats() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.guest = false
	d.n = 0
	d.rows = [4]string{}
}

func (d *LCDDisplay) Snapshot() ([4]string, bool, uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rows, d.guest, d.epoch
}
