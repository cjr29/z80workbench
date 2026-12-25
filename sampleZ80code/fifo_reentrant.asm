; Include once. IX -> private six-byte descriptor
; +0,+1 storage base, +2 capacity in words, +3 used, +4 read, +5 write.
; DE = item. AF volatile, carry set on failure. See FIFO.md before use.

; HL -> storage, A = 1..255. Initialize before publishing to other contexts.
fq_init:
    or a
    jr z,fq_fail
    ld (ix+0),l
    ld (ix+1),h
    ld (ix+2),a
    xor a
    ld (ix+3),a
    ld (ix+4),a
    ld (ix+5),a
    ret
fq_fail:
    scf
    ret

; Automatic entries for zen80 and CPUs with reliable LD A,I parity.
; An interrupt before DI must preserve AF and return enabled.
fq_push:
    ld a,i
    di
    jp po,fq_push_di
    jr fq_push_enabled
fq_push_task:
    di
fq_push_enabled:
    call fq_push_di
    ei
    ret

fq_pop:
    ld a,i
    di
    jp po,fq_pop_di
    jr fq_pop_enabled
fq_pop_task:
    di
fq_pop_enabled:
    call fq_pop_di
    ei
    ret

; Already masked (including IM 2 handlers). No EI on either path.
fq_push_di:
    ld a,(ix+3)
    cp (ix+2)
    jr nc,fq_fail
    push hl
    ld a,(ix+5)
    call fq_slot
    ld (hl),e
    inc hl
    ld (hl),d
    ld (ix+5),a
    inc (ix+3)
    pop hl
    or a
    ret

fq_pop_di:
    ld a,(ix+3)
    or a
    jr z,fq_fail
    push hl
    ld a,(ix+4)
    call fq_slot
    ld e,(hl)
    inc hl
    ld d,(hl)
    ld (ix+4),a
    dec (ix+3)
    pop hl
    or a
    ret

; HL = base + 2*index (16-bit), A = next index modulo capacity.
fq_slot:
    push bc
    ld l,a
    ld h,0
    add hl,hl
    ld c,(ix+0)
    ld b,(ix+1)
    add hl,bc
    pop bc
    inc a
    cp (ix+2)
    ret c
    xor a
    ret
