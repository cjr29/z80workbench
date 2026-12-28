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
TCB_STACK_TOP                   EQU 18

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
INPUTFLAG_TERMINAL: DB 0         ; 0: no input, non-zero: input
INPUTFLAG_KEYPAD:   DB 0         ; 0: no input, non-zero: input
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
        NOP
        DI    ; Own both buffers through flag test and reset
        LD A, (INPUTFLAG_KEYPAD)
        OR A
        CALL NZ, PROCESS_KEYPAD_LINE
        LD A, (INPUTFLAG_TERMINAL)
        OR A
        CALL NZ, PROCESS_TERMINAL_LINE
        ; Check if there is a Ready task in the queue and start it
        ; CALL fq_pop_di
        EI
        ;HALT
        NOP
        JP WAIT
;************** End MAIN SYSTEM MONITOR loop ***************

;************************************************************
;************************* KERNAL ***************************
;************************************************************

;******************* Interrupt Handler *********************
;***** TIMER
;***********************************************************
; Start Interrupt handler code
IHDLR_TIMER:
        ; IM2 has already pushed the interrupted PC.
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

        IN A,(TIMER_PORT)     ; acknowledge timer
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
        LD (LIGHT_DUE),A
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
        LD A,(INPUTFLAG_TERMINAL)
        OR A
        CALL NZ,PROCESS_TERMINAL_LINE
        CALL READ_LINE_TERMINAL      ; Read the characters from the terminal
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
        CALL PRINT_LINE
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
        CALL PRINT_LINE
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
        CALL PRINT_LINE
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
        ; A second interrupt can arrive before WAIT takes ownership.
        LD A,(INPUTFLAG_KEYPAD)
        OR A
        CALL NZ,PROCESS_KEYPAD_LINE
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
        LD A,1
        LD (INPUTFLAG_KEYPAD),A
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
        CALL PRINT_LINE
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
        CALL PRINT_LINE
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
@STACK:  DEFS 128,0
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
@STACK:  DEFS 128,0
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

;**************** Subroutine: READ_LINE ********************
;*** Reads chars from terminal buffer into INBUFFER
;*** Terminates string with EOS
;*** Max line size is 80 chars
;***********************************************************
READ_LINE_TERMINAL:
        PUSH AF
        PUSH IX
        PUSH BC
        LD   IX, INBUFFER_TERMINAL
        LD   B,0

read_char_term:
        IN   A,(TERMINAL_PORT)
        CP   NEWLINE         ; LF?
        JR   Z,got_lf        ; Don't store the LF

        LD   (IX+0),A        ; Store character
        INC  IX              ; Advance write pointer
        INC  B               ; Increase character count

        LD   A,B
        CP   INBUFFER_TERMINAL_SIZE
        JR   Z,buffer_full
        JR   read_char_term

got_lf:
        LD   (IX+0),EOS     ; Terminate string with EOS
        JR   done_read_line_term

buffer_full:
        IN A,(TERMINAL_PORT)
        CP NEWLINE
        JR NZ,buffer_full
        LD (IX+0),EOS

done_read_line_term:
        LD A, 0x01
        LD (INPUTFLAG_TERMINAL), A      ; Set flag we have data
        POP BC
        POP IX
        POP AF
        RET                  ; INBUFFER contains string terminated by EOS

; !!!TO BE IMPLEMENTED!!!
;**************** Subroutine: PROCESS_TERMINAL_LINE *****************
;*** Retrieves and tests terminal lines *********************
;*** If prefixed by '*', treats as Command
;*** Else, just echos the line to the terminal
;**********************************************************
PROCESS_TERMINAL_LINE:
        ; Test for monitor command, if so, call monitor handler
        ; otherwise no need to do anything
        PUSH AF
        PUSH IX
        PUSH BC
        LD IX, INBUFFER_TERMINAL
        LD A, (IX+0) ; Get first character from input buffer
        ; Check for command (TBD)
        ; Consider implementing a jump table with RST p instructions
        ; to vector to a Command service routine
        ; Just echo for now !!!!!!!!!!!

PROCESS_TERMINAL_LINE_DONE:
        LD IX, INBUFFER_TERMINAL
        CALL PRINT_LINE             ; print to virtual terminal
        XOR A
        LD (INPUTFLAG_TERMINAL),A
        POP BC
        POP IX
        POP AF
        RET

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


; !!!TO BE IMPLEMENTED!!!
;**************** Subroutine: PROCESS_KEYPAD_LINE *****************
;*** Retrieves and tests keypad lines *********************
;*** If prefixed by '*', treats as Command
;*** Else, just echos the line to the terminal
;**********************************************************
PROCESS_KEYPAD_LINE:
        ; Test for monitor command, if so, call monitor handler
        ; otherwise no need to do anything
        PUSH AF
        PUSH HL
        PUSH IX
        LD IX,INBUFFER_KEYPAD
        CALL PRINT_LINE             ; print to virtual terminal
        CALL PRINT_LINE_LCD         ; print to CPU1 LCD
        ; Reset buffer for next input line
        LD HL,INBUFFER_KEYPAD
        LD (INBUFFER_KEYPAD_CHAR_PTR),HL
        LD (HL),0
        XOR A
        LD (INPUTFLAG_KEYPAD),A
        POP IX
        POP HL
        POP AF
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

; !!!TO BE IMPLEMENTED!!!
;**************** Subroutine: PUSH_INPUT *******************
;*** Pushes address on input queue
;*** IY = Address to be pushed
;***********************************************************

; !!!TO BE IMPLEMENTED!!!
;**************** Subroutine: POP_INPUT ********************
;*** Pops address off input queue
;*** IY = returned address
;***********************************************************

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
        EI
        ;HALT
        NOP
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

; !!!TO BE IMPLEMENTED!!!
;**************** Input Queue ******************************
;*** Contains 2-byte pointers to the line in the Heap
;*** Queue grows low to high
;*** Subroutines manage pushing and popping
;*** addresses from the queue
;*** Limited to 10 lines (2-byte addresses)
;***********************************************************
IQPTR:          DW      INPUT_QUEUE     ; Initialized to point to input queue
IQCNT:          DB      0               ; Count of items in queue
IQDESC:         DEFS    6
INPUT_QUEUE:    DEFS    2 * IQSIZE      ; limit to 10 addresses

; !!!TO BE IMPLEMENTED!!!
;**************** String Heap ******************************
;*** All strings are terminated by EOS
;*** Heap grows continuously
;*** Strings are all 80 chars + EOS
;*** Used for queuing input lines from terminal
;*** The heap is sized to 10 items max
;***********************************************************
STRING_HEAP: DEFS (INBUFFER_TERMINAL_SIZE + 1) * IQSIZE


INCLUDE "fifo_reentrant.asm"