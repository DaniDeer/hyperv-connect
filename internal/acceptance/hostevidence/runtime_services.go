package hostevidence

type runtimeServiceMask uint8

const (
	runtimeServiceDHCP runtimeServiceMask = 1 << iota
	runtimeServiceDNSUDP
	runtimeServiceDNSTCP
	runtimeServiceHTTP
	runtimeServiceUDP

	allRuntimeServices = runtimeServiceDHCP |
		runtimeServiceDNSUDP |
		runtimeServiceDNSTCP |
		runtimeServiceHTTP |
		runtimeServiceUDP
)

func runtimeServiceIdentity(record hostRecord) runtimeServiceMask {
	component, _ := record.record.String("component")
	kind, _ := record.record.String("service.kind")
	protocol, _ := record.record.String("protocol")

	if component != "gateway.service" {
		return 0
	}

	switch kind + "/" + protocol {
	case "dhcp/udp":
		return runtimeServiceDHCP
	case "dns/udp":
		return runtimeServiceDNSUDP
	case "dns/tcp":
		return runtimeServiceDNSTCP
	case "http/tcp":
		return runtimeServiceHTTP
	case "udp/udp":
		return runtimeServiceUDP
	default:
		return 0
	}
}

func (s *runtimeLifecycleState) observeService(record hostRecord) error {
	service := runtimeServiceIdentity(record)
	if service == 0 {
		return errInvalidHostLifecycle
	}

	if record.message == "service.started" {
		if s.phase != runtimeInitializing ||
			s.servicesStarted&service != 0 {
			return errInvalidHostLifecycle
		}

		s.servicesStarted |= service

		return nil
	}

	if s.phase < runtimeTransportEstablished ||
		s.phase > runtimeStopping ||
		s.shutdownEvents >= runtimeServiceDrainEventCount ||
		s.servicesStarted&service == 0 ||
		s.servicesStopped&service != 0 {
		return errInvalidHostLifecycle
	}

	s.servicesStopped |= service

	return nil
}
