
; ============================================================
; Z80 Cooperative Multitasking Kernel
; Assembler: SjASMPlus
; CPU: Zilog Z80
;
; Two-task round-robin scheduler.
; No interrupts or special hardware required.
;
; Each task has its own 128-byte stack.
;
; Context saved:
; AF, BC, DE, HL, IX, IY
;
; Written by ChatCPT
;
; ============================================================


        org     0100h

; ------------------------------------------------------------
; STARTUP
; ------------------------------------------------------------

start:
        di                      ; Disable interrupts

        ; Initialize Task 0 stack

        ld      sp, task0_stack_top

        ld      hl, task_exit
        push    hl              ; Initial return address

        xor     a
        push    af              ; Initial AF

        ld      bc, 0
        push    bc              ; Initial BC

        ld      de, 0
        push    de              ; Initial DE

        ld      hl, 0
        push    hl              ; Initial HL

        ld      ix, 0
        push    ix              ; Initial IX

        ld      iy, 0
        push    iy              ; Initial IY

        ld      (task0_sp), sp  ; Save initial stack


        ; Initialize Task 1 stack

        ld      sp, task1_stack_top

        ld      hl, task_exit
        push    hl

        xor     a
        push    af

        ld      bc, 0
        push    bc

        ld      de, 0
        push    de

        ld      hl, 0
        push    hl

        ld      ix, 0
        push    ix

        ld      iy, 0
        push    iy

        ld      (task1_sp), sp

        ; Start Task 0

        xor     a
        ld      (current_task), a

        ld      sp, (task0_sp)

        pop     iy
        pop     ix
        pop     hl
        pop     de
        pop     bc
        pop     af

        ret                     ; Start Task 0


; ============================================================
; TASK SCHEDULER
; ============================================================

; ------------------------------------------------------------
; YIELD
;
; Save current task context.
; Switch to the other task.
; Restore its context.
;
; Called with:
;       CALL yield
;
; Returns when this task is scheduled again.
; ------------------------------------------------------------

yield:

        ; Save CPU registers on current task stack

        push    af
        push    bc
        push    de
        push    hl
        push    ix
        push    iy

        ; Save current task stack pointer

        ld      a, (current_task)
        or      a
        jr      nz, save_task1

save_task0:
        ld      (task0_sp), sp
        jr      select_task

save_task1:
        ld      (task1_sp), sp


        ; Select next task

select_task:

        ld      a, (current_task)
        xor     1               ; Toggle task 0 / task 1
        ld      (current_task), a

        or      a
        jr      z, load_task0


load_task1:
        ld      sp, (task1_sp)
        jr      restore_context


load_task0:
        ld      sp, (task0_sp)


        ; Restore next task registers

restore_context:

        pop     iy
        pop     ix
        pop     hl
        pop     de
        pop     bc
        pop     af

        ret                     ; Resume task


; ============================================================
; TASK TERMINATION
; ============================================================

; Tasks should normally run forever.
; If a task accidentally returns, keep it alive
; but yielding control to the other task.

task_exit:

        call    yield
        jr      task_exit


; ============================================================
; DEMONSTRATION TASKS
; ============================================================

; ------------------------------------------------------------
; TASK 0
;
; Increment a 16-bit counter.
; Yield to Task 1.
; ------------------------------------------------------------

task0:

task0_loop:

        ld      hl, (counter0)
        inc     hl
        ld      (counter0), hl

        call    yield

        jr      task0_loop


; ------------------------------------------------------------
; TASK 1
;
; Increment its own 16-bit counter.
; Yield to Task 0.
; ------------------------------------------------------------

task1:

task1_loop:

        ld      hl, (counter1)
        inc     hl
        ld      (counter1), hl

        call    yield

        jr      task1_loop


; ============================================================
; KERNEL DATA
; ============================================================

current_task:
        db      0

task0_sp:
        dw      0

task1_sp:
        dw      0

counter0:
        dw      0

counter1:
        dw      0


; ============================================================
; TASK STACKS
; ============================================================

task0_stack:
        defs    128, 0

task0_stack_top:

task1_stack:
        defs    128, 0

task1_stack_top:

; ============================================================
; END OF KERNEL
; ============================================================
