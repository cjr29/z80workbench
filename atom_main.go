//go:build atomlite && esp32 && tinygo

package main

import (
	"device/esp"
	_ "embed"
	"machine"
	"runtime/volatile"
	"time"
	"unsafe"

	"github.com/cjr29/z80workbench/internal/atom"
	"github.com/ha1tch/zen80/memory"
	"github.com/ha1tch/zen80/z80"
)

//go:embed sampleZ80code/monitor.o
var image []byte
var ram memory.RAM

func tx(c byte) {
	if c == '\n' {
		machine.UART0.WriteByte('\r')
	}
	machine.UART0.WriteByte(c)
}

func main() {
	machine.GPIO39.Configure(machine.PinConfig{Mode: machine.PinInput})
	initPixel()
	// TinyGo initializes UART0 at startup. Own RX directly so hardware
	// overflow cannot be hidden by a full software ring.
	machine.UART0.Configure(machine.UARTConfig{BaudRate: 115200})
	esp.UART0.INT_ENA.Set(0)
	machine.UART0.Write([]byte("\r\nZ80Workbench ATOM Lite\r\n"))
	ram.Load(0, image)
	b := atom.New(tx)
	cpu := z80.New(&ram, b)
	start := time.Now()
	var last uint32 = 0xffffffff
	for {
		b.Poll(time.Since(start).Milliseconds(), !machine.GPIO39.Get())
		receive(b)
		if rgb := b.Pixel(); rgb != last {
			pixel(rgb)
			last = rgb
		}
		for i := 0; i < 64; i++ {
			cpu.INT = b.Pending()
			if cpu.Halted && !(cpu.INT && cpu.IFF1) {
				break
			}
			cpu.Step()
		}
		if cpu.Halted && !b.Pending() {
			time.Sleep(time.Millisecond)
		}
	}
}

// Use the AHB FIFO alias per TinyGo machine_esp32.go (ESP32 erratum).
func receive(b *atom.Bus) {
	const faults = esp.UART_INT_ENA_RXFIFO_OVF_INT_ENA | esp.UART_INT_ENA_FRM_ERR_INT_ENA | esp.UART_INT_ENA_PARITY_ERR_INT_ENA | esp.UART_INT_ENA_GLITCH_DET_INT_ENA
	fifo := (*volatile.Register8)(unsafe.Add(unsafe.Pointer(esp.UART0), 0x200c0000))
	for i := 0; i < 32; i++ {
		if esp.UART0.INT_RAW.Get()&faults != 0 {
			for esp.UART0.GetSTATUS_RXFIFO_CNT() > 0 {
				fifo.Get()
			}
			esp.UART0.INT_CLR.Set(faults)
			b.Lost()
			machine.UART0.Write([]byte("\r\nRX error: press Enter and retry\r\n"))
			return
		}
		if esp.UART0.GetSTATUS_RXFIFO_CNT() == 0 {
			return
		}
		if !b.Receive(fifo.Get()) {
			machine.UART0.Write([]byte("\r\nLine rejected\r\n"))
		}
	}
}

// Original ESP32 RMT channel 0, GPIO matrix RMT_SIG_OUT0_IDX = 87.
// 80 MHz APB / 4 = 50 ns ticks. One block holds 64 pulse pairs.
func initPixel() {
	machine.GPIO27.Configure(machine.PinConfig{Mode: machine.PinOutput})
	esp.DPORT.SetPERIP_CLK_EN_RMT_CLK_EN(1)
	esp.DPORT.SetPERIP_RST_EN_RMT_RST(0)
	esp.RMT.SetAPB_CONF_APB_FIFO_MASK(1)
	esp.RMT.CH0CONF0.Set(0)
	esp.RMT.SetCH0CONF0_DIV_CNT(4)
	esp.RMT.SetCH0CONF0_MEM_SIZE(1)
	esp.RMT.SetCH0CONF0_CLK_EN(1)
	esp.RMT.CH0CONF1.Set(0)
	esp.RMT.SetCH0CONF1_REF_ALWAYS_ON(1)
	esp.RMT.SetCH0CONF1_IDLE_OUT_EN(1)
	esp.GPIO.SetFUNC27_OUT_SEL_CFG_OUT_SEL(87)
	esp.GPIO.SetFUNC27_OUT_SEL_CFG_OEN_SEL(1)
}

func pixel(grb uint32) {
	// ESP32 TRM: direct RMT memory starts at peripheral base + 0x800.
	words := (*[64]volatile.Register32)(unsafe.Add(unsafe.Pointer(esp.RMT), 0x800))
	for i := 0; i < 24; i++ {
		high := uint32(6)
		if grb&(1<<(23-i)) != 0 {
			high = 12
		}
		words[i].Set(1<<15 | high | (25-high)<<16)
	}
	words[24].Set(0)
	esp.RMT.SetCH0CONF1_MEM_RD_RST(1)
	esp.RMT.SetCH0CONF1_MEM_RD_RST(0)
	esp.RMT.SetCH0CONF1_TX_START(1)
	time.Sleep(150 * time.Microsecond) // 30 us data plus >80 us low latch
}
