package uifunctions

import (
	"strings"
	"testing"
)

func TestLEDStatusLightsCanSetAndClearBits(t *testing.T) {
	lights := NewLEDStatusLights()
	if got := strings.Count(lights.GetText(true), "●"); got != LEDCount {
		t.Fatalf("initial light count = %d, want %d", got, LEDCount)
	}

	if err := lights.SetStatusLED(0, true); err != nil {
		t.Fatal(err)
	}
	if err := lights.SetStatusLED(7, true); err != nil {
		t.Fatal(err)
	}
	if got, want := lights.GetState(), uint8(0x81); got != want {
		t.Fatalf("state after setting end lights = %#02x, want %#02x", got, want)
	}

	if err := lights.SetStatusLED(0, false); err != nil {
		t.Fatal(err)
	}
	if got, want := lights.GetState(), uint8(0x80); got != want {
		t.Fatalf("state after clearing first light = %#02x, want %#02x", got, want)
	}

	lights.ClearStatus()
	if got := lights.GetState(); got != 0 {
		t.Fatalf("state after ClearStatus() = %#02x, want 00", got)
	}
}

func TestLEDStatusLightsRenderBitZeroOnRight(t *testing.T) {
	lights := NewLEDStatusLights()
	if err := lights.SetStatusLED(0, true); err != nil {
		t.Fatal(err)
	}

	rendered := lights.GetText(false)
	if !strings.HasPrefix(rendered, "7:[red]●[-]") {
		t.Errorf("leftmost indicator is wrong: %q", rendered)
	}
	if !strings.HasSuffix(rendered, "0:[green]●[-]") {
		t.Errorf("rightmost indicator is wrong: %q", rendered)
	}
}

func TestLEDStatusLightsRenderOnGreenAndOffRed(t *testing.T) {
	lights := NewLEDStatusLights()
	if err := lights.SetStatusLED(3, true); err != nil {
		t.Fatal(err)
	}
	if rendered := lights.GetText(false); !strings.Contains(rendered, "3:[green]●[-]") {
		t.Fatalf("on indicator is not green: %q", rendered)
	}

	if err := lights.SetStatusLED(3, false); err != nil {
		t.Fatal(err)
	}
	if rendered := lights.GetText(false); !strings.Contains(rendered, "3:[red]●[-]") {
		t.Fatalf("off indicator is not red: %q", rendered)
	}
}

func TestLEDStatusLightsCanSetAndClearAll(t *testing.T) {
	lights := NewLEDStatusLights()
	lights.SetStatus()
	if got, want := lights.GetState(), uint8(0xff); got != want {
		t.Fatalf("state after SetStatus() = %#02x, want %#02x", got, want)
	}

	lights.ClearStatus()
	if got := lights.GetState(); got != 0 {
		t.Fatalf("state after ClearStatus() = %#02x, want 00", got)
	}
}

func TestLEDStatusLightsRejectsInvalidIndex(t *testing.T) {
	lights := NewLEDStatusLights()
	for _, index := range []int{-1, LEDCount} {
		if err := lights.SetStatusLED(index, true); err == nil {
			t.Errorf("SetStatusLED(%d, true) returned nil error", index)
		}
	}
	if got := lights.GetState(); got != 0 {
		t.Fatalf("state after invalid LED indexes = %#02x, want 00", got)
	}
}
