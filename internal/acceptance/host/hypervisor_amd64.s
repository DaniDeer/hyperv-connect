#include "textflag.h"

// func readHypervisorFeatureECX() uint32
TEXT ·readHypervisorFeatureECX(SB), NOSPLIT, $0-4
	MOVL $1, AX
	XORL CX, CX
	CPUID
	MOVL CX, ret+0(FP)
	RET
