; Z80 System Monitor
; 
; build: z88dk-z80asm -l -b -m -g -o=sampleZ80code/monitor.o sampleZ80code/monitor.asm
;

org     0x0000
; Flat image, assembled as one module.

; Constants
SP_MAIN                         EQU 0xFFFF
IHDLR_UNKNOWN:                  EQU 0x00
IHDLR_TERMINAL_VECTOR:          EQU 0x02
MONITOR_ROM:                    EQU 0x0000
INTERRUPT_VECTOR_TABLE:         EQU 0X0100
INTERRUPT_VECTOR_TABLE_MSB:     EQU 0x01
TIMER_PORT                      EQU 0x00
TERMINAL_PORT                   EQU 0x01
STATUSLEDS_PORT                 EQU 0x02
SWITCHES_PORT                   EQU 0x03
BUTTON_PORT                     EQU 0x04
LCD_PORT                        EQU 0x05
HEXKEYPAD_PORT                  EQU 0x06
EXTINTA_PORT                    EQU 0x07
EXTINTB_PORT                    EQU 0x08
NULL:                           EQU 0x00
EOS:                            EQU 0x00
HASH:                           EQU '#'
NEWLINE:                        EQU 0x0A
RIGHT_ANGLE_BRACKET             EQU '>'
SPACE:                          EQU ' '
INBUFFER_TERMINAL_SIZE          EQU 80
INBUFFER_KEYPAD_SIZE            EQU 20
IQSIZE                          EQU 10  ; input queue size, 10 words

TASK_STACK_SIZE                 EQU 128

; Task states
T_READY                         EQU 0x00
T_RUNNING                       EQU 0x01
T_BLOCKED                       EQU 0x02

; TCB Offsets
TCB_TID                         EQU 0
TCB_PC                          EQU 1
TCB_SP                          EQU 3
TCB_STATE                       EQU 5
TCB_AF                          EQU 6
TCB_BC                          EQU 8
TCB_DE                          EQU 10
TCB_HL                          EQU 12
TCB_IX                          EQU 14
TCB_IY                          EQU 16
TCB_STACK                       EQU 18
TCB_STACK_TOP                   EQU TCB_STACK + TASK_STACK_SIZE

; ============================================================
; MONITOR ENTRY
; ============================================================
        JP MAIN
; Skip space to IVT
DEFS 256-3

;************************************************************
;************** INTERRUPT VECTOR TABLE **********************
;************************************************************
; 0x0100 - 0x01ff reserved for interrupt vector table
; Interrupt Vector Table
; First 8 words - 2 byte address per vector on even boundary
DW IHDLR_TIMER          ; vector 0 - system timer for multitasking
DW IHDLR_TERMINAL       ; vector 2 - interrupt on keyboard Enter pressed
DW IHDLR_STATUSLEDS     ; vector 4 - independent INTA only
DW IHDLR_SWITCHES       ; vector 6 - interrupt when any switch changes
DW IHDLR_BUTTON         ; vector 8 - debounced press
DW IHDLR_KEYPAD         ; vector A - interrupt when hex keypad is pressed
DW IHDLR_EXTINTA        ; vector C - interrupt received on external connector A
DW IHDLR_EXTINTB        ; vector E - interrupt received on external connector B
; Reserve remainder of block for IV table
DEFS 256-16

;************************************************************
;******************* MAIN MONITOR LOOP **********************
;************************************************************
; Monitor code starts here
; OUT 9: 1 = character RX, 3 = pause RX interrupts until space returns.
TERM_CONTROL EQU 9
RX_CAP EQU 32
RX_DESC: DEFS 6
RX_WORDS: DEFS 2 * RX_CAP
BORROWED: DB 0
TERM_LEN: DB 0
TERM_BAD: DB 0
INBUFFER_TERMINAL:  DEFS INBUFFER_TERMINAL_SIZE+1      ; 80 chars plus EOS for terminal input
INBUFFER_KEYPAD:    DEFS INBUFFER_KEYPAD_SIZE+1        ; 20 chars plus EOS for keypad input
INBUFFER_KEYPAD_CHAR_PTR: DW INBUFFER_KEYPAD    ; Points to next char in buffer
CURRENT_TASK:       DB 0
LIGHT_DUE:          DB 0

MAIN:   
        ; Iniitialize monitor
        DI      ; Disable int during initialization

        LD SP, SP_MAIN
        LD A, INTERRUPT_VECTOR_TABLE_MSB
        LD I, A ; Set Interrupt Vector to MSB of the Interrupt Vector Table address
        IM 2    ; Set interrupt mode to 2
        LD IX,RX_DESC
        LD HL,RX_WORDS
        LD A,RX_CAP
        CALL fq_init
        XOR A
        LD (BORROWED),A
        LD (TERM_LEN),A
        LD (TERM_BAD),A
        LD (INBUFFER_TERMINAL),A
        LD A,1
        OUT (TERM_CONTROL),A
        CALL PROMPT

        ; Before EI, every record belongs to the free-address FIFO.
        LD IX,FREEDESC
        LD HL,FREE_QUEUE
        LD A,IQSIZE
        CALL fq_init
        LD DE,STRING_HEAP
        LD B,IQSIZE
SEED_POOL:
        CALL fq_push_di
        LD HL,RECORD_SIZE
        ADD HL,DE
        EX DE,HL
        DJNZ SEED_POOL
        XOR A
        LD (KEYPAD_DROPS),A
        LD (INBUFFER_KEYPAD),A
        LD HL,INBUFFER_KEYPAD
        LD (INBUFFER_KEYPAD_CHAR_PTR),HL

        ; Initialize input queue
        LD IX, IQDESC
        LD HL, INPUT_QUEUE
        LD A, IQSIZE
        CALL fq_init

         XOR A
        LD (CURRENT_TASK),A
        LD (LIGHT_DUE),A
        LD (TCB_TASK0+TCB_TID),A
        LD A,1
        LD (TCB_TASK1+TCB_TID),A

        ; Construct TASK1's initial interrupt frame.
        LD SP,TCB_TASK1@STACK_TOP
        LD HL,TASK1
        PUSH HL             ; initial PC
        LD HL,0
        LD B,10             ; 10 register pairs
INIT_TASK1_FRAME:
        PUSH HL
        DJNZ INIT_TASK1_FRAME
        LD (TCB_TASK1+TCB_SP),SP

        LD A,T_READY
        LD (TCB_TASK1+TCB_STATE),A
        LD A,T_RUNNING
        LD (TCB_TASK0+TCB_STATE),A

        ; TASK0 starts on its own stack.
        LD SP,TCB_TASK0@STACK_TOP
        EI
        JP TASK0

WAIT:
TASK0:
        DI
        ; Drain one word, then let the producer refill a paused FIFO.
        LD IX,RX_DESC
        CALL fq_pop_di
        JR C,CHECK_KEYPAD
        LD A,1
        OUT (TERM_CONTROL),A
        EI
        LD A,E
        CALL EDIT_CHAR
        JR WAIT
CHECK_KEYPAD:
        LD IX,IQDESC
        CALL fq_pop_di
        JR C,TASK0_IDLE
        ; DE is ours until returned. The timer saves the task stack.
        EI
        CALL PROCESS_KEYPAD_LINE
        LD IX,FREEDESC
        CALL fq_push_task
        JR WAIT
TASK0_IDLE:
        LD A,(BORROWED)
        OR A
        JR Z,INPUT_SLEEP
        CALL SWAP_CONTEXT       ; hand unused time back to TASK1
        JR WAIT
INPUT_SLEEP:
        ; EI delays interrupt acceptance through HALT. No check/sleep gap.
        EI
        HALT
        JR WAIT
;************** End MAIN SYSTEM MONITOR loop ***************

;************************************************************
;************************* KERNAL ***************************
;************************************************************

;******************* Interrupt Handler *********************
;***** TIMER
;***********************************************************
; Start Interrupt handler code
IHDLR_TIMER:
        PUSH AF
        IN A,(TIMER_PORT)
        ; A tick during borrowed time starts TASK0's normal slice.
        LD A,(BORROWED)
        OR A
        JR Z,REGULAR_TICK
        XOR A
        LD (BORROWED),A
        POP AF
        EI
        RETI
REGULAR_TICK:
        POP AF
SWAP_CONTEXT:
        ; IM2 or the cooperative CALL from TASK1 has pushed the PC.
        PUSH AF
        PUSH BC
        PUSH DE
        PUSH HL
        PUSH IX
        PUSH IY

        ; Save alternate register bank too.
        EX AF,AF'
        EXX
        PUSH AF
        PUSH BC
        PUSH DE
        PUSH HL
        EXX
        EX AF,AF'

        LD A,(CURRENT_TASK)
        OR A
        JR NZ,SWITCH_TO_0

SWITCH_TO_1:
        LD (TCB_TASK0+TCB_SP),SP
        LD A,T_READY
        LD (TCB_TASK0+TCB_STATE),A
        LD A,T_RUNNING
        LD (TCB_TASK1+TCB_STATE),A
        LD A,1
        LD (CURRENT_TASK),A
        LD A,(BORROWED)
        XOR 1                   ; only a timer switch rotates the LED
        LD (LIGHT_DUE),A
        XOR A
        LD (BORROWED),A
        LD SP,(TCB_TASK1+TCB_SP)
        JR RESTORE_TASK

SWITCH_TO_0:
        LD (TCB_TASK1+TCB_SP),SP
        LD A,T_READY
        LD (TCB_TASK1+TCB_STATE),A
        LD A,T_RUNNING
        LD (TCB_TASK0+TCB_STATE),A
        XOR A
        LD (CURRENT_TASK),A
        LD SP,(TCB_TASK0+TCB_SP)

RESTORE_TASK:
        EX AF,AF'
        EXX
        POP HL
        POP DE
        POP BC
        POP AF
        EXX
        EX AF,AF'

        POP IY
        POP IX
        POP HL
        POP DE
        POP BC
        POP AF
        EI
        RETI
;***********************************************************

;******************* Interrupt Handler *********************
;***** TERMINAL_PORT
;***********************************************************
; Start Interrupt handler code
IHDLR_TERMINAL:
        DI
        PUSH AF
        PUSH IX
        ; One byte per interrupt. Never wait for Return in an ISR.
        PUSH DE
        IN A,(TERMINAL_PORT)
        LD E,A
        LD D,0
        LD IX,RX_DESC
        CALL fq_push_di
        LD A,(RX_DESC+3)
        CP RX_CAP
        JR NZ,RX_DONE
        LD A,3
        OUT (TERM_CONTROL),A
RX_DONE:
        POP DE
        POP IX
        POP AF
        EI
        RETI
;***********************************************************

;******************* Interrupt Handler *********************
;***** STATUSLEDS_PORT
;***********************************************************
; Start Interrupt handler code
IHDLR_STATUSLEDS:
        DI
        PUSH AF
        IN A,(STATUSLEDS_PORT)
        PUSH IX
        LD IX, LED_STATUS_CHANGED_MSG
        CALL NOTICE
        POP IX
        POP AF
        EI
        RETI
;***********************************************************

;******************* Interrupt Handler *********************
;***** SWITCHES_PORT
;***********************************************************
; Start Interrupt handler code
IHDLR_SWITCHES:
        DI
        PUSH AF
        IN A,(SWITCHES_PORT)
        PUSH IX
        LD IX, SWITCH_EVENT_MSG
        CALL NOTICE
        POP IX
        POP AF
        EI
        RETI
;***********************************************************

;******************* Interrupt Handler *********************
;***** BUTTON_PORT
;***********************************************************
; Start Interrupt handler code
IHDLR_BUTTON:
        DI
        PUSH AF
        IN A,(BUTTON_PORT)
        PUSH IX
        LD IX, BUTTON_EVENT_MSG
        CALL NOTICE
        POP IX
        POP AF
        EI
        RETI
;***********************************************************

;******************* Interrupt Handler *********************
;***** KEYPAD_PORT
;***********************************************************
; Start Interrupt handler code
IHDLR_KEYPAD:
        DI
        PUSH AF
        IN A,(HEXKEYPAD_PORT)
        OR A
        JR Z,IHDLR_KEYPAD_DONE
        CP HASH
        JR Z,KEYPAD_COMPLETE
        CALL APPEND_KEYPAD_CHAR
        JR C,IHDLR_KEYPAD_DONE  ; Ignore overflow until #
        CALL PRINT_CHAR_LCD
        JR IHDLR_KEYPAD_DONE
KEYPAD_COMPLETE:
        LD A,NEWLINE
        OUT (LCD_PORT),A
        PUSH BC
        PUSH DE
        PUSH HL
        PUSH IX
        LD IX,FREEDESC
        CALL fq_pop_di
        JR C,DROP_KEYPAD
        PUSH DE                 ; retain record base while DE advances
        LD A,HEXKEYPAD_PORT
        LD (DE),A
        INC DE
        LD HL,INBUFFER_KEYPAD
COPY_KEYPAD:
        LD A,(HL)
        LD (DE),A
        INC HL
        INC DE
        OR A
        JR NZ,COPY_KEYPAD       ; includes EOS, at most 21 bytes
        POP DE
        LD IX,IQDESC
        CALL fq_push_di
        JR NC,RESET_KEYPAD
        LD IX,FREEDESC          ; defensive rollback on failed publication
        CALL fq_push_di
DROP_KEYPAD:
        LD HL,KEYPAD_DROPS
        INC (HL)                ; newest line dropped, modulo 256
RESET_KEYPAD:
        LD HL,INBUFFER_KEYPAD
        LD (HL),EOS
        LD (INBUFFER_KEYPAD_CHAR_PTR),HL
        POP IX
        POP HL
        POP DE
        POP BC
IHDLR_KEYPAD_DONE:
        POP AF
        EI
        RETI
;***********************************************************

;******************* Interrupt Handler *********************
;***** EXTINTA_PORT
;***********************************************************
; Start Interrupt handler code
IHDLR_EXTINTA:
        DI
        PUSH AF
        IN A,(EXTINTA_PORT)
        PUSH IX
        LD IX, INTA_RCVD_MSG
        CALL NOTICE
        POP IX
        POP AF
        EI
        RETI
;***********************************************************

;******************* Interrupt Handler *********************
;***** EXTINTB_PORT
;***********************************************************
; Start Interrupt handler code
IHDLR_EXTINTB:
        DI
        PUSH AF
        IN A,(EXTINTB_PORT)
        PUSH IX
        LD IX, INTB_RCVD_MSG
        CALL NOTICE
        POP IX
        POP AF
        EI
        RETI
;***********************************************************

;************************************************************
;******************* TASK CONTROL BLOCKS ********************
;************************************************************
TCB_TASK0:
@TID:    DB 0 ; Task ID
@PC:     DW 0 ; Task program counter
@SP:     DW 0 ; Task stack pointer
@STATE:  DB 0 ; Task state
@AF:     DW 0
@BC:     DW 0
@DE:     DW 0
@HL:     DW 0
@IX:     DW 0
@IY:     DW 0
@STACK:  DEFS TASK_STACK_SIZE,0
@STACK_TOP:

TCB_TASK1:
@TID:    DB 0 ; Task ID
@PC:     DW 0 ; Task program counter
@SP:     DW 0 ; Task stack pointer
@STATE:  DB 0 ; Task state
@AF:     DW 0
@BC:     DW 0
@DE:     DW 0
@HL:     DW 0
@IX:     DW 0
@IY:     DW 0
@STACK:  DEFS TASK_STACK_SIZE,0
@STACK_TOP:

;************************************************************
;******************** TASK CONTROL TABLE ********************
;************************************************************
TCT:
TCT_T0:
@TID:   DB 0
@TCB:   DW 0
TCT_T1:
@TID:   DB 0
@TCB:   DW 0

;************************************************************
;*********************** TASK SWAPPING **********************
;************************************************************


;===========================================================
;===========================================================
;===========================================================


;************************************************************
;******************** SUPPORT ROUTINES **********************
;************************************************************

; Host normalizes CR, LF and CRLF to LF. CAN marks lost input.
; TASK0 alone owns the editable text. The prompt takes columns 1 and 2.
PROMPT:
        LD A,'$'
        OUT (TERMINAL_PORT),A
        LD A,SPACE
        OUT (TERMINAL_PORT),A
        RET

EDIT_CHAR:
        CP NEWLINE
        JR Z,END_COMMAND
        LD B,A
        LD A,(TERM_BAD)
        OR A
        RET NZ
        LD A,B
        CP 8
        JR Z,ERASE_CHAR
        CP 127
        JR Z,ERASE_CHAR
        CP SPACE
        JR C,BAD_COMMAND
        JR STORE_CHAR
BAD_COMMAND:
        LD A,1
        LD (TERM_BAD),A
        RET
STORE_CHAR:
        LD A,(TERM_LEN)
        CP INBUFFER_TERMINAL_SIZE
        JR NC,BAD_COMMAND
        LD E,A
        LD D,0
        LD HL,INBUFFER_TERMINAL
        ADD HL,DE
        LD (HL),B
        INC HL
        LD (HL),EOS
        INC A
        LD (TERM_LEN),A
        CP 79                 ; wrap before the first continuation byte
        CALL Z,LINE_FEED
        LD A,B
        OUT (TERMINAL_PORT),A
        RET

ERASE_CHAR:
        LD A,(TERM_LEN)
        OR A
        RET Z
        DEC A
        LD (TERM_LEN),A
        LD E,A
        LD D,0
        LD HL,INBUFFER_TERMINAL
        ADD HL,DE
        LD (HL),EOS
        CP 78
        JR Z,REDRAW
        LD A,8
        OUT (TERMINAL_PORT),A
        LD A,SPACE
        OUT (TERMINAL_PORT),A
        LD A,8
        OUT (TERMINAL_PORT),A
        RET

END_COMMAND:
        CALL LINE_FEED
        LD A,(TERM_BAD)
        OR A
        JR Z,PROCESS_TERMINAL_LINE
        LD IX,REJECT_MSG
        CALL PRINT_LINE
        JR CLEAR_COMMAND
PROCESS_TERMINAL_LINE:
        ; Called in TASK0 after echo and LF. Keypad records never come here.
        LD A,(INBUFFER_TERMINAL)
        CP HASH
        CALL Z,DISPATCH_COMMAND
CLEAR_COMMAND:
        XOR A
        LD (TERM_LEN),A
        LD (TERM_BAD),A
        LD (INBUFFER_TERMINAL),A
        JP PROMPT
LINE_FEED:
        LD A,NEWLINE
        OUT (TERMINAL_PORT),A
        RET
; Restore the unfinished input after asynchronous status or keypad output.
NOTICE:
        PUSH AF
        PUSH HL
        CALL LINE_FEED
        CALL PRINT_LINE
        CALL REPRINT
        POP HL
        POP AF
        RET
REDRAW:
        ; Dumb terminals cannot backspace across a hard line break.
        CALL LINE_FEED
REPRINT:
        CALL PROMPT
        LD HL,INBUFFER_TERMINAL
        PUSH BC
        LD B,78
REDRAW_NEXT:
        LD A,(HL)
        OR A
        JR Z,REDRAW_DONE
        OUT (TERMINAL_PORT),A
        INC HL
        DJNZ REDRAW_NEXT
        LD A,(HL)
        OR A
        CALL NZ,LINE_FEED
        JR REDRAW_NEXT
REDRAW_DONE:
        POP BC
        RET
REJECT_MSG: DB "Line rejected",0

;**************** Subroutine: APPEND_KEYPAD_CHAR ***************
; A: Input - character to append
; Append character in A to keypad buffer.
; Carry clear = success
; Carry set   = buffer full
; Preserves A, HL and DE.
;***********************************************************
APPEND_KEYPAD_CHAR:
        PUSH HL
        PUSH DE

        LD HL,(INBUFFER_KEYPAD_CHAR_PTR)
        LD DE,INBUFFER_KEYPAD+INBUFFER_KEYPAD_SIZE

        PUSH HL
        OR A                  ; Clear carry
        SBC HL,DE             ; Compare pointer to limit
        POP HL
        JR NC,KEYPAD_FULL     ; No room for another char

        LD (HL),A             ; Store character
        INC HL
        LD (INBUFFER_KEYPAD_CHAR_PTR),HL
        LD (HL),0             ; Maintain EOS terminator

        OR A                  ; Carry clear: success
        JR KEYPAD_DONE

KEYPAD_FULL:
        SCF                   ; Carry set: buffer full

KEYPAD_DONE:
        POP DE
        POP HL
        RET


;**************** Subroutine: PROCESS_KEYPAD_LINE *****************
; DE = private record, preserved for release. TASK0 only.
PROCESS_KEYPAD_LINE:
        PUSH DE
        POP IX
        INC IX                  ; skip source byte
        ; Serialize one bounded LCD replay with immediate ISR echo.
        ; Never append old output to a newer partial line.
        DI
        LD A,(INBUFFER_KEYPAD)
        OR A
        CALL Z,PRINT_LINE_LCD
        EI
        CALL NOTICE             ; timer may switch tasks during output
        RET

;**************** Subroutine: PRINT_LINE *******************
;*** IX: Input - points to buffer
;*** Processes input string until EOS char
;*** Writes to TERMINAL_OUT and ends line with NL char
;***********************************************************
PRINT_LINE:
        PUSH AF
        PUSH IX
L_PRINT_LINE:
        LD A, (IX+0)
        CP EOS         ; End of string?
        JP Z, DONE_PRINT_LINE
        CP NEWLINE
        JP Z, DONE_PRINT_LINE
        OUT (TERMINAL_PORT), A
        INC IX
        JR L_PRINT_LINE         ; Loop
DONE_PRINT_LINE:                ; Finish by writing a NL to terminal
        LD A, NEWLINE
        OUT (TERMINAL_PORT), A
        POP IX
        POP AF
        RET

;**************** Subroutine: PRINT_CHAR *******************
;*** A: Input - character to output
;*** Writes to TERMINAL_OUT and ends line with NL char
;***********************************************************
PRINT_CHAR:
        PUSH AF
        OUT (TERMINAL_PORT), A
        ; Finish by writing a NL to terminal
        LD A, NEWLINE
        OUT (TERMINAL_PORT), A
        POP AF
        RET

;**************** Subroutine: PRINT_LINE_LCD ***************
;*** IX: Input - points to buffer
;*** Processes input string until EOS char
;*** Writes to LCD_PORT and ends line with NL char
;*** Limit of 20 chars or EOS, whichever comes first
;***********************************************************
PRINT_LINE_LCD:
        PUSH AF
        PUSH IX
L_PRINT_LINE_LCD:
        LD A, (IX+0)
        CP EOS         ; End of string?
        JP Z, DONE_PRINT_LINE_LCD
        CP NEWLINE
        JP Z, DONE_PRINT_LINE_LCD
        OUT (LCD_PORT), A
        INC IX
        JR L_PRINT_LINE_LCD         ; Loop
DONE_PRINT_LINE_LCD:                ; Finish by writing a NL to terminal
        LD A, NEWLINE
        OUT (LCD_PORT), A
        POP IX
        POP AF
        RET

;**************** Subroutine: PRINT_CHAR_LCD ***************
;*** A: Input - character to output
;*** Writes to LCD_PORT
;***********************************************************
PRINT_CHAR_LCD:
       ; PUSH AF
        ;CP HASH
        ;JR NZ, LCD_EMIT
        ;LD A, NEWLINE
;LCD_EMIT:
        OUT (LCD_PORT), A
        ;POP AF
        RET

;**************** TASK1: ROTATE_LIGHTS ********************
;*** Maintains current LED status
;*** Shifts the ON LED one place left with carry on each call
;*** Disable interrupts before calling
;*** Preserves all registers
;*** Randomly sets/clears the 8 LEDs
;***********************************************************
ALLLEDSON       EQU     0x00
ALLLEDSOFF      EQU     0xFF
LED0ON          EQU     0xFE
LEDSTATE:       DB      LED0ON ; Initially all off

TASK1:
        DI
        LD A,(LIGHT_DUE)
        OR A
        JR Z,TASK1_IDLE
        XOR A
        LD (LIGHT_DUE),A
        EI
        CALL ROTATE_LIGHTS
        JR TASK1

TASK1_IDLE:
        ; Yield directly to TASK0 without acknowledging a timer tick.
        LD A,(RX_DESC+3)
        OR A
        JR Z,LIGHT_SLEEP
        LD A,1
        LD (BORROWED),A
        CALL SWAP_CONTEXT
        JR TASK1
LIGHT_SLEEP:
        EI
        HALT
        JR TASK1

ROTATE_LIGHTS:
        PUSH AF
        ; Set the state byte before sending to STATUSLEDS_PORT
        ; Shift
        LD A, (LEDSTATE)
        ; Rorate one LED left
        RLCA
        OUT (STATUSLEDS_PORT), A
        LD (LEDSTATE), A  ; Save current LED state
        NOP
        NOP
        NOP
        NOP
        NOP
        POP AF
        RET

;**************** Messages *********************************
;*** Each string terminated by NULL ************************
;***********************************************************
LED_STATUS_CHANGED_MSG:         DB "Status LEDs have changed.", 0
INTA_RCVD_MSG:                  DB "External interrupt A received.", 0
INTB_RCVD_MSG:                  DB "External interrupt B received.", 0
SWITCH_EVENT_MSG:               DB "Detected a switch state change.", 0
BUTTON_EVENT_MSG:               DB "Detected a button state change.", 0
KEYPAD_EVENT_MSG:               DB "Received keypad event.", 0
KEYPAD_INVALID_CMD_MSG:         DB "Invalid command", 0
TIMER_EVENT_MSG:                DB "Timer event.", 0

; Ready and free queues hold record addresses, never copies of the text.
IQDESC:         DEFS 6
INPUT_QUEUE:    DEFS 2 * IQSIZE
FREEDESC:       DEFS 6
FREE_QUEUE:     DEFS 2 * IQSIZE
KEYPAD_DROPS:   DB 0
; Source port + space for a future terminal line and EOS.
RECORD_SIZE     EQU 1 + INBUFFER_TERMINAL_SIZE + 1
STRING_HEAP:    DEFS RECORD_SIZE * IQSIZE

INCLUDE "fifo_reentrant.asm"

; Only the guest interprets command names. Add a token, a match and a
; handler here to extend the monitor. Handlers RET to CLEAR_COMMAND.
RTC_CONTROL EQU 10
RTC_DATA    EQU 11
RTC_WIDTH   EQU 19              ; YYYY-MM-DD HH:MM:SS

DISPATCH_COMMAND:
        LD DE,HELP_NAME
        CALL MATCH_COMMAND
        JR Z,SHOW_HELP
        LD DE,TIME_NAME
        CALL MATCH_COMMAND
        JR Z,SHOW_TIME
        LD DE,SET_NAME
        CALL MATCH_COMMAND
        JR Z,SET_TIME
        LD IX,UNKNOWN_MSG
        JP PRINT_LINE

; Z means exact token match up to space or EOS. HL points at delimiter.
MATCH_COMMAND:
        LD HL,INBUFFER_TERMINAL+1
MATCH_NEXT:
        LD A,(DE)
        OR A
        JR Z,MATCH_END
        CP (HL)
        RET NZ
        INC HL
        INC DE
        JR MATCH_NEXT
MATCH_END:
        LD A,(HL)
        OR A
        RET Z
        CP SPACE
        RET

SHOW_HELP:
        LD A,(HL)
        OR A
        JR NZ,BAD_SYNTAX
        LD IX,HELP_MSG
        JP PRINT_LINE

SHOW_TIME:
        LD A,(HL)
        OR A
        JR NZ,BAD_SYNTAX
        LD A,1                  ; latch once, even across midnight
        OUT (RTC_CONTROL),A
        IN A,(RTC_CONTROL)
        OR A
        JR Z,CLOCK_UNSET
        CP 1
        JR NZ,CLOCK_ERROR
        LD B,RTC_WIDTH
READ_TIMESTAMP:
        IN A,(RTC_DATA)
        OUT (TERMINAL_PORT),A
        DJNZ READ_TIMESTAMP
        JP LINE_FEED

SET_TIME:
        LD A,(HL)
        CP SPACE
        JR NZ,BAD_SYNTAX
        LD A,(TERM_LEN)
        CP 9+RTC_WIDTH          ; '#SETTIME ' and exactly 19 bytes
        JR NZ,BAD_SYNTAX
        LD A,2                  ; stage without changing the live time
        OUT (RTC_CONTROL),A
        LD B,RTC_WIDTH
WRITE_TIMESTAMP:
        INC HL
        LD A,(HL)
        OUT (RTC_DATA),A
        DJNZ WRITE_TIMESTAMP
        LD A,3                  ; device validates before committing
        OUT (RTC_CONTROL),A
        IN A,(RTC_CONTROL)
        CP 2
        JR Z,BAD_SYNTAX
        CP 3
        JR Z,HOST_CLOCK
        CP 1
        JR NZ,CLOCK_ERROR
        LD IX,SET_MSG
        JP PRINT_LINE

BAD_SYNTAX:
        LD IX,SYNTAX_MSG
        JP PRINT_LINE
CLOCK_UNSET:
        LD IX,UNSET_MSG
        JP PRINT_LINE
HOST_CLOCK:
        LD IX,HOST_MSG
        JP PRINT_LINE
CLOCK_ERROR:
        LD IX,ERROR_MSG
        JP PRINT_LINE

HELP_NAME:   DB "HELP",0
TIME_NAME:   DB "TIME",0
SET_NAME:    DB "SETTIME",0
HELP_MSG:    DB "#HELP  #TIME  #SETTIME YYYY-MM-DD HH:MM:SS",0
UNKNOWN_MSG: DB "Unknown command. Try #HELP",0
SYNTAX_MSG:  DB "Invalid arguments or date/time. Try #HELP",0
UNSET_MSG:   DB "Clock unset. Use #SETTIME",0
HOST_MSG:    DB "Host clock is read-only",0
ERROR_MSG:   DB "Clock error",0
SET_MSG:     DB "Clock set",0
