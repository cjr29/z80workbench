//go:build !raspberrypi || !linux || (!arm && !arm64)

package main

import (
	"errors"

	"github.com/cjr29/z80workbench/src/devices"
)

func openCPU1() (*devices.CPU1, error) {
	return nil, errors.New("requires Linux ARM or ARM64 built with -tags raspberrypi")
}
