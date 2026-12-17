package gateway

type ForwardingMode uint8

const (
	ForwardingAuditOnly ForwardingMode = iota
	ForwardingLocalEcho
	ForwardingLocalRelay
	ForwardingExternalTest
)

func (m ForwardingMode) String() string {
	switch m {
	case ForwardingAuditOnly:
		return "audit only"
	case ForwardingLocalEcho:
		return "local echo test"
	case ForwardingLocalRelay:
		return "local relay test"
	case ForwardingExternalTest:
		return "authorized external test"
	default:
		return "unknown"
	}
}
