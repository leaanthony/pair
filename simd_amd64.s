//go:build !purego

#include "textflag.h"

// Only SSE2 is used, which every amd64 processor has.

// func diffCountAsm(a, b *uint32, n int) int
TEXT ·diffCountAsm(SB), NOSPLIT, $0-32
	MOVQ a+0(FP), SI
	MOVQ b+8(FP), DI
	MOVQ n+16(FP), CX
	MOVQ CX, AX
	// X8 gathers -1 for every equal pair.
	PXOR X8, X8
loop16:
	CMPQ CX, $16
	JLT  sum
	MOVOU 0(SI), X0
	MOVOU 16(SI), X1
	MOVOU 32(SI), X2
	MOVOU 48(SI), X3
	MOVOU 0(DI), X4
	MOVOU 16(DI), X5
	MOVOU 32(DI), X6
	MOVOU 48(DI), X7
	PCMPEQL X4, X0
	PCMPEQL X5, X1
	PCMPEQL X6, X2
	PCMPEQL X7, X3
	PADDL X1, X0
	PADDL X3, X2
	PADDL X2, X0
	PADDL X0, X8
	ADDQ $64, SI
	ADDQ $64, DI
	SUBQ $16, CX
	JMP  loop16
sum:
	PSHUFD $0x4E, X8, X0
	PADDL X0, X8
	PSHUFD $0xB1, X8, X0
	PADDL X0, X8
	MOVL X8, DX
	MOVLQSX DX, DX
	ADDQ DX, AX
tail:
	TESTQ CX, CX
	JZ   done
	MOVL (SI), R8
	XORL DX, DX
	CMPL R8, (DI)
	SETEQ DL
	SUBQ DX, AX
	ADDQ $4, SI
	ADDQ $4, DI
	DECQ CX
	JMP  tail
done:
	MOVQ AX, ret+24(FP)
	RET

// func expandAsm(dst, src, table *uint32, n int)
TEXT ·expandAsm(SB), NOSPLIT, $0-32
	MOVQ dst+0(FP), DI
	MOVQ src+8(FP), SI
	MOVQ table+16(FP), BX
	MOVQ n+24(FP), CX
loop8:
	CMPQ CX, $8
	JLT  tail
	MOVOU 0(SI), X0
	MOVOU 16(SI), X1
	PSHUFD $0, X0, X2
	PCMPEQL X2, X0
	PCMPEQL X2, X1
	PAND X1, X0
	PMOVMSKB X0, AX
	MOVL (SI), R8
	CMPL AX, $0xFFFF
	JNE  mixed
	MOVL (BX)(R8*4), R8
	MOVL R8, X0
	PSHUFD $0, X0, X0
	MOVOU X0, 0(DI)
	MOVOU X0, 16(DI)
	JMP  next
mixed:
	MOVL 4(SI), R9
	MOVL 8(SI), R10
	MOVL 12(SI), R11
	MOVL (BX)(R8*4), R8
	MOVL (BX)(R9*4), R9
	MOVL (BX)(R10*4), R10
	MOVL (BX)(R11*4), R11
	MOVL R8, 0(DI)
	MOVL R9, 4(DI)
	MOVL R10, 8(DI)
	MOVL R11, 12(DI)
	MOVL 16(SI), R8
	MOVL 20(SI), R9
	MOVL 24(SI), R10
	MOVL 28(SI), R11
	MOVL (BX)(R8*4), R8
	MOVL (BX)(R9*4), R9
	MOVL (BX)(R10*4), R10
	MOVL (BX)(R11*4), R11
	MOVL R8, 16(DI)
	MOVL R9, 20(DI)
	MOVL R10, 24(DI)
	MOVL R11, 28(DI)
next:
	ADDQ $32, SI
	ADDQ $32, DI
	SUBQ $8, CX
	JMP  loop8
tail:
	TESTQ CX, CX
	JZ   done
	MOVL (SI), R8
	MOVL (BX)(R8*4), R8
	MOVL R8, (DI)
	ADDQ $4, SI
	ADDQ $4, DI
	DECQ CX
	JMP  tail
done:
	RET
