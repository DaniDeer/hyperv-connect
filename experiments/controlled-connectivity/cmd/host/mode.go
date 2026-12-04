package main

type forwardingMode uint8

const (
	forwardingAuditOnly forwardingMode = iota
	forwardingLocalEcho
	forwardingLocalRelay
	forwardingExternalTest
)

func (m forwardingMode) String() string {
	switch m {
	case forwardingAuditOnly:
		return "audit only"
	case forwardingLocalEcho:
		return "local echo test"
	case forwardingLocalRelay:
		return "local relay test"
	case forwardingExternalTest:
		return "authorized external test"
	default:
		return "unknown"
	}
}
