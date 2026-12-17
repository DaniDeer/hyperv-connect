package transport

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

func newTestCombo(t *testing.T) *Combo {
	t.Helper()

	config := NewConfig()

	tcp, err := NewDirect(config)
	if err != nil {
		t.Fatal(err)
	}

	udp, err := NewSimpleUDP(config)
	if err != nil {
		t.Fatal(err)
	}

	combo, err := NewCombo(tcp, udp)
	if err != nil {
		t.Fatal(err)
	}

	if combo == nil {
		t.Fatal("NewCombo returned nil")
	}

	return combo
}

func TestComboTransportCreation(t *testing.T) {
	newTestCombo(t)
}

func TestComboTransportContextCancellation(t *testing.T) {
	combo := newTestCombo(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	destination := netip.MustParseAddrPort("192.0.2.10:443")

	_, err := combo.ConnectTCP(ctx, destination)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected TCP error: %v", err)
	}

	_, err = combo.ConnectUDP(ctx, destination)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected UDP error: %v", err)
	}
}

func TestComboTransportInvalidDestination(t *testing.T) {
	combo := newTestCombo(t)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)
	defer cancel()

	if _, err := combo.ConnectTCP(
		ctx,
		netip.AddrPort{},
	); err == nil {
		t.Fatal("invalid TCP destination accepted")
	}

	if _, err := combo.ConnectUDP(
		ctx,
		netip.AddrPort{},
	); err == nil {
		t.Fatal("invalid UDP destination accepted")
	}
}

func TestComboRequiresBothProviders(t *testing.T) {
	tcp, err := NewDirect(NewConfig())
	if err != nil {
		t.Fatal(err)
	}

	udp, err := NewSimpleUDP(NewConfig())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := NewCombo(nil, udp); err == nil {
		t.Fatal("missing TCP provider accepted")
	}

	if _, err := NewCombo(tcp, nil); err == nil {
		t.Fatal("missing UDP provider accepted")
	}

	if _, err := NewCombo(nil, nil); err == nil {
		t.Fatal("missing providers accepted")
	}
}
