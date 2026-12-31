package main

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"testing"
)

func monitorSymbols(t *testing.T) map[string]uint16 {
	data, e := os.ReadFile("../sampleZ80code/monitor.map")
	if e != nil {
		t.Fatal(e)
	}
	syms := map[string]uint16{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[1] != "=" {
			continue
		}
		v, e := strconv.ParseUint(strings.TrimPrefix(f[2], "$"), 16, 16)
		if e != nil {
			t.Fatal(line)
		}
		syms[f[0]] = uint16(v)
	}
	return syms
}

func TestKeypadPool(t *testing.T) {
	oldL, oldS := leds, switches
	defer func() { leds, switches = oldL, oldS }()
	selectDevices("virtual")
	if err := configureCPU(); err != nil {
		t.Fatal(err)
	}
	timerServiceInstance.Stop()
	image, e := os.ReadFile("../sampleZ80code/monitor.o")
	if e != nil {
		t.Fatal(e)
	}
	mem.Load(0, image)
	m := monitorSymbols(t)
	var out bytes.Buffer
	terminalDevice.SetOutputHandler(func(b byte) { out.WriteByte(b) })
	word := func(p uint16) uint16 { return uint16(mem.Read(p)) | uint16(mem.Read(p+1))<<8 }
	// At a stable boundary every address occurs once across both rings and
	// the optional record held by a preempted TASK0.
	check := func(queued int, owned uint16) {
		t.Helper()
		seen := map[uint16]bool{}
		if owned != 0 {
			seen[owned] = true
		}
		for _, name := range []string{"IQDESC", "FREEDESC"} {
			d := m[name]
			n := int(mem.Read(d + 3))
			if name == "IQDESC" && n != queued {
				t.Fatalf("queued %d want %d", n, queued)
			}
			for i := 0; i < n; i++ {
				p := word(word(d) + 2*((uint16(mem.Read(d+4))+uint16(i))%10))
				if seen[p] || p < m["STRING_HEAP"] || p >= m["STRING_HEAP"]+820 || (p-m["STRING_HEAP"])%82 != 0 {
					t.Fatalf("bad record %x", p)
				}
				if name == "IQDESC" && mem.Read(p) != 6 {
					t.Fatal("source")
				}
				seen[p] = true
			}
		}
		if len(seen) != 10 {
			t.Fatal("record leak", seen)
		}
	}
	step := func() { cpu.INT = interruptController.HasPendingInterrupt(); cpu.Step() }
	idle := func(task byte) {
		t.Helper()
		for i := 0; i < 30000; i++ {
			step()
			if cpu.Halted && cpu.IFF1 && !interruptController.HasPendingInterrupt() {
				if mem.Read(m["CURRENT_TASK"]) != task || cpu.SP != m[[]string{"TCB_TASK0@STACK_TOP", "TCB_TASK1@STACK_TOP"}[task]] {
					t.Fatalf("task/stack at %x SP=%x", cpu.PC, cpu.SP)
				}
				return
			}
		}
		t.Fatal("idle timeout")
	}
	key := func(b byte, task byte) {
		if e := panelInputs.PressKey(b); e != nil {
			t.Fatal(e)
		}
		idle(task)
	}
	tick := func(task byte) { timerServiceInstance.source.Request(); idle(task) }
	idle(0)
	check(0, 0)
	for round := 1; round <= 3; round++ {
		tick(1)
		out.Reset()
		for i := 0; i < 10; i++ {
			key(byte('0'+i), 1)
			key('#', 1)
			check(i+1, 0)
		}
		key('D', 1)
		key('#', 1)
		check(10, 0)
		if out.Len() != 0 || mem.Read(m["KEYPAD_DROPS"]) != byte(round) {
			t.Fatal("drop policy")
		}
		tick(0)
		check(0, 0)
		if out.String() != "\n0\n$ \n1\n$ \n2\n$ \n3\n$ \n4\n$ \n5\n$ \n6\n$ \n7\n$ \n8\n$ \n9\n$ " {
			t.Fatal(out.String())
		}
	}
	out.Reset()
	key('A', 0)
	key('B', 0)
	if e := panelInputs.PressKey('#'); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 4000 && out.Len() < 2; i++ {
		step()
	}
	if out.String() != "\nA" || !cpu.IFF1 {
		t.Fatal("output not preemptible")
	}
	owned := cpu.DE()
	registers := func() [8]uint16 {
		return [8]uint16{cpu.PC, cpu.SP, cpu.AF(), cpu.BC(), cpu.DE(), cpu.HL(), cpu.IX(), cpu.IY()}
	}
	saved := registers()
	tick(1)
	check(0, owned)
	for i := 0; i < 10; i++ {
		key('C', 1)
		key('#', 1)
		check(min(i+1, 9), owned)
	}
	if mem.Read(m["KEYPAD_DROPS"]) != 4 {
		t.Fatal("in-flight record reused")
	}
	timerServiceInstance.source.Request()
	for i := 0; i < 300 && registers() != saved; i++ {
		step()
	}
	if registers() != saved {
		t.Fatal("context not restored")
	}
	idle(0)
	check(0, 0)
	if out.String() != "\nAB\n$ "+strings.Repeat("\nC\n$ ", 9) {
		t.Fatal(out.String())
	}

	// Force a full indication after allocation. The ISR must roll back.
	tick(1)
	mem.Write(m["IQDESC"]+2, 0)
	key('D', 1)
	key('#', 1)
	mem.Write(m["IQDESC"]+2, 10)
	check(0, 0)
	if mem.Read(m["KEYPAD_DROPS"]) != 5 {
		t.Fatal("missing rollback")
	}
	out.Reset()
	key('1', 1)
	key('#', 1)
	key('2', 1)
	terminalDevice.QueueLine("Hello")
	idle(1)
	check(0, 0)
	tick(0)
	rows, _, _ := panelInputs.LCD.Snapshot()
	if strings.TrimSpace(rows[3]) != "2" || out.String() != "Hello\n$ \n1\n$ " {
		t.Fatal(rows, out.String())
	}
	key('#', 0)
	if out.String() != "Hello\n$ \n1\n$ \n2\n$ " {
		t.Fatal(out.String())
	}
	check(0, 0)
}
