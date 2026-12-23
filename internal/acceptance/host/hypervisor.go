package host

const hypervisorPresentFeature uint32 = 1 << 31

// hypervisorPresentFromECX interprets the hypervisor-present
// feature bit returned by AMD64 CPUID leaf 1.
func hypervisorPresentFromECX(ecx uint32) bool {
	return ecx&hypervisorPresentFeature != 0
}
