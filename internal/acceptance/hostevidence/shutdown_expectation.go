package hostevidence

// Valid reports whether the shutdown expectation satisfies the
// existing final shutdown verification input contract.
func (e ShutdownExpectation) Valid() bool {
	return e.valid()
}
