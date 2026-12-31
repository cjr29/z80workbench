package uifunctions

import (
	"strings"
	"testing"

	"github.com/rivo/tview"
)

func TestWriteTerminalOutputPreservesTextAndTranslatesCRLF(t *testing.T) {
	status := tview.NewTextView()
	output := &TerminalOutputWriter{status: status}

	for _, character := range []byte("hello\r\nworld") {
		output.WriteCharacter(character)
	}

	output.Flush()
	if got, want := status.GetText(true), "hello\nworld"; got != want {
		t.Fatalf("status text = %q, want %q", got, want)
	}
}

func TestWriteInputLineEchoesAfterPartialTerminalOutput(t *testing.T) {
	status := tview.NewTextView()
	output := &TerminalOutputWriter{status: status}
	output.WriteCharacter('O')
	output.WriteCharacter('K')

	output.WriteInputLine("next")

	output.Flush()
	if got, want := status.GetText(true), "OK\n> next\n"; got != want {
		t.Fatalf("terminal text = %q, want %q", got, want)
	}
	if !output.TakeScrollRequest() {
		t.Fatal("echoing terminal input should request scrolling")
	}
}

func TestLargeBurst(t *testing.T) {
	v := tview.NewTextView()
	w := NewTerminalOutputWriter(v)
	for i := 0; i < 16387; i++ {
		w.WriteCharacter('X')
	}
	if !w.TakeScrollRequest() || w.TakeScrollRequest() || v.GetText(true) != strings.Repeat("X", 16387) {
		t.Fatal("incomplete burst or repeated scroll")
	}
}

func TestTerminalEraseAcrossFlush(t *testing.T) {
	v := tview.NewTextView()
	w := NewTerminalOutputWriter(v)
	for _, c := range []byte("$ ax\b \bb") {
		w.WriteCharacter(c)
		w.Flush()
	}
	if v.GetText(false) != "$ ab" {
		t.Fatal(v.GetText(false))
	}
}
