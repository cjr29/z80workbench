package uifunctions

/*
	buttonfunctions.go contains the functions that are called when the user presses
	the buttons in the terminal-based user interface.
	These functions handle stepping through instructions, running the CPU, resetting
	the CPU, and updating the display of memory, stack, and registers.
*/

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rivo/tview"

	"github.com/ha1tch/zen80/memory"
	"github.com/ha1tch/zen80/z80"

	"github.com/cjr29/z80workbench/src/devices"
)

const (
	stepButtonIndex  = 0
	pauseButtonIndex = 2
	exitButtonIndex  = 4
)

func StepCPU(cpu *z80.Z80, controller *devices.InterruptController, output *TerminalOutputWriter,
	app *tview.Application,
	status *tview.TextView,
	processorMemory *tview.TextView, mem *memory.RAM,
	stack *tview.TextView,
	registers *tview.TextView, displayAddress, stackStartAddress uint16,
	pcAddressInput *tview.InputField) {

	updateInterruptLine(cpu, controller)
	cycles := cpu.Step()
	updateInterruptLine(cpu, controller)
	if output.TakeScrollRequest() {
		status.ScrollToEnd()
	}
	UpdatePCAddressInput(pcAddressInput, cpu.PC)
	processorMemory.Clear()
	registers.Clear()
	AppendStatus(status, fmt.Sprintf("Single Step, cycles: %d", cycles))
	RefreshMemoryDump(processorMemory, mem)
	RefreshStackDump(stack, mem, cpu, stackStartAddress)
	RegisterDump(registers, cpu)
}

// RunCPU owns the CPU between UI snapshots. A stop never depends on
// the event loop servicing a queued draw.
func RunCPU(cpu *z80.Z80, c *devices.InterruptController, mu *sync.Mutex, dirty *atomic.Bool, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	defer c.Rate.Idle()
	start, base := time.Now(), cpu.Cycles
	for {
		select {
		case <-stop:
			return
		default:
		}
		mu.Lock()
		for i := 0; i < 256; i++ {
			cpu.INT = c.HasPendingInterrupt()
			if cpu.Halted && !cpu.NMI && (!cpu.INT || !cpu.IFF1) {
				break
			}
			cpu.Step()
		}
		halted, enabled, cycles := cpu.Halted, cpu.IFF1, cpu.Cycles
		if halted {
			c.Rate.Idle()
		}
		dirty.Store(true)
		mu.Unlock()
		if halted {
			var wake <-chan struct{}
			if enabled {
				wake = c.Wake()
			}
			if !enabled || !c.HasPendingInterrupt() {
				select {
				case <-stop:
					return
				case <-wake:
				}
			}
			start, base = time.Now(), cycles
		} else if elapsed := time.Since(start); elapsed >= 250*time.Millisecond {
			c.Rate.Update(base, cycles, elapsed)
			start, base = time.Now(), cycles
		}
	}
}

func updateInterruptLine(cpu *z80.Z80, controller *devices.InterruptController) {
	cpu.INT = controller.HasPendingInterrupt()
}

type TerminalOutputWriter struct {
	status                    *tview.TextView
	mu                        sync.Mutex
	previousWasCarriageReturn bool
	scrollPending             atomic.Bool
	pending                   []byte
}

func NewTerminalOutputWriter(status *tview.TextView) *TerminalOutputWriter {
	return &TerminalOutputWriter{status: status}
}

func (w *TerminalOutputWriter) WriteCharacter(character uint8) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if character == 8 {
		w.flushLocked()
		text := w.status.GetText(false)
		if len(text) > 0 && text[len(text)-1] != '\n' {
			w.status.SetText(text[:len(text)-1])
		}
		w.previousWasCarriageReturn = false
		w.scrollPending.Store(true)
		return
	}
	if character == '\n' && w.previousWasCarriageReturn {
		w.previousWasCarriageReturn = false
		return
	}
	w.previousWasCarriageReturn = character == '\r'

	if character == '\r' {
		character = '\n'
	}
	w.pending = append(w.pending, character)
	if len(w.pending) >= 4096 {
		w.flushLocked()
	}
	w.scrollPending.Store(true)
}

func (w *TerminalOutputWriter) flushLocked() {
	if len(w.pending) > 0 {
		_, _ = w.status.Write(w.pending)
		w.pending = w.pending[:0]
	}
}
func (w *TerminalOutputWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushLocked()
}
func (w *TerminalOutputWriter) WriteInputLine(line string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.flushLocked()
	text := w.status.GetText(true)
	if len(text) > 0 && text[len(text)-1] != '\n' {
		_, _ = w.status.Write([]byte{'\n'})
	}
	_, _ = fmt.Fprintf(w.status, "> %s\n", line)
	w.previousWasCarriageReturn = false
	w.status.ScrollToEnd()
	w.scrollPending.Store(true)
}

func (w *TerminalOutputWriter) TakeScrollRequest() bool {
	if !w.scrollPending.Swap(false) {
		return false
	}
	w.Flush()
	return true
}

func ResetCPU(cpu *z80.Z80, app *tview.Application, status *tview.TextView,
	processorMemory *tview.TextView, mem *memory.RAM, stack *tview.TextView,
	registers *tview.TextView, displayAddress, stackStartAddress uint16,
	pcAddressInput *tview.InputField) {
	mem.Clear()
	cpu.Reset()
	cpu.A, cpu.F = 0, 0
	cpu.B, cpu.C = 0, 0
	cpu.D, cpu.E = 0, 0
	cpu.H, cpu.L = 0, 0
	cpu.A_, cpu.F_ = 0, 0
	cpu.B_, cpu.C_ = 0, 0
	cpu.D_, cpu.E_ = 0, 0
	cpu.H_, cpu.L_ = 0, 0
	cpu.IXH, cpu.IXL = 0, 0
	cpu.IYH, cpu.IYL = 0, 0
	cpu.WZ = 0
	cpu.SP = stackStartAddress
	cpu.PC = 0
	UpdatePCAddressInput(pcAddressInput, cpu.PC)
	cpu.NMI = false
	cpu.INT = false
	registers.Clear()
	processorMemory.Clear()
	RefreshMemoryDump(processorMemory, mem)
	RefreshStackDump(stack, mem, cpu, stackStartAddress)
	stack.ScrollToBeginning()
	RegisterDump(registers, cpu)
	AppendStatus(status, "CPU reset; memory cleared.")
}

func AppendStatus(status *tview.TextView, message string) {
	fmt.Fprintln(status, message)
	status.ScrollToEnd()
}

func RefreshMemoryDump(view *tview.TextView, mem *memory.RAM) {
	scrollRow, scrollColumn := view.GetScrollOffset()
	view.Clear()
	memorydump(view, mem, 0, 1<<16)
	view.ScrollTo(scrollRow, scrollColumn)
}

func RefreshStackDump(view *tview.TextView, mem *memory.RAM, cpu *z80.Z80, stackStartAddress uint16) {
	scrollRow, scrollColumn := view.GetScrollOffset()
	view.Clear()
	rowCount := 0
	if stackStartAddress > cpu.SP {
		rowCount = (int(stackStartAddress) - int(cpu.SP)) / 2
	}
	dumpstack(view, mem, cpu.SP, stackStartAddress, rowCount)
	view.ScrollTo(scrollRow, scrollColumn)
}

func IsHexAddressInput(text string) bool {
	if len(text) > 4 {
		return false
	}
	for _, char := range text {
		if !(char >= '0' && char <= '9' ||
			char >= 'a' && char <= 'f' ||
			char >= 'A' && char <= 'F') {
			return false
		}
	}
	return true
}

func SetRunControlsEnabled(buttons *tview.Form, enabled bool) {
	for i := 0; i < buttons.GetButtonCount(); i++ {
		switch i {
		case pauseButtonIndex:
			buttons.GetButton(i).SetDisabled(enabled)
		case exitButtonIndex:
			buttons.GetButton(i).SetDisabled(false)
		default:
			buttons.GetButton(i).SetDisabled(!enabled)
		}
	}

}

func UpdatePCAddressInput(input *tview.InputField, pc uint16) {
	input.SetLabel(fmt.Sprintf("PC %04X: ", pc))
	input.SetPlaceholder(fmt.Sprintf("%04X", pc))
}

func LoadProgramFromFile(path string) ([]uint8, error) {
	program, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read program %q: %w", path, err)
	}
	if len(program) > 1<<16 {
		return nil, fmt.Errorf("program %q is %d bytes; maximum size is 65536 bytes", path, len(program))
	}
	return program, nil
}
