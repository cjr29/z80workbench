// Package serialrx implements the optional character input extension on port 9.
// The owner serializes calls. No command parsing or local echo happens here.
package serialrx

type FIFO struct {
	Enabled, Paused bool
	data            [256]byte
	head, n         int
	cr, discard     bool
}

func (q *FIFO) Control(v byte) {
	switch v {
	case 0:
		*q = FIFO{}
	case 1, 3:
		q.Enabled = true
		q.Paused = v == 3
	}
}
func (q *FIFO) Available() bool { return q.n > 0 }
func (q *FIFO) add(c byte)      { q.data[(q.head+q.n)%len(q.data)] = c; q.n++ }
func (q *FIFO) Read() byte {
	if q.n == 0 {
		return 0
	}
	c := q.data[q.head]
	q.head = (q.head + 1) % len(q.data)
	q.n--
	return c
}

// Keep two slots for CAN+LF. In a sustained overrun discard through
// the first delimiter for which the cancellation can also be delivered.
func (q *FIFO) Lost() { q.discard = true; q.cr = false }
func (q *FIFO) Receive(c byte) {
	skip := q.cr && c == '\n'
	q.cr = c == '\r'
	if skip {
		return
	}
	if c == '\r' {
		c = '\n'
	}
	if q.n >= len(q.data)-2 || (c != 8 && c != '\n' && (c < 32 || c > 127)) {
		q.discard = true
	}
	if q.discard {
		if c == '\n' && q.n <= len(q.data)-2 {
			q.add(24)
			q.add('\n')
			q.discard = false
		}
		return
	}
	q.add(c)
}
