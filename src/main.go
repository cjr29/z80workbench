package main

/*
	main.go is the main entry point for the zen80 Z80 emulator.
	It sets up the Z80 CPU, memory, and I/O, and creates a terminal-based user
	interface using the tview library. The user can load a Z80 binary program,
	view and modify memory and registers, step through instructions,
	run the program, pause execution, reset the CPU, and exit the emulator.
*/

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/cjr29/z80workbench/src/devices"
	"github.com/cjr29/z80workbench/src/uifunctions"
)

const (
	// UI stuff
	gray             = tcell.ColorGray
	pauseButtonIndex = 2
)

// Simulator variables
var leds *devices.LEDBlock
var switches *devices.SwitchBlock
var statusLights *uifunctions.LEDStatusLights

// CPU variables
var buttons *tview.Form
var running atomic.Bool
var pcAddressInput *tview.InputField

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() (result error) {
	hardware := flag.String("hardware", "virtual", "virtual or cpu1 (Linux Raspberry Pi build)")
	programPath := flag.String("program", "", "path to a raw Z80 binary to run")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flag.Args())
	}

	configureLogging()

	if Logging {
		logger.Info("Starting z80g")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	panel, err := selectDevices(*hardware)
	if err != nil {
		return err
	}
	if panel != nil {
		defer func() { result = errors.Join(result, panel.Close()) }()
	}
	initialLEDState, err := leds.GetState()
	if err != nil {
		return err
	}
	if err := configureCPU(); err != nil {
		return err
	}
	defer timerServiceInstance.Stop()

	// Load a default program for demo purposes. This program adds 5 and 3 and halts.
	program := []uint8{
		0x3E, 0x05, // LD A, 5
		0x06, 0x03, // LD B, 3
		0x80, // ADD A, B
		0x76, // HALT
	}

	// Load program from file if specified as option. If not, use the default program above.
	startupStatus := ""
	if *programPath != "" {
		var err error
		program, err = uifunctions.LoadProgramFromFile(*programPath)
		if err != nil {
			return err
		}
		startupStatus = fmt.Sprintf("Loaded program %q (%d bytes)", *programPath, len(program))
	}
	startAddress := uint16(0)
	displayAddress := startAddress
	stackStartAddress := uint16(0xFFFF)
	mem.Load(startAddress, program)

	/****************************************************************/
	/********************      Set up GUI    ************************/
	/****************************************************************/

	app := tview.NewApplication().SetTitle("Z80Workbench - Z80 Simulator")

	processorMemory := tview.NewTextView().
		SetTextAlign(tview.AlignLeft).
		SetDynamicColors(true).
		SetWrap(false).
		SetScrollable(true)
	processorMemory.SetBorder(true).SetTitle("Memory")
	processorMemory.SetBackgroundColor(gray)

	registers := tview.NewTextView().
		SetTextAlign(tview.AlignLeft).
		SetDynamicColors(true).
		SetScrollable(false)
	registers.SetBorder(true).SetTitle("Registers")
	registers.SetBackgroundColor(gray)

	stack := tview.NewTextView().
		SetTextAlign(tview.AlignLeft).
		SetDynamicColors(true).
		SetWrap(false).
		SetScrollable(true)
	stack.SetBorder(true).SetTitle("Stack")
	stack.SetBackgroundColor(gray)

	status := tview.NewTextView().
		SetTextAlign(tview.AlignLeft).
		SetScrollable(true)
	status.SetBackgroundColor(gray)
	terminalOutput := uifunctions.NewTerminalOutputWriter(status)
	terminalDevice.SetOutputHandler(terminalOutput.WriteCharacter)
	if startupStatus != "" {
		uifunctions.AppendStatus(status, startupStatus)
	}

	terminalInput := tview.NewInputField().
		SetLabel("> ")
	terminalInput.SetLabelStyle(
		terminalInput.GetLabelStyle().Background(gray),
	)
	terminalInput.SetLabelColor(tcell.ColorYellow)
	terminalInput.SetBackgroundColor(gray)
	terminalInput.SetFieldBackgroundColor(gray)
	terminalInput.SetFieldTextColor(tcell.ColorWhite)
	terminalPane := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(status, 0, 1, false).
		AddItem(terminalInput, 1, 0, true)
	mode := "Virtual: simulated I/O"
	if panel != nil {
		mode = "Physical: CPU1, Raspberry Pi 2W"
	}
	terminalPane.SetBorder(true).SetTitle("Terminal | " + mode)
	terminalPane.SetBackgroundColor(gray)
	var cpuMu sync.Mutex
	var dirty atomic.Bool
	var cancelRun, runDone chan struct{}
	refresh := func() {
		cpuMu.Lock()
		defer cpuMu.Unlock()
		dirty.Store(false)
		processorMemory.Clear()
		registers.Clear()
		stack.Clear()
		uifunctions.RegisterDump(registers, cpu)
		uifunctions.UpdatePCAddressInput(pcAddressInput, cpu.PC)
		uifunctions.RefreshMemoryDump(processorMemory, mem)
		uifunctions.RefreshStackDump(stack, mem, cpu, stackStartAddress)
	}
	startRun := func() {
		if !running.CompareAndSwap(false, true) {
			uifunctions.AppendStatus(status, "CPU is already running.")
			return
		}
		uifunctions.AppendStatus(status, fmt.Sprintf("Running from address %04X.", cpu.PC))
		uifunctions.SetRunControlsEnabled(buttons, false)
		app.SetFocus(buttons.GetButton(pauseButtonIndex))
		cancelRun, runDone = make(chan struct{}), make(chan struct{})
		go uifunctions.RunCPU(cpu, interruptController, &cpuMu, &dirty, cancelRun, runDone)
	}
	stopRun := func() {
		if running.Swap(false) {
			close(cancelRun)
			<-runDone
		}
		terminalOutput.Flush()
	}
	defer stopRun()
	pauseRun := func() {
		if !running.Load() {
			uifunctions.AppendStatus(status, "CPU is not running.")
			return
		}
		stopRun()
		refresh()
		uifunctions.AppendStatus(status, fmt.Sprintf("Paused at PC %04X.", cpu.PC))
		uifunctions.SetRunControlsEnabled(buttons, true)
		app.SetFocus(buttons.GetButton(0))
	}
	// Reserve !! for the host. Hold a possible initial ! in the field
	// until the second key disambiguates a command from guest text.
	terminalInput.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		if !terminalDevice.CharacterMode() {
			return e
		}
		text := terminalInput.GetText()
		if strings.HasPrefix(text, "!!") {
			return e
		}
		if text == "!" {
			if e.Key() == tcell.KeyRune && e.Rune() == '!' || e.Key() == tcell.KeyBackspace || e.Key() == tcell.KeyBackspace2 {
				return e
			}
			terminalInput.SetText("")
			terminalDevice.Key('!')
		} else if text != "" {
			return e
		}
		switch e.Key() {
		case tcell.KeyRune:
			if e.Rune() == '!' && text == "" {
				return e
			}
			if e.Rune() >= 32 && e.Rune() < 127 {
				terminalDevice.Key(byte(e.Rune()))
			}
		case tcell.KeyEnter:
			terminalDevice.Key('\n')
		case tcell.KeyBackspace, tcell.KeyBackspace2, tcell.KeyDelete:
			terminalDevice.Key(8)
		default:
			return e
		}
		return nil
	})
	terminalInput.SetDoneFunc(func(key tcell.Key) {
		if key != tcell.KeyEnter {
			return
		}
		inputLine := terminalInput.GetText()
		if !terminalDevice.CharacterMode() || strings.HasPrefix(inputLine, "!!") {
			terminalOutput.WriteInputLine(inputLine)
		}
		terminalInput.SetText("")
		// Check for special commands
		command := strings.TrimSpace(inputLine)
		switch command {
		case "!!lcd":
			panelInputs.LCD.Stats()
			uifunctions.AppendStatus(status, "LCD statistics restored.")
		case "!!lcdshow":
			rows, guest, _ := panelInputs.LCD.Snapshot()
			if guest {
				uifunctions.AppendStatus(status, "|"+strings.Join(rows[:], "|\n|")+"|")
			} else {
				uifunctions.AppendStatus(status, fmt.Sprintf("LCD statistics | Z80 %.2f MHz", interruptController.Rate.MHz()))
			}
		case "!!panel":
			if panel == nil {
				uifunctions.AppendStatus(status, "Virtual devices. CPU1 needs a tagged Pi build and option -hardware cpu1.")
				return
			}
			info, err := panel.LEDStatus()
			if err != nil {
				info = err.Error()
			}
			uifunctions.AppendStatus(status, info)
		case "!!reset":
			if running.Load() {
				pauseRun()
			}
			terminalDevice.Reset()
			terminalInput.SetText("")
			uifunctions.ResetCPU(cpu, app, status, processorMemory, mem, stack, registers, displayAddress, stackStartAddress, pcAddressInput)
		case "!!step":
			if running.Load() {
				pauseRun()
			}
			uifunctions.StepCPU(cpu, interruptController, terminalOutput, app, status, processorMemory, mem, stack, registers, displayAddress, stackStartAddress, pcAddressInput)
		case "!!run":
			startRun()
		case "!!pause":
			pauseRun()
		case "!!exit":
			stopRun()
			app.Stop()
		case "!!int":
			// Trigger the terminal's interrupt handler
			//cpu.INT = true
			uifunctions.AppendStatus(status, fmt.Sprintf("NOT ACTIVE: Triggering interrupt at vector %02X.", terminalVector))
		// case "#":
		// 	// Command to Z80 real-time monitor. For now, just echo the command to the status window.
		// 	uifunctions.AppendStatus(status, fmt.Sprintf("Z80 Monitor Command: %s", inputLine))
		default:
			switch {
			case command == "!!key" || strings.HasPrefix(command, "!!key "):
				if panel != nil {
					uifunctions.AppendStatus(status, "Use the physical keypad on CPU1.")
				} else if key := strings.TrimSpace(strings.TrimPrefix(command, "!!key")); len(key) != 1 {
					uifunctions.AppendStatus(status, "Use !!key with one legend.")
				} else if err := panelInputs.PressKey(key[0]); err != nil {
					uifunctions.AppendStatus(status, err.Error())
				}
			case strings.HasPrefix(command, "!!ledon"):
				ledNumber, err := parseLEDNumber(command, "!!ledon")
				if err != nil {
					uifunctions.AppendStatus(status, fmt.Sprintf("Invalid LED command: %v", err))
					break
				}
				if err := leds.On(ledNumber); err != nil {
					uifunctions.AppendStatus(status, fmt.Sprintf("Failed to turn on LED %d: %v", ledNumber, err))
					break
				}
				if err := statusLights.SetStatusLED(ledNumber, true); err != nil {
					uifunctions.AppendStatus(status, fmt.Sprintf("Failed to update LED status: %v", err))
					break
				}
				uifunctions.AppendStatus(status, fmt.Sprintf("LED %d turned on.", ledNumber))
			case strings.HasPrefix(command, "!!ledoff"):
				ledNumber, err := parseLEDNumber(command, "!!ledoff")
				if err != nil {
					uifunctions.AppendStatus(status, fmt.Sprintf("Invalid LED command: %v", err))
					break
				}
				if err := leds.Off(ledNumber); err != nil {
					uifunctions.AppendStatus(status, fmt.Sprintf("Failed to turn off LED %d: %v", ledNumber, err))
					break
				}
				if err := statusLights.SetStatusLED(ledNumber, false); err != nil {
					uifunctions.AppendStatus(status, fmt.Sprintf("Failed to update LED status: %v", err))
					break
				}
				uifunctions.AppendStatus(status, fmt.Sprintf("LED %d turned off.", ledNumber))
			case strings.HasPrefix(command, "!!setswitches "):
				v, err := strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(command, "!!setswitches ")), 16, 8)
				if err == nil {
					err = switches.SetVirtual(byte(v), panelInputs.Switch)
				}
				if err != nil {
					uifunctions.AppendStatus(status, err.Error())
				}
			case strings.HasPrefix(command, "!!switches"):
				state, err := switches.Read()
				if err != nil {
					uifunctions.AppendStatus(status, fmt.Sprintf("Failed to read switches: %v", err))
					break
				}
				uifunctions.AppendStatus(status, fmt.Sprintf("Switches state: 0x%02X", state))
			default:
				terminalDevice.QueueLine(inputLine)
			}
		}
	})

	pages := tview.NewPages()

	addressInput := tview.NewInputField().
		SetLabel(fmt.Sprintf("Load at %04X: ", startAddress)).
		SetPlaceholder(fmt.Sprintf("%04X", startAddress)).
		SetPlaceholderTextColor(tcell.ColorWhite).
		SetFieldWidth(4).
		SetAcceptanceFunc(func(textToCheck string, _ rune) bool {
			return uifunctions.IsHexAddressInput(textToCheck)
		})
	addressInput.SetBackgroundColor(gray)
	addressInput.SetChangedFunc(func(text string) {
		if len(text) != 4 {
			return
		}
		address, err := strconv.ParseUint(text, 16, 16)
		if err != nil {
			return
		}
		newAddress := uint16(address)
		if newAddress == startAddress {
			return
		}
		if running.Load() {
			addressInput.SetText("")
			return
		}

		startAddress = newAddress
		addressInput.SetLabel(fmt.Sprintf("Load at %04X: ", startAddress))
		addressInput.SetPlaceholder(fmt.Sprintf("%04X", startAddress))
		addressInput.SetText("")
		uifunctions.AppendStatus(status, fmt.Sprintf("Program load address set to %04X. Current program is unchanged.", startAddress))
	})

	// Create a form for loading a Z80 binary program from a file.
	programPathInput := tview.NewInputField().
		SetLabel("Z80 binary path: ").
		SetFieldWidth(60)
	programPathInput.SetBackgroundColor(gray)
	loadProgramForm := tview.NewForm().
		AddFormItem(programPathInput).
		AddButton("Load", func() {
			path := strings.TrimSpace(programPathInput.GetText())
			if path == "" {
				uifunctions.AppendStatus(status, "Enter the path to a Z80 binary file.")
				pages.SwitchToPage("main")
				app.SetFocus(buttons)
				return
			}

			loadedProgram, err := uifunctions.LoadProgramFromFile(path)
			if err != nil {
				uifunctions.AppendStatus(status, err.Error())
				pages.SwitchToPage("main")
				app.SetFocus(buttons)
				return
			}
			if len(loadedProgram) > (1<<16)-int(startAddress) {
				uifunctions.AppendStatus(status, fmt.Sprintf("Program does not fit in memory at address %04X.", startAddress))
				pages.SwitchToPage("main")
				app.SetFocus(buttons)
				return
			}

			if running.Load() {
				return
			}
			processorMemory.Clear()
			program = loadedProgram
			terminalDevice.Reset()
			terminalInput.SetText("")
			cpu.Reset()
			registers.Clear()
			mem.Clear()
			mem.Load(startAddress, program)
			cpu.PC = startAddress
			uifunctions.RefreshMemoryDump(processorMemory, mem)
			uifunctions.UpdatePCAddressInput(pcAddressInput, cpu.PC)
			uifunctions.RegisterDump(registers, cpu)
			uifunctions.AppendStatus(status, fmt.Sprintf("Loaded %q at address %04X (%d bytes).", path, startAddress, len(program)))
			pages.SwitchToPage("main")
			app.SetFocus(buttons)
		}).
		AddButton("Cancel", func() {
			pages.SwitchToPage("main")
			app.SetFocus(buttons)
		})
	loadProgramForm.SetBorder(true).SetTitle("Load Z80 Program")
	loadProgramForm.SetBackgroundColor(gray)
	loadProgramForm.SetCancelFunc(func() {
		pages.SwitchToPage("main")
		app.SetFocus(buttons)
	})

	displayAddressInput := tview.NewInputField().
		SetLabel(fmt.Sprintf("Display at %04X: ", displayAddress)).
		SetPlaceholder(fmt.Sprintf("%04X", displayAddress)).
		SetPlaceholderTextColor(tcell.ColorWhite).
		SetFieldWidth(4).
		SetAcceptanceFunc(func(textToCheck string, _ rune) bool {
			return uifunctions.IsHexAddressInput(textToCheck)
		})
	displayAddressInput.SetBackgroundColor(gray)
	var scrollMemoryToRow func(row int)
	displayAddressInput.SetChangedFunc(func(text string) {
		if len(text) != 4 {
			return
		}
		address, err := strconv.ParseUint(text, 16, 16)
		if err != nil {
			return
		}
		newAddress := uint16(address)
		if newAddress == displayAddress {
			displayAddressInput.SetText("")
			return
		}

		displayAddress = newAddress
		displayAddressInput.SetLabel(fmt.Sprintf("Display at %04X: ", displayAddress))
		displayAddressInput.SetPlaceholder(fmt.Sprintf("%04X", displayAddress))
		displayAddressInput.SetText("")
		cpuMu.Lock()
		uifunctions.RefreshMemoryDump(processorMemory, mem)
		cpuMu.Unlock()
		scrollMemoryToRow(int(displayAddress) / 16)
		uifunctions.AppendStatus(status, fmt.Sprintf("Displaying memory from address %04X.", displayAddress))
	})

	scrollMemoryToRow = func(row int) {
		const memoryRows = 1 << 12
		_, _, _, height := processorMemory.GetInnerRect()
		if height < 1 {
			height = 1
		}
		maxRow := memoryRows - height
		if maxRow < 0 {
			maxRow = 0
		}
		if row < 0 {
			row = 0
		} else if row > maxRow {
			row = maxRow
		}

		_, column := processorMemory.GetScrollOffset()
		processorMemory.ScrollTo(row, column)
		displayAddress = uint16(row * 16)
		displayAddressInput.SetLabel(fmt.Sprintf("Display at %04X: ", displayAddress))
		displayAddressInput.SetPlaceholder(fmt.Sprintf("%04X", displayAddress))
		displayAddressInput.SetText("")
	}

	processorMemory.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		row, _ := processorMemory.GetScrollOffset()
		_, _, _, height := processorMemory.GetInnerRect()
		pageSize := height
		if pageSize < 1 {
			pageSize = 1
		}
		switch event.Key() {
		case tcell.KeyUp:
			row--
		case tcell.KeyDown:
			row++
		case tcell.KeyPgUp, tcell.KeyCtrlB:
			row -= pageSize
		case tcell.KeyPgDn, tcell.KeyCtrlF:
			row += pageSize
		case tcell.KeyHome:
			row = 0
		case tcell.KeyEnd:
			row = (1 << 12) - height
		case tcell.KeyRune:
			switch event.Rune() {
			case 'k':
				row--
			case 'j':
				row++
			case 'g':
				row = 0
			case 'G':
				row = (1 << 12) - height
			default:
				return event
			}
		default:
			return event
		}
		scrollMemoryToRow(row)
		return nil
	})
	processorMemory.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		x, y := event.Position()
		if !processorMemory.InRect(x, y) {
			return action, event
		}
		row, _ := processorMemory.GetScrollOffset()
		switch action {
		case tview.MouseScrollUp:
			row--
		case tview.MouseScrollDown:
			row++
		default:
			return action, event
		}
		scrollMemoryToRow(row)
		return tview.MouseConsumed, nil
	})

	stackAddressInput := tview.NewInputField().
		SetLabel(fmt.Sprintf("Stack at %04X: ", stackStartAddress)).
		SetPlaceholder(fmt.Sprintf("%04X", stackStartAddress)).
		SetPlaceholderTextColor(tcell.ColorWhite).
		SetFieldWidth(4).
		SetAcceptanceFunc(func(textToCheck string, _ rune) bool {
			return uifunctions.IsHexAddressInput(textToCheck)
		})
	stackAddressInput.SetChangedFunc(func(text string) {
		if len(text) != 4 {
			return
		}
		address, err := strconv.ParseUint(text, 16, 16)
		if err != nil {
			return
		}
		newAddress := uint16(address)
		if newAddress == stackStartAddress {
			return
		}
		if running.Load() {
			stackAddressInput.SetText("")
			return
		}

		stackStartAddress = newAddress
		cpu.SP = stackStartAddress
		stackAddressInput.SetLabel(fmt.Sprintf("Stack at %04X: ", stackStartAddress))
		stackAddressInput.SetPlaceholder(fmt.Sprintf("%04X", stackStartAddress))
		stackAddressInput.SetText("")
		uifunctions.RefreshStackDump(stack, mem, cpu, stackStartAddress)
		registers.Clear()
		uifunctions.RegisterDump(registers, cpu)
		uifunctions.AppendStatus(status, fmt.Sprintf("Stack start address set to %04X.", stackStartAddress))
	})

	pcAddressInput = tview.NewInputField().
		SetLabel(fmt.Sprintf("PC %04X: ", cpu.PC)).
		SetPlaceholder(fmt.Sprintf("%04X", cpu.PC)).
		SetPlaceholderTextColor(tcell.ColorWhite).
		SetFieldWidth(4).
		SetAcceptanceFunc(func(textToCheck string, _ rune) bool {
			return uifunctions.IsHexAddressInput(textToCheck)
		})
	pcAddressInput.SetChangedFunc(func(text string) {
		if len(text) != 4 {
			return
		}
		address, err := strconv.ParseUint(text, 16, 16)
		if err != nil {
			return
		}
		newPC := uint16(address)
		if running.Load() || newPC == cpu.PC {
			pcAddressInput.SetText("")
			return
		}

		cpu.PC = newPC
		uifunctions.UpdatePCAddressInput(pcAddressInput, cpu.PC)
		pcAddressInput.SetText("")
		registers.Clear()
		uifunctions.RegisterDump(registers, cpu)
		uifunctions.AppendStatus(status, fmt.Sprintf("Program counter set to %04X.", cpu.PC))
	})

	// Generate Buttons form with Step, Run, Reset, Exit, and Load Program buttons.
	buttons = tview.NewForm().
		SetHorizontal(true).
		SetButtonsAlign(tview.AlignLeft).
		SetFieldBackgroundColor(tcell.ColorWhite).
		SetFieldTextColor(tcell.ColorBlack).
		AddFormItem(addressInput).
		AddFormItem(displayAddressInput).
		AddFormItem(stackAddressInput).
		AddFormItem(pcAddressInput).
		AddButton("Step", func() {
			if running.Load() {
				return
			}
			uifunctions.StepCPU(cpu, interruptController, terminalOutput, app, status, processorMemory, mem, stack, registers, displayAddress, stackStartAddress, pcAddressInput)
		}).
		AddButton("Run", startRun).
		AddButton("Pause", pauseRun).
		AddButton("Reset", func() {
			if running.Load() {
				return
			}
			terminalDevice.Reset()
			terminalInput.SetText("")
			uifunctions.ResetCPU(cpu, app, status, processorMemory, mem, stack, registers, displayAddress, stackStartAddress, pcAddressInput)
		}).
		AddButton("Exit", func() {
			stopRun()
			app.Stop()
		}).
		AddButton("Load Program", func() {
			programPathInput.SetText("")
			loadProgramForm.SetFocus(0)
			pages.SwitchToPage("loadProgram")
			app.SetFocus(loadProgramForm)
		}).
		SetButtonStyle(
			tcell.StyleDefault.
				Foreground(tcell.ColorWhite).
				Background(tcell.ColorBlack),
		).
		SetButtonActivatedStyle(
			tcell.StyleDefault.
				Foreground(tcell.ColorBlack).
				Background(tcell.ColorYellow),
		).
		SetButtonDisabledStyle(
			tcell.StyleDefault.
				Foreground(tcell.ColorGray).
				Background(tcell.ColorBlack),
		)
	buttons.SetFocus(0)
	buttons.SetBackgroundColor(gray)
	buttons.SetBorder(true).SetTitle("Commands")
	statusLights = uifunctions.NewLEDStatusLights()
	statusLights.SetStatusState(initialLEDState)
	statusLights.SetBackgroundColor(gray)

	if panel != nil {
		stopPolling := panel.Start(panelInputs, func(err error) { logger.Error("CPU1 service", "error", err) })
		defer stopPolling()
	}
	// Stop only after the screen exists, even if cancelled during startup.
	var ready sync.Once
	done := make(chan struct{})
	defer close(done)
	var lastSnapshot time.Time
	app.SetBeforeDrawFunc(func(tcell.Screen) bool {
		ready.Do(func() {
			go func() {
				ticker := time.NewTicker(50 * time.Millisecond)
				defer ticker.Stop()
				for {
					select {
					case <-done:
						return
					case <-ticker.C:
						if dirty.Load() || leds.LogicalState() != statusLights.GetState() {
							app.Draw()
						}
					}
				}
			}()
			go func() {
				select {
				case <-ctx.Done():
					app.Stop()
				case <-done:
				}
			}()
		})
		if dirty.Load() && time.Since(lastSnapshot) >= 100*time.Millisecond {
			refresh()
			lastSnapshot = time.Now()
		}
		if terminalOutput.TakeScrollRequest() {
			status.ScrollToEnd()
		}
		terminalPane.SetTitle(fmt.Sprintf("Terminal | %s | Z80 %.2f MHz", mode, interruptController.Rate.MHz()))
		if state := leds.LogicalState(); state != statusLights.GetState() {
			statusLights.SetStatusState(state)
		}
		return false
	})

	// Create tview grid layout for the main page. The grid has 4 rows and 3 columns.
	// The first row is for the buttons form, the second row is for the LED status lights,
	// the third row is for the processor views, and the fourth row is for the terminal pane.
	// The first column holds memory, the second registers, and the third the stack.
	contentGrid := tview.NewGrid().
		SetRows(0).
		SetColumns(75, 32, -4).
		SetBorders(true).
		SetMinSize(15, 0)

	// Layout for screens narrower than 100 cells (processorMemory and stack are hidden).
	contentGrid.AddItem(processorMemory, 0, 0, 0, 0, 0, 0, false).
		AddItem(registers, 0, 0, 1, 3, 0, 0, false).
		AddItem(stack, 0, 0, 0, 0, 0, 0, false)

	// Layout for screens wide enough to show all three panes.
	contentGrid.AddItem(processorMemory, 0, 0, 1, 1, 0, 100, true).
		AddItem(registers, 0, 1, 1, 1, 0, 100, false).
		AddItem(stack, 0, 2, 1, 1, 0, 100, true)

	grid := tview.NewGrid().
		SetRows(7, 1, 0, 15).
		SetColumns(75, 32, -4).
		SetBorders(true).
		AddItem(buttons, 0, 0, 1, 3, 0, 0, true).
		AddItem(statusLights, 1, 0, 1, 3, 0, 0, false).
		AddItem(contentGrid, 2, 0, 1, 3, 0, 0, false).
		AddItem(terminalPane, 3, 0, 1, 3, 0, 0, true)

	grid.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyF2 {
			app.SetFocus(terminalInput)
			return nil
		}
		return event
	})
	grid.SetBackgroundColor(gray)
	contentGrid.SetBackgroundColor(gray)

	pages.AddPage("main", grid, true, true).
		AddPage("loadProgram", loadProgramForm, true, false)

	uifunctions.RefreshMemoryDump(processorMemory, mem)
	uifunctions.RefreshStackDump(stack, mem, cpu, stackStartAddress)
	uifunctions.RegisterDump(registers, cpu)

	if err := app.SetRoot(pages, true).
		SetFocus(terminalInput).
		EnableMouse(true).
		Run(); err != nil {
		return err
	}
	return nil
}

func parseLEDNumber(command, prefix string) (int, error) {
	numberText, found := strings.CutPrefix(command, prefix)
	if !found {
		return 0, fmt.Errorf("command must start with %q", prefix)
	}
	if numberText == "" {
		return 0, fmt.Errorf("missing LED number")
	}
	number, err := strconv.Atoi(numberText)
	if err != nil {
		return 0, fmt.Errorf("invalid LED number %q: %w", numberText, err)
	}
	return number, nil
}
