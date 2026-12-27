package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"
)

const systemDNSProbeTimeout = 5 * time.Second

var errSystemDNSProbeFailed = errors.New("network probe: system DNS resolution failed")

type systemDNSLookup func(
	context.Context,
	string,
	string,
) ([]netip.Addr, error)

func validSystemDNSAddress(address netip.Addr) bool {
	return address.Is4() &&
		!address.IsUnspecified() &&
		!address.IsMulticast()
}

// probeSystemDNS verifies an expected IPv4 answer through the
// default resolver without configuring an alternative DNS server.
func probeSystemDNS(
	ctx context.Context,
	name string,
	expected netip.Addr,
) error {
	return probeSystemDNSWith(
		ctx,
		name,
		expected,
		net.DefaultResolver.LookupNetIP,
	)
}

func probeSystemDNSWith(
	ctx context.Context,
	name string,
	expected netip.Addr,
	lookup systemDNSLookup,
) error {
	if ctx == nil || lookup == nil {
		return errInvalidDNSProbe
	}

	canonical, ok := canonicalDNSName(name)

	if !ok || !validSystemDNSAddress(expected) {
		return errInvalidDNSProbe
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	lookupCtx, cancel := context.WithTimeout(ctx, systemDNSProbeTimeout)
	defer cancel()

	addresses, err := lookup(lookupCtx, "ip4", canonical)

	if contextErr := lookupCtx.Err(); contextErr != nil {
		return errors.Join(contextErr, err)
	}

	if err != nil {
		return errors.Join(errSystemDNSProbeFailed, err)
	}

	found := false

	for _, address := range addresses {
		if !validSystemDNSAddress(address) {
			return errSystemDNSProbeFailed
		}

		if address == expected {
			found = true
		}
	}

	if err := lookupCtx.Err(); err != nil {
		return err
	}

	if !found {
		return errSystemDNSProbeFailed
	}

	return nil
}
