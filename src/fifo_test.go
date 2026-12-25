package main

import (
	"os"
	"testing"

	"github.com/cjr29/z80workbench/src/devices"
	"github.com/ha1tch/zen80/memory"
	"github.com/ha1tch/zen80/z80"
)

const (
	fqInit = 3 + 3*iota
	fqPush
	fqPop
	fqPushDI
	fqPopDI
	fqPushTask
	fqPopTask
)

type fifoMachine struct {
	*z80.Z80
	ram *memory.RAM
	t   *testing.T
}

func newFIFO(t *testing.T) *fifoMachine {
	image, err := os.ReadFile("../sampleZ80code/fifo_demo.bin")
	if err != nil {
		t.Fatal(err)
	}
	m := memory.NewRAM()
	m.Load(0, image)
	f := &fifoMachine{z80.New(m, devices.NewInterruptController()), m, t}
	f.I, f.IM = 0x40, 2
	m.Load(0x4000, []byte{0, 0x41})
	f.SetIX(0x8000)
	f.SetIY(0xaabb)
	f.SetBC(0x1234)
	f.SetHL(0x81ff)
	return f
}

// Inject a level request before instruction n. A NOP at the return address
// lets a deferred interrupt run even when it arrived during the last RET.
func (f *fifoMachine) call(entry uint16, enabled, fail bool, n int) int {
	f.t.Helper()
	ix, hl, de := f.IX(), f.HL(), f.DE()
	f.PC, f.SP = entry, 0xeffe
	f.ram.Load(f.SP, []byte{0, 0x50})
	f.IFF1, f.IFF2 = enabled, enabled
	serviced := false
	for i := 0; i < 200; i++ {
		if i == n {
			f.INT = true
		}
		if f.PC == 0x5001 {
			if serviced != (n >= 0) || f.INT || f.SP != 0xf000 || f.IFF1 != enabled || f.IFF2 != enabled || (f.F&1 != 0) != fail || f.IX() != ix || f.HL() != hl || f.IY() != 0xaabb || f.BC() != 0x1234 || ((fail || entry != fqPop && entry != fqPopDI && entry != fqPopTask) && f.DE() != de) {
				f.t.Fatalf("entry %d IRQ step %d serviced %v SP %x IFF %v/%v carry %d DE %x", entry, n, serviced, f.SP, f.IFF1, f.IFF2, f.F&1, f.DE())
			}
			return i - 1
		}
		pc := f.PC
		f.Step()
		if f.PC == 0x4100 {
			if serviced || f.IFF1 || f.IFF2 || (pc != entry && pc != 0x5000 && f.ram.Read(pc) != 0xed && f.ram.Read(pc) != 0xf3) {
				f.t.Fatalf("unexpected interrupt at %04x step %d", pc, n)
			}
			serviced = true
			f.INT = false
		}
	}
	f.t.Fatalf("stuck at %04x", f.PC)
	return 0
}

func TestFIFOQueues(t *testing.T) {
	for _, on := range []bool{false, true} {
		f := newFIFO(t)
		f.A = 255
		f.call(fqInit, on, false, -1)
		f.SetIX(0x8010)
		f.SetHL(0x9000)
		f.A = 1
		f.call(fqInit, on, false, -1)
		f.A = 0
		f.call(fqInit, on, true, -1)
		for round := 0; round < 2; round++ {
			f.SetDE(0xffff)
			f.call(fqPush, on, false, -1)
			f.call(fqPush, on, true, -1)
			f.SetIX(0x8000)
			for j := 0; j < 255; j++ {
				f.SetDE(uint16(j * 257))
				f.call(fqPush, on, false, -1)
			}
			f.call(fqPush, on, true, -1)
			for j := 0; j < 255; j++ {
				f.call(fqPop, on, false, -1)
				if f.DE() != uint16(j*257) {
					t.Fatal(j, f.DE())
				}
			}
			f.call(fqPop, on, true, -1)
			f.SetIX(0x8010)
			f.call(fqPop, on, false, -1)
			if f.DE() != 0xffff {
				t.Fatal(f.DE())
			}
			f.call(fqPop, on, true, -1)
		}
	}
}

func TestFIFOIM2(t *testing.T) {
	for _, entry := range []uint16{fqPush, fqPop, fqPushTask, fqPopTask} {
		steps := 1
		for n := -1; n < steps; n++ {
			f := newFIFO(t)
			f.A = 3
			f.call(fqInit, false, false, -1)
			op := byte(fqPushDI)
			pop := entry == fqPop || entry == fqPopTask
			if pop {
				op = fqPopDI
				for _, v := range []uint16{1, 2} {
					f.SetDE(v)
					f.call(fqPushDI, false, false, -1)
				}
			}
			// Save AF/DE, push 2 or pop into DE, record ISR result, restore, EI/RETI.
			f.ram.Load(0x4100, []byte{0xf5, 0xd5, 0x11, 2, 0, 0xcd, op, 0, 0xed, 0x53, 0, 0x60, 0xd1, 0xf1, 0xfb, 0xed, 0x4d})
			f.SetDE(1)
			count := f.call(entry, true, false, n)
			if n < 0 {
				steps = count
				continue
			}
			a, b := f.DE(), uint16(f.ram.Read(0x6000))
			if !pop {
				f.call(fqPopDI, false, false, -1)
				a = f.DE()
				f.call(fqPopDI, false, false, -1)
				b = f.DE()
			}
			if !(a == 1 && b == 2 || a == 2 && b == 1) {
				t.Fatalf("entry %d boundary %d results %d %d", entry, n, a, b)
			}
			f.call(fqPopDI, false, true, -1)
		}
		t.Logf("entry %d: %d interrupt boundaries", entry, steps)
	}
}

// Before DI the interrupt can make a failing operation succeed. After DI
// it must wait for the failed operation to return, preserving carry.
func TestFIFOSingleSlot(t *testing.T) {
	for _, entry := range []uint16{fqPush, fqPop} {
		for n := 0; n <= 8; n++ {
			f := newFIFO(t)
			f.A = 1
			f.call(fqInit, false, false, -1)
			op := byte(fqPushDI)
			if entry == fqPush {
				op = fqPopDI
				f.SetDE(7)
				f.call(fqPushDI, false, false, -1)
			}
			f.ram.Load(0x4100, []byte{0xf5, 0xd5, 0x11, 7, 0, 0xcd, op, 0, 0xed, 0x53, 0, 0x60, 0xd1, 0xf1, 0xfb, 0xed, 0x4d})
			f.SetDE(9)
			late := n >= 3 // JP, LD A,I, DI
			f.call(entry, true, late, n)
			if f.ram.Read(0x6000) != 7 {
				t.Fatal("ISR result", entry, n)
			}
			if entry == fqPush && !late {
				f.call(fqPopDI, false, false, -1)
				if f.DE() != 9 {
					t.Fatal("lost producer", n)
				}
			}
			if entry == fqPop {
				if late {
					f.call(fqPopDI, false, false, -1)
				}
				if f.DE() != 7 {
					t.Fatal("lost consumer", n)
				}
			}
			f.call(fqPopDI, false, true, -1)
		}
	}
}
