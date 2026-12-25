    org 0
    jp demo
; Stable test entry addresses at 3, 6, 9, 12, 15, 18 and 21.
    jp fq_init
    jp fq_push
    jp fq_pop
    jp fq_push_di
    jp fq_pop_di
    jp fq_push_task
    jp fq_pop_task

    include "fifo_reentrant.asm"

demo:
    di
    ld sp,0xffff
    ld ix,0x8000
    ld hl,0x8100
    ld a,2
    call fq_init
    jr c,demo_error
    ld de,demo_message
    call fq_push_di
    jr c,demo_error
    ld de,0
    call fq_pop_di
    jr c,demo_error
    ex de,hl
    jr demo_print
demo_error:
    ld hl,demo_bad
demo_print:
    ld a,(hl)
    or a
    jr z,demo_done
    out (1),a
    inc hl
    jr demo_print
demo_done:
    halt
    jr demo_done
demo_message:
    defb "FIFO OK",10,0
demo_bad:
    defb "FIFO ERROR",10,0
