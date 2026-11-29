//go:build arm64 && !noasm

#include "textflag.h"

#define FADD4(m, n, d) WORD $(0x4E20D400 | ((m) << 16) | ((n) << 5) | (d))
#define FSUB4(m, n, d) WORD $(0x4EA0D400 | ((m) << 16) | ((n) << 5) | (d))
#define FMUL4(m, n, d) WORD $(0x6E20DC00 | ((m) << 16) | ((n) << 5) | (d))
#define FNEG4(n, d)    WORD $(0x6EA0F800 | ((n) << 5) | (d))
#define FCMGTZ4(n, d)  WORD $(0x4EA0C800 | ((n) << 5) | (d))
#define BSL16(m, n, d) WORD $(0x6E601C00 | ((m) << 16) | ((n) << 5) | (d))

// func mdctStageNEON(x1, x2, t0, t1 *float32, n int)
TEXT ·mdctStageNEON(SB), NOSPLIT, $0-40
	MOVD x1+0(FP), R0
	MOVD x2+8(FP), R1
	MOVD t0+16(FP), R2
	MOVD t1+24(FP), R3
	MOVD n+32(FP), R4

stage:
	VLD1   (R0), [V0.S4]
	VLD1   (R1), [V1.S4]
	VLD1.P 16(R2), [V2.S4]
	VLD1.P 16(R3), [V3.S4]
	FSUB4(1, 0, 4)
	FADD4(1, 0, 0)
	FMUL4(2, 4, 5)
	VREV64 V4.S4, V6.S4
	FMUL4(3, 6, 6)
	FADD4(6, 5, 5)
	VST1.P [V0.S4], 16(R0)
	VST1.P [V5.S4], 16(R1)
	SUBS   $4, R4
	BNE    stage
	RET

// func overlapAddNEON(pcm, p, wf, wr *float32, n int)
TEXT ·overlapAddNEON(SB), NOSPLIT, $0-40
	MOVD pcm+0(FP), R0
	MOVD p+8(FP), R1
	MOVD wf+16(FP), R2
	MOVD wr+24(FP), R3
	MOVD n+32(FP), R4

overlap:
	VLD1   (R0), [V0.S4]
	VLD1.P 16(R3), [V1.S4]
	VLD1.P 16(R1), [V2.S4]
	VLD1.P 16(R2), [V3.S4]
	FMUL4(1, 0, 0)
	FMUL4(3, 2, 2)
	FADD4(2, 0, 0)
	VST1.P [V0.S4], 16(R0)
	SUBS   $4, R4
	BNE    overlap
	RET

// func interleave2NEON(dst, a, b *float32, n int)
TEXT ·interleave2NEON(SB), NOSPLIT, $0-32
	MOVD dst+0(FP), R0
	MOVD a+8(FP), R1
	MOVD b+16(FP), R2
	MOVD n+24(FP), R3

interleave:
	VLD1.P 16(R1), [V0.S4]
	VLD1.P 16(R2), [V1.S4]
	VST2.P [V0.S4, V1.S4], 32(R0)
	SUBS   $4, R3
	BNE    interleave
	RET

// func mdctPreNEON(in, out1, out2, y1a, y2a, y1b, y2b *float32, n int)
TEXT ·mdctPreNEON(SB), NOSPLIT, $0-64
	MOVD in+0(FP), R0
	MOVD out1+8(FP), R1
	MOVD out2+16(FP), R2
	MOVD y1a+24(FP), R3
	MOVD y2a+32(FP), R4
	MOVD y1b+40(FP), R5
	MOVD y2b+48(FP), R6
	MOVD n+56(FP), R7
	MOVD $-16, R8

pre:
	VLD2.P 32(R0), [V0.S4, V1.S4]
	VLD1.P 16(R3), [V2.S4]
	VLD1.P 16(R4), [V3.S4]
	VREV64 V1.S4, V4.S4
	FMUL4(2, 4, 4)
	FMUL4(3, 1, 5)
	FADD4(5, 4, 4)
	VST1.P [V4.S4], 16(R1)
	VTRN1  V0.S4, V0.S4, V6.S4
	VEXT   $8, V6.B16, V6.B16, V6.B16
	VTRN2  V0.S4, V0.S4, V7.S4
	VEXT   $8, V7.B16, V7.B16, V7.B16
	VLD1.P 16(R5), [V2.S4]
	VLD1.P 16(R6), [V3.S4]
	FMUL4(2, 6, 6)
	FMUL4(3, 7, 7)
	FADD4(7, 6, 6)
	VST1   [V6.S4], (R2)
	ADD    R8, R2
	SUBS   $1, R7
	BNE    pre
	RET

// func mdctPostNEON(src, out1, out2, a, b *float32, n int)
TEXT ·mdctPostNEON(SB), NOSPLIT, $0-48
	MOVD src+0(FP), R0
	MOVD out1+8(FP), R1
	MOVD out2+16(FP), R2
	MOVD a+24(FP), R3
	MOVD b+32(FP), R4
	MOVD n+40(FP), R5
	MOVD $-16, R8

post:
	VLD2.P 32(R0), [V0.S4, V1.S4]
	VLD1.P 16(R3), [V2.S4]
	VLD1.P 16(R4), [V3.S4]
	FMUL4(2, 0, 4)
	FMUL4(3, 1, 5)
	FSUB4(5, 4, 4)
	VREV64 V4.S4, V4.S4
	VEXT   $8, V4.B16, V4.B16, V4.B16
	VST1   [V4.S4], (R1)
	ADD    R8, R1
	FMUL4(3, 0, 6)
	FMUL4(2, 1, 7)
	FADD4(7, 6, 6)
	FNEG4(6, 6)
	VST1.P [V6.S4], 16(R2)
	SUBS   $1, R5
	BNE    post
	RET

// func coupleNEON(pm, pa *float32, n int)
TEXT ·coupleNEON(SB), NOSPLIT, $0-24
	MOVD pm+0(FP), R0
	MOVD pa+8(FP), R1
	MOVD n+16(FP), R2

couple:
	VLD1 (R0), [V0.S4]
	VLD1 (R1), [V1.S4]
	FCMGTZ4(0, 2)
	FCMGTZ4(1, 3)
	VEOR V3.B16, V2.B16, V2.B16
	FADD4(1, 0, 4)
	FSUB4(1, 0, 5)
	BSL16(5, 4, 2)
	VORR V3.B16, V3.B16, V6.B16
	BSL16(2, 0, 6)
	BSL16(0, 2, 3)
	VST1.P [V6.S4], 16(R0)
	VST1.P [V3.S4], 16(R1)
	SUBS $4, R2
	BNE  couple
	RET

// func mdctFwdPreNEON(w2, a, b, t0, t1 *float32, mode, pairs int)
TEXT ·mdctFwdPreNEON(SB), NOSPLIT, $0-56
	MOVD w2+0(FP), R0
	MOVD a+8(FP), R1
	MOVD b+16(FP), R2
	MOVD t0+24(FP), R3
	MOVD t1+32(FP), R4
	MOVD mode+40(FP), R5
	MOVD pairs+48(FP), R6

fwdpre:
	VLD1   (R1), [V0.S4, V1.S4]
	SUB    $32, R1
	VUZP1  V1.S4, V0.S4, V0.S4
	VREV64 V0.S4, V0.S4
	VEXT   $8, V0.B16, V0.B16, V0.B16
	VLD2.P 32(R2), [V2.S4, V3.S4]
	CMP    $1, R5
	BEQ    fwdsub
	BGT    fwdneg
	FADD4(3, 0, 0)
	B      fwdtw

fwdsub:
	FSUB4(3, 0, 0)
	B      fwdtw

fwdneg:
	FNEG4(0, 0)
	FSUB4(3, 0, 0)

fwdtw:
	VLD1.P 16(R3), [V4.S4]
	VLD1.P 16(R4), [V5.S4]
	VREV64 V0.S4, V6.S4
	FMUL4(4, 0, 0)
	FMUL4(5, 6, 6)
	FADD4(6, 0, 0)
	VST1.P [V0.S4], 16(R0)
	SUBS   $1, R6
	BNE    fwdpre
	RET

// func mdctFwdPostNEON(out1, out2, w, te, to *float32, scale float32, n int)
TEXT ·mdctFwdPostNEON(SB), NOSPLIT, $0-56
	MOVD  out1+0(FP), R0
	MOVD  out2+8(FP), R1
	MOVD  w+16(FP), R2
	MOVD  te+24(FP), R3
	MOVD  to+32(FP), R4
	FMOVS scale+40(FP), F7
	VDUP  V7.S[0], V7.S4
	MOVD  n+48(FP), R5
	MOVD  $-16, R8

fwdpost:
	VLD2.P 32(R2), [V0.S4, V1.S4]
	VLD1.P 16(R3), [V2.S4]
	VLD1.P 16(R4), [V3.S4]
	FMUL4(2, 0, 5)
	FMUL4(3, 1, 6)
	FADD4(6, 5, 5)
	FMUL4(7, 5, 5)
	VST1.P [V5.S4], 16(R0)
	FMUL4(3, 0, 4)
	FMUL4(2, 1, 6)
	FSUB4(6, 4, 4)
	FMUL4(7, 4, 4)
	VREV64 V4.S4, V4.S4
	VEXT   $8, V4.B16, V4.B16, V4.B16
	VST1   [V4.S4], (R1)
	ADD    R8, R1
	SUBS   $1, R5
	BNE    fwdpost
	RET
