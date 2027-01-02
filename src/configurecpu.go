package main

import (
	"log"
	"sync"
	"time"

	"github.com/ha1tch/zen80/memory"
	"github.com/ha1tch/zen80/z80"

	"github.com/cjr29/z80workbench/internal/rtc"
	"github.com/cjr29/z80workbench/src/devices"
)

// Registration order is guest interrupt priority, from timer to external B.
// Port A drives LEDs. Only an independent INTA assertion requests vector 04.
const (
	interruptVectorTable uint16 = 0x0100
	timerVector          uint8  = 0x00
	defaultTimerInterval uint8  = 50
	terminalVector       uint8  = 0x02
	ledBlockVector       uint8  = 0x04
	switchBlockVector    uint8  = 0x06
	timerPort            uint16 = 0x00
	terminalInPort       uint16 = 0x01
	terminalOutPort      uint16 = 0x01
	ledBlockInPort       uint16 = 0x02
	ledBlockOutPort      uint16 = 0x02
	switchBlockInPort    uint16 = 0x03

	pushButtonPort  uint16 = 0x04
	lcdPort         uint16 = 0x05
	hexKeypadInPort uint16 = 0x06
	extI2CIntAPort  uint16 = 0x07
	extI2CIntBPort  uint16 = 0x08
	statusLEDsPort  uint16 = ledBlockInPort
)

type ledStateReader interface {
	GetState() (uint8, error)
}

type ledBlockIO interface {
	ledStateReader
	WriteState(byte) error
}

type switchStateReader interface {
	Read() (uint8, error)
}

type timerService struct {
	mu       sync.RWMutex
	interval uint8
	updates  chan uint8
	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
	source   *devices.InterruptSource
}

func newTimerService(source *devices.InterruptSource, interval uint8) *timerService {
	timer := &timerService{
		interval: interval,
		updates:  make(chan uint8, 1),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
		source:   source,
	}
	go timer.run()
	return timer
}

func (t *timerService) Interval() uint8 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.interval
}

func (t *timerService) SetInterval(interval uint8) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.interval = interval
	select {
	case t.updates <- interval:
	default:
		select {
		case <-t.updates:
		default:
		}
		t.updates <- interval
	}
}

func (t *timerService) Stop() {
	t.stopOnce.Do(func() {
		close(t.stop)
		<-t.done
	})
}

func (t *timerService) run() {
	defer close(t.done)
	interval := t.Interval()
	timer := time.NewTimer(timerDuration(interval))
	defer timer.Stop()
	timerC := timer.C
	if interval == 0 {
		timer.Stop()
		timerC = nil
	}

	for {
		select {
		case <-timerC:
			// Serialize expiry with OUT 00, including disable during startup.
			t.mu.RLock()
			interval := t.interval
			if interval == 0 {
				timerC = nil
			} else {
				t.source.Request()
				timer.Reset(timerDuration(interval))
			}
			t.mu.RUnlock()
		case interval := <-t.updates:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			if interval == 0 {
				timerC = nil
			} else {
				timer.Reset(timerDuration(interval))
				timerC = timer.C
			}
		case <-t.stop:
			return
		}
	}
}

func timerDuration(interval uint8) time.Duration {
	return time.Duration(interval) * 10 * time.Millisecond
}

var (
	cpu                  *z80.Z80
	mem                  *memory.RAM
	interruptController  *devices.InterruptController
	terminalDevice       *devices.TerminalDevice
	panelInputs          *devices.PanelInputs
	timerServiceInstance *timerService
)

func configureCPU() error {
	if timerServiceInstance != nil {
		timerServiceInstance.Stop()
	}

	// Create memory and I/O
	mem = memory.NewRAM()
	interruptController = devices.NewInterruptController()
	terminalDevice = devices.NewTerminalDevice()
	panelInputs = &devices.PanelInputs{}
	clock := &rtc.Device{Clock: rtc.Host{}}
	for _, port := range []uint16{rtc.Control, rtc.Data} {
		interruptController.RegisterReadHandler(port, clock.In)
		interruptController.RegisterWriteHandler(port, clock.Out)
	}
	interruptController.RegisterWriteHandler(9, terminalDevice.Control)
	interruptController.RegisterWriteHandler(lcdPort, panelInputs.LCD.Out)
	cpu = z80.New(mem, interruptController)
	// Mode 2 uses I as the high byte of the vector-table address.
	cpu.IM = 2
	cpu.I = uint8(interruptVectorTable >> 8)
	// Register devices that can generate Mode 2 interrupts with the interrupt controller.
	timerSource, err := interruptController.RegisterInterruptSource("timer", timerVector)
	if err != nil {
		return err
	}
	timerServiceInstance = newTimerService(timerSource, defaultTimerInterval)
	registerTimerIO(interruptController, timerServiceInstance, timerSource)
	if _, err := interruptController.RegisterDevice("terminal", terminalVector, terminalInPort, terminalOutPort, terminalDevice); err != nil {
		return err
	}
	panelInputs.LED, err = interruptController.RegisterInterruptSource("led-block", ledBlockVector)
	if err != nil {
		return err
	}
	panelInputs.Switch, err = interruptController.RegisterInterruptSource("switch-block", switchBlockVector)
	if err != nil {
		return err
	}
	if leds != nil {
		leds.SetInterruptSource(panelInputs.LED)
		registerLEDBlockIO(interruptController, leds)
	}
	if switches != nil {
		registerSwitchBlockIO(interruptController, switches, panelInputs.Switch)
	}
	for _, input := range []struct {
		name   string
		port   uint16
		vector byte
		source **devices.InterruptSource
		read   func(uint16) byte
	}{
		{"button", pushButtonPort, 0x08, &panelInputs.Button, panelInputs.ReadButton},
		{"keypad", hexKeypadInPort, 0x0a, &panelInputs.Keypad, panelInputs.ReadKey},
		{"external-a", extI2CIntAPort, 0x0c, &panelInputs.ExternalA, panelInputs.ReadExternalA},
		{"external-b", extI2CIntBPort, 0x0e, &panelInputs.ExternalB, panelInputs.ReadExternalB},
	} {
		*input.source, err = interruptController.RegisterInterruptSource(input.name, input.vector)
		if err != nil {
			return err
		}
		interruptController.RegisterReadHandler(input.port, input.read)
	}
	return nil
}

func registerTimerIO(controller *devices.InterruptController, timer *timerService, source *devices.InterruptSource) {
	controller.RegisterReadHandler(timerPort, func(uint16) uint8 {
		source.Clear()
		return timer.Interval()
	})
	controller.RegisterWriteHandler(timerPort, func(_ uint16, value uint8) {
		timer.SetInterval(value)
	})
}

func registerLEDBlockIO(controller *devices.InterruptController, ledBlock ledBlockIO) {
	registerStatusLEDReadHandler(controller, ledBlock)
	controller.RegisterWriteHandler(ledBlockOutPort, func(_ uint16, value uint8) {
		if err := ledBlock.WriteState(value); err != nil {
			log.Printf("Failed to write LED block to port %#02x: %v", ledBlockOutPort, err)
		}
	})
}

func registerStatusLEDReadHandler(controller *devices.InterruptController, ledBlock ledStateReader) {
	controller.RegisterReadHandler(statusLEDsPort, func(uint16) uint8 {
		read := ledBlock.GetState
		if block, ok := ledBlock.(*devices.LEDBlock); ok {
			read = block.ReadAndClear
		}
		state, err := read()
		if err != nil {
			log.Printf("Failed to read status LEDs from port %#02x: %v", statusLEDsPort, err)
		}
		return state
	})
}

func registerSwitchBlockIO(controller *devices.InterruptController, switchBlock switchStateReader, source *devices.InterruptSource) {
	controller.RegisterReadHandler(switchBlockInPort, func(uint16) uint8 {
		// Serialize snapshot and acknowledgement with CPU1 event publication.
		if block, ok := switchBlock.(*devices.SwitchBlock); ok {
			state, err := block.ReadAndClear(source)
			if err != nil {
				log.Printf("read switches: %v", err)
			}
			return state
		}
		state, err := switchBlock.Read()
		if err != nil {
			log.Printf("Failed to read switches from port %#02x: %v", switchBlockInPort, err)
		} else if source != nil {
			source.Clear()
		}
		return state
	})
}
