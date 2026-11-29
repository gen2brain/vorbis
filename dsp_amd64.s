//go:build amd64 && !noasm

#include "textflag.h"

// func mdctStageSSE(x1, x2, t0, t1 *float32, n int)
TEXT ·mdctStageSSE(SB), NOSPLIT, $0-40
	MOVQ x1+0(FP), DI
	MOVQ x2+8(FP), SI
	MOVQ t0+16(FP), AX
	MOVQ t1+24(FP), BX
	MOVQ n+32(FP), CX

stage:
	MOVUPS (DI), X0
	MOVUPS (SI), X1
	MOVAPS X0, X2
	SUBPS  X1, X2
	ADDPS  X1, X0
	MOVUPS X0, (DI)
	MOVAPS X2, X3
	SHUFPS $0xB1, X3, X3
	MOVUPS (AX), X4
	MULPS  X4, X2
	MOVUPS (BX), X5
	MULPS  X5, X3
	ADDPS  X3, X2
	MOVUPS X2, (SI)
	ADDQ   $16, DI
	ADDQ   $16, SI
	ADDQ   $16, AX
	ADDQ   $16, BX
	SUBQ   $4, CX
	JNZ    stage
	RET

// func overlapAddSSE(pcm, p, wf, wr *float32, n int)
TEXT ·overlapAddSSE(SB), NOSPLIT, $0-40
	MOVQ pcm+0(FP), DI
	MOVQ p+8(FP), SI
	MOVQ wf+16(FP), AX
	MOVQ wr+24(FP), BX
	MOVQ n+32(FP), CX

overlap:
	MOVUPS (DI), X0
	MOVUPS (BX), X1
	MULPS  X1, X0
	MOVUPS (SI), X2
	MOVUPS (AX), X3
	MULPS  X3, X2
	ADDPS  X2, X0
	MOVUPS X0, (DI)
	ADDQ   $16, DI
	ADDQ   $16, SI
	ADDQ   $16, AX
	ADDQ   $16, BX
	SUBQ   $4, CX
	JNZ    overlap
	RET

// func interleave2SSE(dst, a, b *float32, n int)
TEXT ·interleave2SSE(SB), NOSPLIT, $0-32
	MOVQ dst+0(FP), DI
	MOVQ a+8(FP), SI
	MOVQ b+16(FP), AX
	MOVQ n+24(FP), CX

interleave:
	MOVUPS   (SI), X0
	MOVUPS   (AX), X1
	MOVAPS   X0, X2
	UNPCKLPS X1, X0
	UNPCKHPS X1, X2
	MOVUPS   X0, (DI)
	MOVUPS   X2, 16(DI)
	ADDQ     $32, DI
	ADDQ     $16, SI
	ADDQ     $16, AX
	SUBQ     $4, CX
	JNZ      interleave
	RET

// func mdctPreSSE(in, out1, out2, y1a, y2a, y1b, y2b *float32, n int)
TEXT ·mdctPreSSE(SB), NOSPLIT, $0-64
	MOVQ in+0(FP), DI
	MOVQ out1+8(FP), SI
	MOVQ out2+16(FP), DX
	MOVQ y1a+24(FP), R8
	MOVQ y2a+32(FP), R9
	MOVQ y1b+40(FP), R10
	MOVQ y2b+48(FP), R11
	MOVQ n+56(FP), CX

pre:
	MOVUPS (DI), X0
	MOVUPS 16(DI), X1
	MOVAPS X0, X2
	SHUFPS $0x88, X1, X2
	SHUFPS $0xDD, X1, X0
	MOVAPS X0, X3
	SHUFPS $0xB1, X3, X3
	MOVUPS (R8), X4
	MULPS  X4, X3
	MOVUPS (R9), X5
	MULPS  X0, X5
	ADDPS  X5, X3
	MOVUPS X3, (SI)
	MOVAPS X2, X6
	SHUFPS $0x0A, X6, X6
	MOVAPS X2, X7
	SHUFPS $0x5F, X7, X7
	MOVUPS (R10), X8
	MULPS  X8, X6
	MOVUPS (R11), X9
	MULPS  X9, X7
	ADDPS  X7, X6
	MOVUPS X6, (DX)
	ADDQ   $32, DI
	ADDQ   $16, SI
	SUBQ   $16, DX
	ADDQ   $16, R8
	ADDQ   $16, R9
	ADDQ   $16, R10
	ADDQ   $16, R11
	DECQ   CX
	JNZ    pre
	RET

// func mdctPostSSE(src, out1, out2, a, b *float32, n int)
TEXT ·mdctPostSSE(SB), NOSPLIT, $0-48
	MOVQ src+0(FP), DI
	MOVQ out1+8(FP), SI
	MOVQ out2+16(FP), DX
	MOVQ a+24(FP), R8
	MOVQ b+32(FP), R9
	MOVQ n+40(FP), CX
	PCMPEQL X15, X15
	PSLLL   $31, X15

post:
	MOVUPS (DI), X0
	MOVUPS 16(DI), X1
	MOVAPS X0, X2
	SHUFPS $0x88, X1, X2
	SHUFPS $0xDD, X1, X0
	MOVUPS (R8), X3
	MOVUPS (R9), X4
	MOVAPS X2, X6
	MULPS  X3, X6
	MOVAPS X0, X7
	MULPS  X4, X7
	SUBPS  X7, X6
	SHUFPS $0x1B, X6, X6
	MOVUPS X6, (SI)
	MULPS  X4, X2
	MULPS  X3, X0
	ADDPS  X0, X2
	XORPS  X15, X2
	MOVUPS X2, (DX)
	ADDQ   $32, DI
	SUBQ   $16, SI
	ADDQ   $16, DX
	ADDQ   $16, R8
	ADDQ   $16, R9
	DECQ   CX
	JNZ    post
	RET

// func coupleSSE(pm, pa *float32, n int)
TEXT ·coupleSSE(SB), NOSPLIT, $0-24
	MOVQ  pm+0(FP), DI
	MOVQ  pa+8(FP), SI
	MOVQ  n+16(FP), CX
	XORPS X7, X7

couple:
	MOVUPS (DI), X0
	MOVUPS (SI), X1
	MOVAPS X7, X2
	CMPPS  X0, X2, $1
	MOVAPS X7, X3
	CMPPS  X1, X3, $1
	XORPS  X3, X2
	MOVAPS X0, X4
	ADDPS  X1, X4
	MOVAPS X0, X5
	SUBPS  X1, X5
	ANDPS  X2, X4
	ANDNPS X5, X2
	ORPS   X4, X2
	MOVAPS X3, X5
	ANDPS  X0, X5
	MOVAPS X3, X6
	ANDNPS X2, X6
	ORPS   X6, X5
	MOVAPS X3, X6
	ANDPS  X2, X6
	ANDNPS X0, X3
	ORPS   X6, X3
	MOVUPS X5, (DI)
	MOVUPS X3, (SI)
	ADDQ   $16, DI
	ADDQ   $16, SI
	SUBQ   $4, CX
	JNZ    couple
	RET

#define FWDLOAD \
	MOVUPS (SI), X0      \
	MOVUPS 16(SI), X1    \
	SHUFPS $0x88, X1, X0 \
	SHUFPS $0x1B, X0, X0 \
	MOVUPS (DX), X2      \
	MOVUPS 16(DX), X3    \
	SHUFPS $0xDD, X3, X2

#define FWDSTORE \
	MOVAPS X0, X3        \
	SHUFPS $0xB1, X3, X3 \
	MOVUPS (R8), X4      \
	MULPS  X4, X0        \
	MOVUPS (R9), X5      \
	MULPS  X5, X3        \
	ADDPS  X3, X0        \
	MOVUPS X0, (DI)      \
	ADDQ   $16, DI       \
	SUBQ   $32, SI       \
	ADDQ   $32, DX       \
	ADDQ   $16, R8       \
	ADDQ   $16, R9

// func mdctFwdPreSSE(w2, a, b, t0, t1 *float32, mode, pairs int)
TEXT ·mdctFwdPreSSE(SB), NOSPLIT, $0-56
	MOVQ w2+0(FP), DI
	MOVQ a+8(FP), SI
	MOVQ b+16(FP), DX
	MOVQ t0+24(FP), R8
	MOVQ t1+32(FP), R9
	MOVQ mode+40(FP), AX
	MOVQ pairs+48(FP), CX
	CMPQ AX, $1
	JEQ  fwdsub
	JGT  fwdneg

fwdadd:
	FWDLOAD
	ADDPS X2, X0
	FWDSTORE
	DECQ  CX
	JNZ   fwdadd
	RET

fwdsub:
	FWDLOAD
	SUBPS X2, X0
	FWDSTORE
	DECQ  CX
	JNZ   fwdsub
	RET

fwdneg:
	PCMPEQL X15, X15
	PSLLL   $31, X15

fwdnegloop:
	FWDLOAD
	XORPS X15, X0
	SUBPS X2, X0
	FWDSTORE
	DECQ  CX
	JNZ   fwdnegloop
	RET

// func mdctFwdPostSSE(out1, out2, w, te, to *float32, scale float32, n int)
TEXT ·mdctFwdPostSSE(SB), NOSPLIT, $0-56
	MOVQ   out1+0(FP), DI
	MOVQ   out2+8(FP), SI
	MOVQ   w+16(FP), DX
	MOVQ   te+24(FP), R8
	MOVQ   to+32(FP), R9
	MOVSS  scale+40(FP), X7
	SHUFPS $0x00, X7, X7
	MOVQ   n+48(FP), CX

fwdpost:
	MOVUPS (DX), X0
	MOVUPS 16(DX), X1
	MOVAPS X0, X2
	SHUFPS $0x88, X1, X2
	SHUFPS $0xDD, X1, X0
	MOVUPS (R8), X3
	MOVUPS (R9), X4
	MOVAPS X2, X5
	MULPS  X3, X5
	MOVAPS X0, X6
	MULPS  X4, X6
	ADDPS  X6, X5
	MULPS  X7, X5
	MOVUPS X5, (DI)
	MULPS  X4, X2
	MULPS  X3, X0
	SUBPS  X0, X2
	MULPS  X7, X2
	SHUFPS $0x1B, X2, X2
	MOVUPS X2, (SI)
	ADDQ   $16, DI
	SUBQ   $16, SI
	ADDQ   $32, DX
	ADDQ   $16, R8
	ADDQ   $16, R9
	DECQ   CX
	JNZ    fwdpost
	RET
