package devices

import (
	"strings"
	"testing"
	"time"
)

// Reconstruct DDRAM from the actual enable strobes, independently of p.target.
func TestLCDOwnershipOnBus(t *testing.T) {
	p, b, s := panelFixture(t)
	now := time.Now()
	index := 0
	skip := 14 // HD44780 reset nibbles before byte mode
	var ram [128]byte
	addr := 0
	paint := func(ticks int) [4]string {
		t.Helper()
		for i := 0; i < ticks; i++ {
			now = now.Add(5 * time.Millisecond)
			if e := p.poll(now, s); e != nil {
				t.Fatal(e)
			}
		}
		var high byte
		for ; index < len(b.writes); index++ {
			if b.addresses[index] != 0x27 {
				continue
			}
			if skip > 0 {
				skip--
				continue
			}
			w := b.writes[index]
			if len(w) != 3 || w[0] != w[2] || w[1] != w[0]|4 || w[0]&14 != 8 {
				t.Fatal(w)
			}
			if high == 0 {
				high = w[0]
				continue
			}
			v := high&240 | w[0]>>4
			if high&1 != 0 {
				ram[addr] = v
				addr++
			} else if v == 1 {
				for i := range ram {
					ram[i] = ' '
				}
				addr = 0
			} else if v >= 128 {
				addr = int(v & 127)
			} else {
				t.Fatal(v)
			}
			high = 0
		}
		if high != 0 {
			t.Fatal("partial pulse pair")
		}
		var rows [4]string
		for i, a := range []int{0, 64, 20, 84} {
			rows[i] = strings.TrimRight(string(ram[a:a+20]), " ")
		}
		return rows
	}
	write := func(line string) {
		for _, c := range []byte(line) {
			s.LCD.Out(5, c)
		}
	}
	if !strings.Contains(paint(60)[1], "MHz") {
		t.Fatal("missing statistics")
	}
	write("p")
	if rows := paint(1); rows != [4]string{"", "", "", "p"} {
		t.Fatal(rows)
	}
	write("artial")
	if rows := paint(8); rows != [4]string{"", "", "", "partial"} {
		t.Fatal(rows)
	}
	write("\r\n")
	if rows := paint(60); rows != [4]string{"", "", "partial", ""} {
		t.Fatal(rows)
	}
	write("two\nthree\nfour\n\n12345678901234567890extra")
	if rows := paint(60); rows != [4]string{"three", "four", "", "12345678901234567890"} {
		t.Fatal(rows)
	}
	write("\nunfinished")
	if rows := paint(120); rows != [4]string{"four", "", "12345678901234567890", "unfinished"} {
		t.Fatal(rows)
	}
	s.LCD.Stats()
	if rows := paint(60); !strings.Contains(rows[1], "MHz") {
		t.Fatal(rows)
	}
	write("new#")
	if rows := paint(60); rows != [4]string{"", "", "", "new#"} {
		t.Fatal(rows)
	}
	if s.LED.controller.HasPendingInterrupt() {
		t.Fatal("false interrupt")
	}
}
