package main

// bindNativeVerify installs the independent offline verification
// handler without modifying existing host or guest dependencies.
func bindNativeVerify(
	deps commandDependencies,
	execute verifyHandler,
) commandDependencies {
	deps.verify = execute

	return deps
}
