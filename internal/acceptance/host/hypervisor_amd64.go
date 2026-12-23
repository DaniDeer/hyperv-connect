package host

// readHypervisorFeatureECX executes AMD64 CPUID leaf 1 and
// returns the ECX feature register.
func readHypervisorFeatureECX() uint32

// nativeHypervisorPresent observes the CPU-reported
// hypervisor-present feature without acquiring resources.
func nativeHypervisorPresent() bool {
	return hypervisorPresentFromECX(
		readHypervisorFeatureECX(),
	)
}
