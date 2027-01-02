// Package rtc exposes a snapshot and a staged write to a single Z80 bus owner.
package rtc

import "time"

const (
	Control  = 10
	Data     = 11
	Snapshot = 1
	Begin    = 2
	Commit   = 3
)
const (
	Unset byte = iota
	OK
	Invalid
	ReadOnly
	Fault
)
const layout = "2006-01-02 15:04:05"

// A future hardware clock can report Fault for a failed bus transaction.
// Calendar fields are local wall time. No time zone crosses the guest bus.
type Clock interface {
	Read() (time.Time, byte)
	Set(time.Time) byte
}

type Host struct{}

func (Host) Read() (time.Time, byte) { return time.Now(), OK }
func (Host) Set(time.Time) byte      { return ReadOnly }

// Manual uses UTC purely for calendar arithmetic, without DST or zone shifts.
type Manual struct {
	Millis  func() int64
	base    time.Time
	set     bool
	started int64
}

func (m *Manual) Set(t time.Time) byte {
	m.base = t
	m.started = m.Millis()
	m.set = true
	return OK
}
func (m *Manual) Read() (time.Time, byte) {
	if !m.set {
		return time.Time{}, Unset
	}
	elapsed := m.Millis() - m.started
	if elapsed < 0 {
		return time.Time{}, Fault
	}
	return time.Unix(m.base.Unix()+elapsed/1000, 0).UTC(), OK
}

type Device struct {
	Clock   Clock
	buf     [len(layout)]byte
	pos     int
	writing bool
	status  byte
}

func (d *Device) In(port uint16) byte {
	if byte(port) == Control {
		return d.status
	}
	if d.writing || d.status != OK || d.pos >= len(d.buf) {
		return 0
	}
	d.pos++
	return d.buf[d.pos-1]
}

func (d *Device) Out(port uint16, v byte) {
	if byte(port) == Data {
		if !d.writing || d.pos >= len(d.buf) {
			d.writing = false
			d.status = Invalid
			return
		}
		d.buf[d.pos] = v
		d.pos++
		return
	}
	complete := d.writing && d.pos == len(d.buf)
	d.writing = false
	d.status = Invalid
	d.pos = len(d.buf)
	switch v {
	case Snapshot:
		t, status := d.Clock.Read()
		d.status = status
		if status != OK {
			return
		}
		if t.Year() < 1 || t.Year() > 9999 {
			d.status = Fault
			return
		}
		copy(d.buf[:], t.Format(layout))
		d.pos = 0
	case Begin:
		d.pos = 0
		d.writing = true
		d.status = OK
	case Commit:
		if !complete {
			return
		}
		// Parse validates Gregorian month lengths, leap years and clock fields.
		// Round-trip to reject noncanonical spellings accepted by time.Parse.
		s := string(d.buf[:])
		t, err := time.Parse(layout, s)
		if err != nil || t.Year() == 0 || t.Format(layout) != s {
			return
		}
		d.status = d.Clock.Set(t)
	}
}
