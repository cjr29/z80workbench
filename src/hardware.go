package main

import (
	"fmt"

	"github.com/cjr29/z80workbench/src/devices"
)

func selectDevices(mode string) (*devices.CPU1, error) {
	switch mode {
	case "virtual":
		leds, switches = devices.NewVirtualDevices()
		return nil, nil
	case "cpu1":
		panel, err := openCPU1()
		if err != nil {
			return nil, fmt.Errorf("cpu1: %w", err)
		}
		leds, switches = panel.Blocks()
		return panel, nil
	default:
		return nil, fmt.Errorf("unknown hardware %q", mode)
	}
}
