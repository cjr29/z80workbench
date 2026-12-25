package devices

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestClockDisplay(t *testing.T) {
	r := new(ClockRate)
	p := &CPU1{rate: r, switches: 0x81}
	r.Update(50, 3125050, 250*time.Millisecond)
	if err := p.prepareDisplay(); err != nil || p.target[1] != "Z80    12.50 MHz    " || p.target[0] != "CPU1 SW 10000001    " {
		t.Fatal(err, p.target)
	}
	for _, row := range p.target {
		if len(row) != 20 {
			t.Fatal(row)
		}
	}
	for _, base := range []uint64{100, ^uint64(0)} {
		r.Update(base, 1, time.Second)
		if r.MHz() != 0 {
			t.Fatal(r.MHz())
		}
	}
	r.Update(0, 1, 0)
	if r.MHz() != 0 {
		t.Fatal(r.MHz())
	}
	r.Update(0, 100, time.Second)
	r.Idle()
	if r.MHz() != 0 {
		t.Fatal(r.MHz())
	}
}
func TestPendingTransitions(t *testing.T) {
	c := NewInterruptController()
	var wg sync.WaitGroup
	var sources []*InterruptSource
	for i := 0; i < 8; i++ {
		s, _ := c.RegisterInterruptSource(fmt.Sprint(i), byte(i*2))
		sources = append(sources, s)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				s.Request()
				s.Request()
				s.Clear()
				s.Clear()
			}
			s.Request()
		}()
	}
	wg.Wait()
	for i, s := range sources {
		if !c.HasPendingInterrupt() || c.GetInterruptVector() != byte(i*2) {
			t.Fatal(i)
		}
		s.Clear()
	}
	if c.HasPendingInterrupt() {
		t.Fatal("stale request")
	}
}
