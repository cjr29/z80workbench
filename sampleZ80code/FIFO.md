# Reentrant Z80 FIFO

Include [fifo_reentrant.asm](fifo_reentrant.asm) once outside the execution
path. The original [fifoqueue.asm](fifoqueue.asm) copies strings. This service
queues **16-bit words** so the masked work stays constant even for long messages.
Send a byte with D=0, a task ID, or a pointer to a completed message. With
pointers, transfer ownership on successful push only. Keep storage valid until
the consumer releases it. Never enqueue a pointer to temporary stack data.

## Calling convention

IX points to six writable bytes per queue. Offsets 0–1 hold the little-endian
storage address, 2 the capacity, 3 the count, 4 the read index and 5 the write
index. Supply separate writable storage for twice the capacity in bytes.
Keep the whole allocation within 64 KiB, disjoint from descriptors, other
queues, code and stacks, and mapped in every participating context.

* Call `fq_init` with HL = storage, A = 1–255 words, before sharing the queue.
  Zero fails without changing the descriptor. Addresses are the caller's
  responsibility. Reinitialize only while all users are stopped.
* Push DE. Pop returns DE. All 16 bits are data, including 0000h and FFFFh.
  All slots are usable. Each successful call transfers exactly one word.
* Carry clear means success. Carry set means invalid capacity, full on push
  or empty on pop. A failed call leaves DE and the queue unchanged.
  AF is scratch. BC, HL, IX, IY, alternate registers and SP are preserved,
  as is DE except on successful pop. Reserve up to eight additional stack
  bytes beyond the caller's return address, plus interrupt and scheduler space.

| Caller | Push | Pop |
|---|---|---|
| Interrupts enabled on entry | fq_push_task | fq_pop_task |
| Already masked, including normal IM 2 ISR | fq_push_di | fq_pop_di |
| Either state on Z80Workbench | fq_push | fq_pop |

Use the explicit pair for portable kernel code. The task entries mask with DI
and restore with EI followed by RET, so an IRQ waits until the caller resumes.
The masked entries never enable interrupts. Initialization leaves interrupts
alone. No locks, retries, global scratch, string scans or callbacks occur.

The automatic entries sample IFF2 via LD A,I before DI. They require IFF1 =
IFF2 and reliable P/V. An interrupt between instructions must preserve AF
and return enabled. Some NMOS Z80s clear P/V when an interrupt coincides with
LD A,I, which can leave interrupts off. Use the explicit entries there.
Do not infer IFF1 from IFF2 inside an NMI.

This assumes one CPU with preemption exclusively via maskable interrupts.
Save the full interrupted context, including AF and IX, and give each task
its own stack. No NMI queue access, forced context switches while masked,
DMA mutation or concurrent writers on another CPU. The ISR owns device
acknowledgement, register saves and EI/RETI. Handle full immediately, for
example by counting a dropped event. Never wait for space in an ISR.

## Example

    ld ix,event_queue
    ld hl,event_slots
    ld a,16
    call fq_init          ; before enabling the timer
    ; ...
    ; In the masked ISR after saving registers and acknowledging the source
    ld ix,event_queue
    ld de,1
    call fq_push_di
    jr c,event_overrun
    ; ...
    ; In a task with interrupts enabled
    ld ix,event_queue
    call fq_pop_task
    jr c,no_event
    ; DE holds the event
    ; ...
    event_queue: defs 6
    event_slots: defs 32

The [runnable demo](fifo_demo.asm) passes a string pointer. From the repo root
run `go run ./src -program sampleZ80code/fifo_demo.bin` and enter `!!run`.
Expect **FIFO OK** and HALT. The demo runs masked. For actual IM 2 injection
run `go test ./src -run TestFIFO -v -count=1`. Tests use the assembled image.
Rebuild it after edits from sampleZ80code with either assembler.

    z88dk-z80asm -b -o=fifo_demo.bin fifo_demo.asm
    pasmo --bin fifo_demo.asm fifo_demo.bin
