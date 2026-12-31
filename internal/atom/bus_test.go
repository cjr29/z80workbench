package atom

import (
	"os"
	"strings"
	"testing"

	"github.com/ha1tch/zen80/memory"
	"github.com/ha1tch/zen80/z80"
)

func TestFrames(t *testing.T) {
	b := New(nil)
	feed := func(s string, want int) {
		t.Helper()
		bad := 0
		for _, c := range []byte(s) {
			if !b.Receive(c) {
				bad++
			}
		}
		if bad != want {
			t.Fatalf("%q: %d errors", s, bad)
		}
	}
	read := func(s string) {
		t.Helper()
		for _, c := range []byte(s + "\n") {
			if !b.Pending() || b.GetInterruptVector() != 2 || b.In(0xab01) != c {
				t.Fatalf("bad frame %q", s)
			}
		}
	}
	feed("aX\bB", 0)
	if b.Pending() {
		t.Fatal("early interrupt")
	}
	feed("\r", 0)
	read("aB")
	feed("\n", 0)
	if b.Pending() {
		t.Fatal("duplicate LF")
	}
	feed("\r\r", 0)
	feed("drop\n", 1)
	read("")
	read("")
	full := strings.Repeat("A", 80)
	feed(full+"\n", 0)
	feed(full+"B\r\n", 1)
	read(full)
	feed("lost", 0)
	b.Lost()
	feed("tail\r\nok\n", 0)
	read("ok")
	feed("bad\x00line\n", 1)
	if b.Pending() || b.In(1) != 0 {
		t.Fatal("stale input")
	}
}

func TestSources(t *testing.T) {
	b := New(nil)
	b.Poll(1, true)
	b.Poll(20, false)
	b.Poll(30, true)
	b.Poll(54, true)
	if b.Pending() {
		t.Fatal("bounce")
	}
	b.Poll(55, true)
	b.Receive('\n')
	b.Poll(1501, true)
	if b.GetInterruptVector() != 0 || b.In(0x1200) != 50 || b.GetInterruptVector() != 2 || b.In(1) != 10 || b.GetInterruptVector() != 8 || b.In(0xff04) != 1 {
		t.Fatal("priority or independent ack")
	}
	b.Poll(1502, true)
	if b.Pending() {
		t.Fatal("repeated press or timer backlog")
	}
	b.Out(0xff00, 0)
	b.Poll(3000, false)
	b.Poll(3030, false)
	if b.Pending() || b.In(4) != 0 {
		t.Fatal("release")
	}
	b.Out(0, 2)
	b.Poll(3049, false)
	if b.Pending() {
		t.Fatal("early timer")
	}
	b.Poll(3050, false)
	if !b.Pending() || b.In(0) != 2 {
		t.Fatal("timer")
	}
	for _, p := range []uint16{3, 5, 6, 7, 8} {
		b.Out(p, 1)
		if b.In(p) != 0 || b.Pending() {
			t.Fatal(p)
		}
	}
	for i, w := range []uint32{0x001000, 0x081000, 0x101000, 0x100000, 0x100010, 0x000010, 0x001010, 0x101010} {
		b.Out(0xaa02, ^(byte(1) << i))
		if b.In(2) != 1<<i || b.Pixel() != w || b.Pending() {
			t.Fatal(i)
		}
	}
	b.Out(2, 255)
	if b.Pixel() != 0 {
		t.Fatal("off")
	}
}

func TestMonitor(t *testing.T) {
	image, err := os.ReadFile("../../sampleZ80code/monitor.o")
	if err != nil {
		t.Fatal(err)
	}
	m := memory.NewRAM()
	m.Load(0, image)
	var out strings.Builder
	b := New(func(c byte) { out.WriteByte(c) })
	c := z80.New(m, b)
	idle := func(ms int64, press bool) {
		t.Helper()
		b.Poll(ms, press)
		for i := 0; i < 30000; i++ {
			c.INT = b.Pending()
			if c.Halted && !c.INT && c.IFF1 {
				return
			}
			c.Step()
		}
		t.Fatalf("stuck PC=%04x output %q", c.PC, out.String())
	}
	b.Receive('A') // typed during boot
	idle(0, false)
	idle(1, false)
	if out.String() != "$ A" {
		t.Fatal(out.String())
	}
	b.Receive('\r')
	idle(2, false)
	b.Receive('\n')
	b.Receive('\n')
	idle(3, false)
	full := strings.Repeat("X", 80)
	for _, v := range []byte(full + "\n" + full + "X\n") {
		b.Receive(v)
	}
	idle(4, false)
	wrapped := full[:78] + "\n" + full[78:]
	if out.String() != "$ A\n$ \n$ "+wrapped+"\n$ "+wrapped+"\nLine rejected\n$ " {
		t.Fatal(out.String())
	}
	idle(500, false)
	if b.LED != 2 {
		t.Fatal(b.LED)
	}
	b.Receive('B')
	b.Receive('\n')
	idle(510, true)
	if !strings.HasSuffix(out.String(), "$ B\n$ ") {
		t.Fatal("waited for timer", out.String())
	}
	idle(535, true)
	idle(1000, true)
	if !strings.HasSuffix(out.String(), "Detected a button state change.\n$ ") {
		t.Fatal(out.String())
	}
	idle(1500, true)
	if b.LED != 4 || strings.Count(out.String(), "button") != 1 {
		t.Fatal(b.LED, out.String())
	}
}
