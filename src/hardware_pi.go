//go:build raspberrypi && linux && (arm || arm64)

package main

import (
	"fmt"
	"time"

	"github.com/cjr29/z80workbench/src/devices"
	"periph.io/x/conn/v3/gpio"
	"periph.io/x/conn/v3/gpio/gpioreg"
	"periph.io/x/conn/v3/i2c/i2creg"
	"periph.io/x/host/v3"
)

/*
	Use of Pi GPIO pins:
	- GPIO17: Status LEDs (bank of 8), Z80 port 2, IV 0x04
	- GPIO27: Switches (bank of 8), Z80 port 3, IV 0x06
	- GPIO25: Pushbutton, Z80 port 4, IV 0x08
	- GPIO24: External i2c connector Interrupt A, Z80 port 7, IV 0x0C
	- GPIO23: External i2c connector Interrupt B, Z80 port 8, IV 0x0E
*/

func openCPU1() (*devices.CPU1, error) {
	if _, err := host.Init(); err != nil {
		return nil, err
	}
	var pins [5]gpio.PinIO
	for i, name := range []string{"GPIO17", "GPIO27", "GPIO25", "GPIO24", "GPIO23"} {
		pin := gpioreg.ByName(name)
		if pin == nil {
			return nil, fmt.Errorf("%s unavailable", name)
		}
		if err := pin.In(gpio.PullUp, gpio.NoEdge); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		pins[i] = pin
	}
	bus, err := i2creg.Open("/dev/i2c-1")
	if err != nil {
		return nil, err
	}
	return devices.OpenCPU1(bus, func() devices.PanelPins {
		return devices.PanelPins{
			INTA: pins[0].Read() == gpio.Low, INTB: pins[1].Read() == gpio.Low,
			Button: pins[2].Read() == gpio.Low, ExternalA: pins[3].Read() == gpio.Low, ExternalB: pins[4].Read() == gpio.Low,
		}
	}, time.Sleep)
}
