package guest

import (
	"context"
	"errors"
	"net"
	"net/netip"
)

type guestInterfaceLookup func(string) (*net.Interface, error)

type guestInterfaceAddresses func(*net.Interface) ([]net.Addr, error)

// nativeGuestInterfacePrefix preserves the observed host
// address and its original address-family prefix length.
func nativeGuestInterfacePrefix(
	value net.Addr,
) (netip.Prefix, error) {
	network, ok := value.(*net.IPNet)
	if !ok || network == nil {
		return netip.Prefix{}, errGuestInterfaceUnavailable
	}

	address, ok := netip.AddrFromSlice(network.IP)
	if !ok {
		return netip.Prefix{}, errGuestInterfaceUnavailable
	}

	ones, bits := network.Mask.Size()

	switch bits {
	case 32:
		address = address.Unmap()

		if !address.Is4() {
			return netip.Prefix{}, errGuestInterfaceUnavailable
		}

	case 128:
		if !address.Is6() {
			return netip.Prefix{}, errGuestInterfaceUnavailable
		}

	default:
		return netip.Prefix{}, errGuestInterfaceUnavailable
	}

	return netip.PrefixFrom(address, ones), nil
}

// observeGuestInterface reads the native interface identity
// and address configuration without acquiring ownership.
func observeGuestInterface(
	ctx context.Context,
	name string,
) (guestInterfaceObservation, error) {
	return observeGuestInterfaceWith(
		ctx,
		name,
		net.InterfaceByName,
		(*net.Interface).Addrs,
	)
}

// observeGuestInterfaceWith isolates native observations
// from deterministic validation and regression fixtures.
//
// A failed observation must not return partial results.
func observeGuestInterfaceWith(
	ctx context.Context,
	name string,
	lookup guestInterfaceLookup,
	addresses guestInterfaceAddresses,
) (guestInterfaceObservation, error) {
	if ctx == nil ||
		name == "" ||
		lookup == nil ||
		addresses == nil {
		return guestInterfaceObservation{}, errGuestInterfaceUnavailable
	}

	if err := ctx.Err(); err != nil {
		return guestInterfaceObservation{}, err
	}

	network, err := lookup(name)
	if err != nil {
		return guestInterfaceObservation{}, errors.Join(
			errGuestInterfaceUnavailable,
			err,
			ctx.Err(),
		)
	}

	if err := ctx.Err(); err != nil {
		return guestInterfaceObservation{}, err
	}

	if network == nil ||
		network.Name != name ||
		network.Index <= 0 {
		return guestInterfaceObservation{}, errGuestInterfaceUnavailable
	}

	index := network.Index

	observedAddresses, err := addresses(network)
	if err != nil {
		return guestInterfaceObservation{}, errors.Join(
			errGuestInterfaceUnavailable,
			err,
			ctx.Err(),
		)
	}

	if err := ctx.Err(); err != nil {
		return guestInterfaceObservation{}, err
	}

	prefixes := make(
		[]netip.Prefix,
		0,
		len(observedAddresses),
	)

	for _, observed := range observedAddresses {
		if err := ctx.Err(); err != nil {
			return guestInterfaceObservation{}, err
		}

		prefix, err := nativeGuestInterfacePrefix(observed)
		if err != nil {
			return guestInterfaceObservation{}, err
		}

		prefixes = append(prefixes, prefix)
	}

	if err := ctx.Err(); err != nil {
		return guestInterfaceObservation{}, err
	}

	return guestInterfaceObservation{
		name:      name,
		index:     index,
		addresses: prefixes,
	}, nil
}
