package main

import (
	"bytes"
	"github.com/cjr29/z80workbench/src/devices"
	"github.com/cjr29/z80workbench/src/uifunctions"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunWakeAndStop(t *testing.T) {
	oldLED, oldSW := leds, switches
	defer func() { leds, switches = oldLED, oldSW }()
	if _, err := selectDevices("virtual"); err != nil {
		t.Fatal(err)
	}
	if err := configureCPU(); err != nil {
		t.Fatal(err)
	}
	timerServiceInstance.Stop()
	image, err := os.ReadFile("../sampleZ80code/monitor.o")
	if err != nil {
		t.Fatal(err)
	}
	mem.Load(0, image)
	var out bytes.Buffer
	terminalDevice.SetOutputHandler(func(b byte) { out.WriteByte(b) })
	var mu sync.Mutex
	var dirty atomic.Bool
	run := func() func() {
		stop, done := make(chan struct{}), make(chan struct{})
		go uifunctions.RunCPU(cpu, interruptController, &mu, &dirty, stop, done)
		return func() {
			close(stop)
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("stop timeout")
			}
		}
	}
	wait := func(cond func() bool) {
		for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
			mu.Lock()
			ok := cond()
			mu.Unlock()
			if ok {
				return
			}
			time.Sleep(time.Millisecond)
		}
		mu.Lock()
		t.Errorf("worker timeout at %04x, pending %v, vector %02x", cpu.PC, interruptController.HasPendingInterrupt(), interruptController.GetInterruptVector())
		mu.Unlock()
		t.FailNow()
	}
	stop := run()
	wait(func() bool { return cpu.Halted && cpu.IFF1 })
	// Present all eight levels at the same instruction boundary after HALT.
	mu.Lock()
	timerServiceInstance.source.Request()
	terminalDevice.QueueLine("Hello")
	panelInputs.LED.Request()
	panelInputs.Switch.Request()
	panelInputs.Button.Request()
	// A keypad request must carry a real pending key to be acknowledged.
	panel, err := devices.OpenCPU1(&portBus{}, func() devices.PanelPins { return devices.PanelPins{} }, func(time.Duration) {})
	if err != nil {
		mu.Unlock()
		stop()
		t.Fatal(err)
	}
	pollStop := panel.Start(panelInputs, func(err error) { t.Error(err) })
	for until := time.Now().Add(time.Second); !panelInputs.Keypad.IsPending() && time.Now().Before(until); {
		time.Sleep(time.Millisecond)
	}
	pollStop()
	panel.Close()
	panelInputs.ExternalA.Request()
	panelInputs.ExternalB.Request()
	mu.Unlock()
	wait(func() bool {
		return cpu.Halted && !interruptController.HasPendingInterrupt() && bytes.HasSuffix(out.Bytes(), []byte("Hello\n$ "))
	})
	// The first timer selected TASK1. Input must already have echoed before the next tick.
	timerServiceInstance.source.Request()
	wait(func() bool {
		return cpu.Halted && !interruptController.HasPendingInterrupt() && bytes.HasSuffix(out.Bytes(), []byte("Hello\n$ "))
	})
	mu.Lock()
	got := out.String()
	out.Reset()
	mu.Unlock()
	checkMonitorLCD(t)
	if got != "$ \nStatus LEDs have changed.\n$ \nDetected a switch state change.\n$ \nDetected a button state change.\n$ \nExternal interrupt A received.\n$ \nExternal interrupt B received.\n$ Hello\n$ " {
		stop()
		t.Fatalf("interrupt output %q", got)
	}
	for i := 1; i <= 20; i++ {
		panelInputs.Button.Request()
		wait(func() bool {
			return cpu.Halted && !interruptController.HasPendingInterrupt() && bytes.Count(out.Bytes(), []byte("Detected a button state change.")) == i
		})
	}
	stop()
	cpu.Reset()
	mem.Load(0, []byte{0xf3, 0x76})
	timerServiceInstance.source.Request()
	stop = run()
	wait(func() bool { return cpu.Halted })
	mu.Lock()
	cycles := cpu.Cycles
	mu.Unlock()
	time.Sleep(10 * time.Millisecond)
	stop()
	if cycles != cpu.Cycles || !interruptController.HasPendingInterrupt() {
		t.Fatal("masked HALT advanced")
	}
	cpu.Reset()
	mem.Load(0, []byte{0xc3, 0, 0})
	stop = run()
	wait(func() bool { return interruptController.Rate.MHz() > 0 })
	stop()
	if interruptController.Rate.MHz() != 0 || !dirty.Load() {
		t.Fatal("pause")
	}
	cycles = cpu.Cycles
	cpu.Step()
	if cpu.Cycles <= cycles {
		t.Fatal("step")
	}
}
