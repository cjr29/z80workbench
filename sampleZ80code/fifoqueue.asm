; Implements a FIFO circular string queue
;
; Developed using Duck.ai
;

SECTION     CODE

SECTION     bss_user

q_base:     DEFS 2
q_end:      DEFS 2
q_head:     DEFS 2
q_tail:     DEFS 2
q_cap:      DEFS 2
q_used:     DEFS 2

; Scratch state: makes q_push/q_pop non-reentrant.
q_ptr:      DEFS 2
q_len:      DEFS 2
q_dst:      DEFS 2
q_dstcap:   DEFS 2


SECTION code_user

PUBLIC q_init
PUBLIC q_push
PUBLIC q_pop


; q_init
; In: HL = buffer start, BC = capacity
; Buffer must not cross address FFFFh.
q_init:
    ld a,b
    or c
    jr z,@bad

    ld (q_base),hl
    ld (q_head),hl
    ld (q_tail),hl
    ld (q_cap),bc

    push hl
    add hl,bc
    jr c,@bad_pop
    ld (q_end),hl
    pop hl

    ld hl,0
    ld (q_used),hl
    or a                       ; clear carry, success
    ret

@bad_pop:
    pop hl
@bad:
    scf                        ; set carry, failed
    ret


; q_push
; In: HL = source string pointer
q_push:
    ld (q_ptr),hl
    ld hl,0
    ld (q_len),hl

    ; Measure length including the terminating zero.
    ld hl,(q_ptr)
@count:
    ld a,(hl)
    inc hl
    push af
    ld hl,(q_len)
    inc hl
    ld (q_len),hl
    pop af
    or a
    jr nz,@count

    ; Reject if USED + length exceeds capacity.
    ld hl,(q_used)
    ld de,(q_len)
    add hl,de
    jr c,@fail
    ld bc,(q_cap)
    or a
    sbc hl,bc
    jr c,@copy
    jr z,@copy
    jr @fail

@copy:
    ld hl,(q_ptr)
    ld de,(q_len)
@loop:
    ld a,(hl)
    inc hl
    call q_put
    dec de
    ld a,d
    or e
    jr nz,@loop

    ld hl,(q_used)
    ld de,(q_len)
    add hl,de
    ld (q_used),hl
    or a
    ret

@fail:
    scf
    ret


; q_pop
; In: HL = destination pointer, BC = destination capacity incl. NULL
q_pop:
    ld (q_dst),hl
    ld (q_dstcap),bc

    ld hl,(q_used)
    ld a,h
    or l
    jr z,@fail

    ; Scan from the queue head using a temporary pointer.
    ld hl,(q_head)
    ld (q_ptr),hl
    ld hl,0
    ld (q_len),hl

@scan:

    ld hl,(q_ptr)
    ld a,(hl)
    push af
    inc hl
    call q_wrap_hl
    ld (q_ptr),hl
    pop af

    ld hl,(q_len)
    inc hl
    ld (q_len),hl

    or a
    jr nz,@scan

    ; Require destination capacity >= string length.
    ld hl,(q_len)
    ld de,(q_dstcap)
    or a
    sbc hl,de
    jr c,@copy
    jr z,@copy
    jr @fail

@copy:
    ld hl,(q_dst)
    ld (q_dst),hl
    ld de,(q_len)

@copy_loop:
    ; Read and advance the actual queue head.
    ld hl,(q_head)
    ld a,(hl)
    inc hl
    call q_wrap_hl
    ld (q_head),hl

    ; Write byte to destination.
    ld hl,(q_dst)
    ld (hl),a
    inc hl
    ld (q_dst),hl

    dec de
    ld a,d
    or e
    jr nz,@copy_loop

    ld hl,(q_used)
    ld de,(q_len)
    or a
    sbc hl,de
    ld (q_used),hl
    or a
    ret

@fail:
    scf
    ret


; q_put
; In: A = byte. Writes at tail and advances it with wrap.
q_put:
    push hl
    ld hl,(q_tail)
    ld (hl),a
    inc hl
    call q_wrap_hl
    ld (q_tail),hl
    pop hl
    ret


; q_wrap_hl
; In: HL = pointer advanced by one.
; Wraps to q_base when it reaches q_end.
q_wrap_hl:
    push de
    ld de,(q_end)
    or a
    sbc hl,de
    add hl,de
    jr nz,@done
    ld hl,(q_base)
@done:
    pop de
    ret