//go:build !purego

#include "textflag.h"

// func diffCountAsm(a, b *uint32, n int) int
TEXT ·diffCountAsm(SB), NOSPLIT, $0-32
	MOVD a+0(FP), R0
	MOVD b+8(FP), R1
	MOVD n+16(FP), R2
	MOVD R2, R3
	// V16 and V17 gather -1 for every equal pair.
	VEOR V16.B16, V16.B16, V16.B16
	VEOR V17.B16, V17.B16, V17.B16
loop16:
	CMP  $16, R3
	BLT  sum
	VLD1.P 64(R0), [V0.S4, V1.S4, V2.S4, V3.S4]
	VLD1.P 64(R1), [V4.S4, V5.S4, V6.S4, V7.S4]
	VCMEQ V0.S4, V4.S4, V0.S4
	VCMEQ V1.S4, V5.S4, V1.S4
	VCMEQ V2.S4, V6.S4, V2.S4
	VCMEQ V3.S4, V7.S4, V3.S4
	VADD V0.S4, V1.S4, V0.S4
	VADD V2.S4, V3.S4, V2.S4
	VADD V0.S4, V16.S4, V16.S4
	VADD V2.S4, V17.S4, V17.S4
	SUB  $16, R3
	B    loop16
sum:
	VADD V16.S4, V17.S4, V16.S4
	VADDV V16.S4, V16
	VMOV V16.S[0], R4
	SXTW R4, R4
	ADD  R4, R2, R2 // n minus the equal pairs so far
tail:
	CBZ  R3, done
	MOVWU.P 4(R0), R5
	MOVWU.P 4(R1), R6
	CMPW R5, R6
	CSET EQ, R7
	SUB  R7, R2, R2
	SUB  $1, R3
	B    tail
done:
	MOVD R2, ret+24(FP)
	RET

// func expandAsm(dst, src, table *uint32, n int)
//
// Interface images are mostly flat, so groups of eight equal numbers take one
// lookup; anything else takes eight.
TEXT ·expandAsm(SB), NOSPLIT, $0-32
	MOVD dst+0(FP), R0
	MOVD src+8(FP), R1
	MOVD table+16(FP), R2
	MOVD n+24(FP), R3
loop8:
	CMP  $8, R3
	BLT  tail
	LDP.P 16(R1), (R4, R5)
	LDP.P 16(R1), (R6, R7)
	SUB  $8, R3
	EOR  R4@>32, R4, R8
	EOR  R4, R5, R9
	EOR  R4, R6, R10
	EOR  R4, R7, R11
	ORR  R9, R8, R8
	ORR  R11, R10, R10
	ORR  R10, R8, R8
	CBNZ R8, mixed
	MOVWU R4, R4
	MOVWU (R2)(R4<<2), R4
	VDUP R4, V0.S4
	VMOV V0.B16, V1.B16
	VST1.P [V0.S4, V1.S4], 32(R0)
	B    loop8
mixed:
	MOVWU R4, R8
	LSR  $32, R4, R4
	MOVWU R5, R9
	LSR  $32, R5, R5
	MOVWU R6, R10
	LSR  $32, R6, R6
	MOVWU R7, R11
	LSR  $32, R7, R7
	MOVWU (R2)(R8<<2), R8
	MOVWU (R2)(R4<<2), R4
	MOVWU (R2)(R9<<2), R9
	MOVWU (R2)(R5<<2), R5
	MOVWU (R2)(R10<<2), R10
	MOVWU (R2)(R6<<2), R6
	MOVWU (R2)(R11<<2), R11
	MOVWU (R2)(R7<<2), R7
	ORR  R4<<32, R8, R8
	ORR  R5<<32, R9, R9
	ORR  R6<<32, R10, R10
	ORR  R7<<32, R11, R11
	STP.P (R8, R9), 16(R0)
	STP.P (R10, R11), 16(R0)
	B    loop8
tail:
	CBZ  R3, done
	MOVWU.P 4(R1), R4
	MOVWU (R2)(R4<<2), R4
	MOVW.P R4, 4(R0)
	SUB  $1, R3
	B    tail
done:
	RET
