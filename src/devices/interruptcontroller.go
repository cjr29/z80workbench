package devices

// InterruptController routes I/O and arbitrates pending interrupts from devices.

import (
	"fmt"
	"sync"
	"sync/atomic"

	zen80io "github.com/ha1tch/zen80/io"
	"github.com/ha1tch/zen80/z80"
)

var _ z80.InterruptController = (*InterruptController)(nil)

type InterruptController struct {
	*zen80io.MappedIO
	pendingCount           atomic.Int32
	wake                   chan struct{}
	Rate                   ClockRate
	mu                     sync.RWMutex
	interruptVector        uint8
	mode0Instruction       []uint8
	interruptSources       []*InterruptSource
	interruptSourcesByName map[string]*InterruptSource
}

// InterruptSource represents one device's interrupt request and Mode 2 vector.
// Sources are checked in registration order, which determines their priority.
type InterruptSource struct {
	controller *InterruptController
	name       string
	vector     uint8
	pending    bool
}

func NewInterruptController() *InterruptController {
	controller := &InterruptController{
		wake:                   make(chan struct{}, 1),
		MappedIO:               zen80io.NewMappedIO(),
		interruptVector:        0x00, // Default vector for Mode 2 interrupts
		mode0Instruction:       []uint8{0xFF},
		interruptSourcesByName: make(map[string]*InterruptSource),
	}
	return controller
}

func (c *InterruptController) GetInterruptVector() uint8 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, source := range c.interruptSources {
		if source.pending {
			return source.vector
		}
	}
	return c.interruptVector
}

func (c *InterruptController) SetInterruptVector(vector uint8) {
	c.mu.Lock()
	c.interruptVector = vector
	c.mu.Unlock()
}

// SetMode2Handler installs a Mode 2 handler and sets the default interrupt vector.
func (c *InterruptController) SetMode2Handler(mem z80.MemoryInterface, iRegister, vector uint8, handlerAddress uint16) error {
	if err := c.InstallMode2Handler(mem, iRegister, vector, handlerAddress); err != nil {
		return err
	}
	c.SetInterruptVector(vector)
	return nil
}

// InstallMode2Handler installs a handler address for a vector without changing
// the controller's default vector.
func (c *InterruptController) InstallMode2Handler(mem z80.MemoryInterface, iRegister, vector uint8, handlerAddress uint16) error {
	if mem == nil {
		return fmt.Errorf("Mode 2 interrupt memory is nil")
	}

	tableAddress := uint16(iRegister)<<8 | uint16(vector&0xFE)
	mem.Write(tableAddress, uint8(handlerAddress))
	mem.Write(tableAddress+1, uint8(handlerAddress>>8))
	return nil
}

// InterruptDevice is a port-mapped device that can request interrupts.
type InterruptDevice interface {
	In(port uint16) uint8
	Out(port uint16, value uint8)
	SetInterruptSource(*InterruptSource)
}

// RegisterDevice maps a device's input and output ports and registers its
// interrupt source. Ports below 0x100 use the emulator's low-byte decoding.
func (c *InterruptController) RegisterDevice(name string, vector uint8, inputPort, outputPort uint16, device InterruptDevice) (*InterruptSource, error) {
	if device == nil {
		return nil, fmt.Errorf("interrupt device %q is nil", name)
	}
	source, err := c.RegisterInterruptSource(name, vector)
	if err != nil {
		return nil, err
	}

	device.SetInterruptSource(source)
	c.RegisterReadHandler(inputPort, device.In)
	c.RegisterWriteHandler(outputPort, device.Out)
	return source, nil
}

// RegisterInterruptSource adds an interrupting device. Earlier registrations
// have higher priority. The name must be unique.
func (c *InterruptController) RegisterInterruptSource(name string, vector uint8) (*InterruptSource, error) {
	if name == "" {
		return nil, fmt.Errorf("interrupt source name cannot be empty")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.interruptSourcesByName[name]; exists {
		return nil, fmt.Errorf("interrupt source %q is already registered", name)
	}

	source := &InterruptSource{
		controller: c,
		name:       name,
		vector:     vector,
	}
	c.interruptSources = append(c.interruptSources, source)
	c.interruptSourcesByName[name] = source
	return source, nil
}

// Request asserts this source's interrupt until Clear is called.
func (s *InterruptSource) Request() {
	s.controller.mu.Lock()
	if !s.pending {
		s.pending = true
		if s.controller.pendingCount.Add(1) == 1 {
			select {
			case s.controller.wake <- struct{}{}:
			default:
			}
		}
	}
	s.controller.mu.Unlock()
}

// Clear deasserts this source's interrupt request.
func (s *InterruptSource) Clear() {
	s.controller.mu.Lock()
	if s.pending {
		s.pending = false
		s.controller.pendingCount.Add(-1)
	}
	s.controller.mu.Unlock()
}

// IsPending reports whether this source is currently requesting an interrupt.
func (s *InterruptSource) IsPending() bool {
	s.controller.mu.RLock()
	defer s.controller.mu.RUnlock()
	return s.pending
}

// HasPendingInterrupt reports whether any registered device is requesting an interrupt.
func (c *InterruptController) HasPendingInterrupt() bool {
	return c.pendingCount.Load() != 0
}

// Wake is a coalesced hint. Always recheck the level before sleeping.
func (c *InterruptController) Wake() <-chan struct{} { return c.wake }

func (c *InterruptController) GetMode0Instruction() []uint8 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]uint8(nil), c.mode0Instruction...)
}

func (c *InterruptController) SetMode0Instruction(instruction []uint8) error {
	if len(instruction) < 1 || len(instruction) > 4 {
		return fmt.Errorf("mode 0 interrupt instruction must contain 1 to 4 bytes, got %d", len(instruction))
	}

	c.mu.Lock()
	c.mode0Instruction = append([]uint8(nil), instruction...)
	c.mu.Unlock()
	return nil
}
