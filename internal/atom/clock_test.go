package atom

import (
	"github.com/ha1tch/zen80/memory"
	"github.com/ha1tch/zen80/z80"
	"os"
	"strings"
	"testing"
)

func TestClockMonitor(t *testing.T) {
	image, err := os.ReadFile("../../sampleZ80code/monitor.o")
	if err != nil {
		t.Fatal(err)
	}
	ram := memory.NewRAM()
	var out strings.Builder
	bus := New(func(c byte) { out.WriteByte(c) })
	cpu := z80.New(ram, bus)
	run := func(ms int64, input, want string) {
		t.Helper()
		out.Reset()
		bus.Poll(ms, false)
		for _, c := range []byte(input) {
			bus.Receive(c)
		}
		for i := 0; i < 30000; i++ {
			cpu.INT = bus.Pending()
			if cpu.Halted && !cpu.INT {
				break
			}
			cpu.Step()
		}
		if !cpu.Halted || out.String() != want {
			t.Fatalf("%q got %q want %q pc=%x", input, out.String(), want, cpu.PC)
		}
	}
	boot := func(ms int64) { cpu.Reset(); ram.Load(0, image); run(ms, "", "$ ") }
	line := func(ms int64, cmd, reply string) { t.Helper(); run(ms, cmd+"\r\n", cmd+"\n"+reply+"\n$ ") }
	boot(0)
	run(0, "Hello\r", "Hello\n$ ")
	line(0, "#HELP", "#HELP  #TIME  #SETTIME YYYY-MM-DD HH:MM:SS")
	line(0, "#TIMEOUT", "Unknown command. Try #HELP")
	line(0, "#TIME", "Clock unset. Use #SETTIME")
	line(0, "#SETTIME 2027-01-01 21:30:00", "Clock set")
	line(0, "#TIME", "2027-01-01 21:30:00")
	for _, bad := range []string{"#TIME 1", "#SETTIME", "#SETTIME 2100-02-29 01:01:01", "#SETTIME 2028-02-29 24:00:00"} {
		line(1, bad, "Invalid arguments or date/time. Try #HELP")
	}
	line(999, "#TIME", "2027-01-01 21:30:00")
	line(1000, "#TIME", "2027-01-01 21:30:01")
	line(1000, "#SETTIME 2028-02-29 23:59:59", "Clock set")
	boot(2000)
	line(2000, "#TIME", "2028-03-01 00:00:00")
}
