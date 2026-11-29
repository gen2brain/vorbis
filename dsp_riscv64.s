//go:build riscv64 && riscv64.rva23u64 && go1.26 && !noasm

#include "textflag.h"

// func mdctStageRVV(x1, x2, t0, t1 *float32, n int)
TEXT ·mdctStageRVV(SB), NOSPLIT, $0-40
	MOV  x1+0(FP), X10
	MOV  x2+8(FP), X11
	MOV  t0+16(FP), X12
	MOV  t1+24(FP), X13
	MOV  n+32(FP), X14
	SRLI $1, X14
	MOV  $8, X7

stage:
	VSETVLI    X14, E32, M1, TA, MA, X5
	VLSEG2E32V (X10), V0
	VLSEG2E32V (X11), V2
	VLSE32V    (X12), X7, V8
	VLSE32V    (X13), X7, V9
	VFSUBVV    V2, V0, V4
	VFSUBVV    V3, V1, V5
	VFADDVV    V2, V0, V6
	VFADDVV    V3, V1, V7
	VFMULVV    V8, V4, V10
	VFMULVV    V9, V5, V11
	VFADDVV    V11, V10, V16
	VFMULVV    V8, V5, V12
	VFMULVV    V9, V4, V13
	VFSUBVV    V13, V12, V17
	VSSEG2E32V V6, (X10)
	VSSEG2E32V V16, (X11)
	SLLI       $3, X5, X6
	ADD        X6, X10
	ADD        X6, X11
	ADD        X6, X12
	ADD        X6, X13
	SUB        X5, X14
	BNEZ       X14, stage
	RET

// func overlapAddRVV(pcm, p, wf, wr *float32, n int)
TEXT ·overlapAddRVV(SB), NOSPLIT, $0-40
	MOV pcm+0(FP), X10
	MOV p+8(FP), X11
	MOV wf+16(FP), X12
	MOV wr+24(FP), X13
	MOV n+32(FP), X14

overlap:
	VSETVLI X14, E32, M4, TA, MA, X5
	VLE32V  (X10), V0
	VLE32V  (X13), V4
	VLE32V  (X11), V8
	VLE32V  (X12), V12
	VFMULVV V4, V0, V0
	VFMULVV V12, V8, V8
	VFADDVV V8, V0, V0
	VSE32V  V0, (X10)
	SLLI    $2, X5, X6
	ADD     X6, X10
	ADD     X6, X11
	ADD     X6, X12
	ADD     X6, X13
	SUB     X5, X14
	BNEZ    X14, overlap
	RET

// func interleave2RVV(dst, a, b *float32, n int)
TEXT ·interleave2RVV(SB), NOSPLIT, $0-32
	MOV dst+0(FP), X10
	MOV a+8(FP), X11
	MOV b+16(FP), X12
	MOV n+24(FP), X13

interleave:
	VSETVLI    X13, E32, M4, TA, MA, X5
	VLE32V     (X11), V0
	VLE32V     (X12), V4
	VSSEG2E32V V0, (X10)
	SLLI       $2, X5, X6
	ADD        X6, X11
	ADD        X6, X12
	ADD        X6, X10
	ADD        X6, X10
	SUB        X5, X13
	BNEZ       X13, interleave
	RET

// func mdctPreRVV(in, out1, out2, y1a, y2a, y1b, y2b *float32, n int)
TEXT ·mdctPreRVV(SB), NOSPLIT, $0-64
	MOV in+0(FP), X10
	MOV out1+8(FP), X11
	MOV out2+16(FP), X12
	MOV y1a+24(FP), X13
	MOV y2a+32(FP), X14
	MOV y1b+40(FP), X15
	MOV y2b+48(FP), X16
	MOV n+56(FP), X17
	MOV $-16, X18

pre:
	VSETVLI     X17, E32, M1, TA, MA, X5
	VLSEG8E32V  (X10), V0
	VLSEG4E32V  (X13), V8
	VLSEG4E32V  (X14), V12
	VFMULVV     V8, V3, V16
	VFMULVV     V12, V1, V20
	VFADDVV     V20, V16, V16
	VFMULVV     V9, V1, V17
	VFMULVV     V13, V3, V20
	VFADDVV     V20, V17, V17
	VFMULVV     V10, V7, V18
	VFMULVV     V14, V5, V20
	VFADDVV     V20, V18, V18
	VFMULVV     V11, V5, V19
	VFMULVV     V15, V7, V20
	VFADDVV     V20, V19, V19
	VSSEG4E32V  V16, (X11)
	VLSEG4E32V  (X15), V8
	VLSEG4E32V  (X16), V12
	VFMULVV     V8, V4, V24
	VFMULVV     V12, V6, V20
	VFADDVV     V20, V24, V24
	VFMULVV     V9, V4, V25
	VFMULVV     V13, V6, V20
	VFADDVV     V20, V25, V25
	VFMULVV     V10, V0, V26
	VFMULVV     V14, V2, V20
	VFADDVV     V20, V26, V26
	VFMULVV     V11, V0, V27
	VFMULVV     V15, V2, V20
	VFADDVV     V20, V27, V27
	VSSSEG4E32V V24, X18, (X12)
	SLLI        $4, X5, X6
	ADD         X6, X10
	ADD         X6, X10
	ADD         X6, X11
	SUB         X6, X12
	ADD         X6, X13
	ADD         X6, X14
	ADD         X6, X15
	ADD         X6, X16
	SUB         X5, X17
	BNEZ        X17, pre
	RET

// func mdctPostRVV(src, out1, out2, a, b *float32, n int)
TEXT ·mdctPostRVV(SB), NOSPLIT, $0-48
	MOV src+0(FP), X10
	MOV out1+8(FP), X11
	MOV out2+16(FP), X12
	MOV a+24(FP), X13
	MOV b+32(FP), X14
	MOV n+40(FP), X15
	MOV $-16, X18

post:
	VSETVLI     X15, E32, M1, TA, MA, X5
	VLSEG8E32V  (X10), V0
	VLSEG4E32V  (X13), V8
	VLSEG4E32V  (X14), V12
	VFMULVV     V8, V0, V19
	VFMULVV     V12, V1, V20
	VFSUBVV     V20, V19, V19
	VFMULVV     V9, V2, V18
	VFMULVV     V13, V3, V20
	VFSUBVV     V20, V18, V18
	VFMULVV     V10, V4, V17
	VFMULVV     V14, V5, V20
	VFSUBVV     V20, V17, V17
	VFMULVV     V11, V6, V16
	VFMULVV     V15, V7, V20
	VFSUBVV     V20, V16, V16
	VSSSEG4E32V V16, X18, (X11)
	VFMULVV     V12, V0, V24
	VFMULVV     V8, V1, V20
	VFADDVV     V20, V24, V24
	VFSGNJNVV   V24, V24, V24
	VFMULVV     V13, V2, V25
	VFMULVV     V9, V3, V20
	VFADDVV     V20, V25, V25
	VFSGNJNVV   V25, V25, V25
	VFMULVV     V14, V4, V26
	VFMULVV     V10, V5, V20
	VFADDVV     V20, V26, V26
	VFSGNJNVV   V26, V26, V26
	VFMULVV     V15, V6, V27
	VFMULVV     V11, V7, V20
	VFADDVV     V20, V27, V27
	VFSGNJNVV   V27, V27, V27
	VSSEG4E32V  V24, (X12)
	SLLI        $4, X5, X6
	ADD         X6, X10
	ADD         X6, X10
	SUB         X6, X11
	ADD         X6, X12
	ADD         X6, X13
	ADD         X6, X14
	SUB         X5, X15
	BNEZ        X15, post
	RET

// func coupleRVV(pm, pa *float32, n int)
TEXT ·coupleRVV(SB), NOSPLIT, $0-24
	MOV   pm+0(FP), X10
	MOV   pa+8(FP), X11
	MOV   n+16(FP), X12
	FMVWX X0, F0

couple:
	VSETVLI   X12, E32, M1, TA, MA, X5
	VLE32V    (X10), V8
	VLE32V    (X11), V9
	VMFGTVF   F0, V8, V1
	VMFGTVF   F0, V9, V2
	VMXORMM   V2, V1, V0
	VFADDVV   V9, V8, V10
	VFSUBVV   V9, V8, V11
	VMERGEVVM V10, V11, V0, V12
	VMORMM    V2, V2, V0
	VMERGEVVM V8, V12, V0, V13
	VMERGEVVM V12, V8, V0, V14
	VSE32V    V13, (X10)
	VSE32V    V14, (X11)
	SLLI      $2, X5, X6
	ADD       X6, X10
	ADD       X6, X11
	SUB       X5, X12
	BNEZ      X12, couple
	RET

// func mdctFwdPreRVV(w2, a, b, t0, t1 *float32, mode, n int)
TEXT ·mdctFwdPreRVV(SB), NOSPLIT, $0-56
	MOV w2+0(FP), X10
	MOV a+8(FP), X11
	MOV b+16(FP), X12
	MOV t0+24(FP), X13
	MOV t1+32(FP), X14
	MOV mode+40(FP), X15
	MOV n+48(FP), X16
	MOV $-16, X17
	MOV $16, X18
	MOV $8, X19
	MOV $1, X20

fwdpre:
	VSETVLI    X16, E32, M1, TA, MA, X5
	ADD        $8, X11, X6
	VLSE32V    (X6), X17, V0
	VLSE32V    (X11), X17, V1
	ADD        $8, X12, X6
	VLSE32V    (X12), X18, V2
	VLSE32V    (X6), X18, V3
	BLT        X15, X20, fwdadd
	BEQ        X15, X20, fwdsub
	VFSGNJNVV  V0, V0, V0
	VFSGNJNVV  V1, V1, V1

fwdsub:
	VFSUBVV    V2, V0, V4
	VFSUBVV    V3, V1, V5
	JMP        fwdtw

fwdadd:
	VFADDVV    V2, V0, V4
	VFADDVV    V3, V1, V5

fwdtw:
	VLSE32V    (X13), X19, V8
	VLSE32V    (X14), X19, V9
	VFMULVV    V8, V4, V10
	VFMULVV    V9, V5, V11
	VFADDVV    V11, V10, V16
	VFMULVV    V8, V5, V12
	VFMULVV    V9, V4, V13
	VFSUBVV    V13, V12, V17
	VSSEG2E32V V16, (X10)
	SLLI       $3, X5, X6
	ADD        X6, X10
	ADD        X6, X13
	ADD        X6, X14
	SLLI       $4, X5, X6
	SUB        X6, X11
	ADD        X6, X12
	SUB        X5, X16
	BNEZ       X16, fwdpre
	RET

// func mdctFwdPostRVV(out1, out2, w, te, to *float32, scale float32, n int)
TEXT ·mdctFwdPostRVV(SB), NOSPLIT, $0-56
	MOV  out1+0(FP), X10
	MOV  out2+8(FP), X11
	MOV  w+16(FP), X12
	MOV  te+24(FP), X13
	MOV  to+32(FP), X14
	MOVF scale+40(FP), F0
	MOV  n+48(FP), X15
	MOV  $-4, X7

fwdpost:
	VSETVLI    X15, E32, M1, TA, MA, X5
	VLSEG2E32V (X12), V0
	VLE32V     (X13), V2
	VLE32V     (X14), V3
	VFMULVV    V2, V0, V4
	VFMULVV    V3, V1, V5
	VFADDVV    V5, V4, V4
	VFMULVF    F0, V4, V4
	VSE32V     V4, (X10)
	VFMULVV    V3, V0, V6
	VFMULVV    V2, V1, V7
	VFSUBVV    V7, V6, V6
	VFMULVF    F0, V6, V6
	VSSE32V    V6, X7, (X11)
	SLLI       $2, X5, X6
	ADD        X6, X10
	SUB        X6, X11
	ADD        X6, X13
	ADD        X6, X14
	ADD        X6, X12
	ADD        X6, X12
	SUB        X5, X15
	BNEZ       X15, fwdpost
	RET
