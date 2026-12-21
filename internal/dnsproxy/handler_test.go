package dnsproxy

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/miekg/dns"
)

type resolverFunc func(
	context.Context,
	string,
	string,
) ([]net.IP, error)

func (f resolverFunc) LookupIP(
	ctx context.Context,
	network string,
	host string,
) ([]net.IP, error) {
	return f(ctx, network, host)
}

func newTestHandler(
	t *testing.T,
	resolver Resolver,
) *Handler {
	t.Helper()

	handler, err := NewHandler(
		context.Background(),
		resolver,
		"gateway.hyperv-connect.test.",
		net.ParseIP("192.168.127.1"),
		DefaultLookupTimeout,
		config.DefaultDNSMaxLookups,
	)
	if err != nil {
		t.Fatal(err)
	}

	return handler
}

func query(name string, qtype uint16) *dns.Msg {
	return new(dns.Msg).SetQuestion(name, qtype)
}

func TestLocalGatewayResolution(t *testing.T) {
	handler := newTestHandler(t, resolverFunc(func(
		context.Context,
		string,
		string,
	) ([]net.IP, error) {
		t.Fatal("local query reached host resolver")
		return nil, nil
	}))

	response := handler.Resolve(
		query("gateway.hyperv-connect.test.", dns.TypeA),
	)

	if response.Rcode != dns.RcodeSuccess {
		t.Fatalf("unexpected RCODE: %d", response.Rcode)
	}

	if !response.Authoritative {
		t.Fatal("local response is not authoritative")
	}

	if len(response.Answer) != 1 {
		t.Fatalf("unexpected answers: %v", response.Answer)
	}

	record, ok := response.Answer[0].(*dns.A)
	if !ok || !record.A.Equal(net.ParseIP("192.168.127.1")) {
		t.Fatal("unexpected local address")
	}
}

func TestExternalAddressResolution(t *testing.T) {
	tests := []struct {
		name    string
		qtype   uint16
		network string
		address string
	}{
		{
			"IPv4",
			dns.TypeA,
			"ip4",
			"192.0.2.10",
		},
		{
			"IPv6",
			dns.TypeAAAA,
			"ip6",
			"2001:db8::10",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := newTestHandler(t, resolverFunc(func(
				ctx context.Context,
				network string,
				host string,
			) ([]net.IP, error) {
				if network != tt.network {
					t.Fatalf(
						"network: got %q, want %q",
						network,
						tt.network,
					)
				}

				if host != "example.test." {
					t.Fatalf("unexpected host: %q", host)
				}

				if _, exists := ctx.Deadline(); !exists {
					t.Fatal("lookup has no deadline")
				}

				return []net.IP{
					net.ParseIP(tt.address),
					net.ParseIP(tt.address),
				}, nil
			}))

			response := handler.Resolve(
				query("example.test.", tt.qtype),
			)

			if response.Rcode != dns.RcodeSuccess {
				t.Fatalf("unexpected RCODE: %d", response.Rcode)
			}

			if response.Authoritative {
				t.Fatal("external response is authoritative")
			}

			if !response.RecursionAvailable {
				t.Fatal("recursion availability not advertised")
			}

			if len(response.Answer) != 1 {
				t.Fatalf(
					"expected one unique answer, got %d",
					len(response.Answer),
				)
			}

			switch record := response.Answer[0].(type) {
			case *dns.A:
				if tt.qtype != dns.TypeA ||
					!record.A.Equal(net.ParseIP(tt.address)) {
					t.Fatal("incorrect IPv4 answer")
				}

			case *dns.AAAA:
				if tt.qtype != dns.TypeAAAA ||
					!record.AAAA.Equal(net.ParseIP(tt.address)) {
					t.Fatal("incorrect IPv6 answer")
				}

			default:
				t.Fatal("unexpected record type")
			}
		})
	}
}

func TestExternalResolutionDisabled(t *testing.T) {
	handler := newTestHandler(t, nil)

	response := handler.Resolve(
		query("example.test.", dns.TypeA),
	)

	if response.Rcode != dns.RcodeRefused {
		t.Fatalf("unexpected RCODE: %d", response.Rcode)
	}

	if response.RecursionAvailable {
		t.Fatal("recursion advertised while disabled")
	}
}

func TestUnsupportedRecordType(t *testing.T) {
	handler := newTestHandler(t, resolverFunc(func(
		context.Context,
		string,
		string,
	) ([]net.IP, error) {
		t.Fatal("unsupported query reached resolver")
		return nil, nil
	}))

	response := handler.Resolve(
		query("example.test.", dns.TypeMX),
	)

	if response.Rcode != dns.RcodeNotImplemented {
		t.Fatalf("unexpected RCODE: %d", response.Rcode)
	}
}

func TestResolverFailure(t *testing.T) {
	handler := newTestHandler(t, resolverFunc(func(
		context.Context,
		string,
		string,
	) ([]net.IP, error) {
		return nil, errors.New("resolver failure")
	}))

	response := handler.Resolve(
		query("example.test.", dns.TypeA),
	)

	if response.Rcode != dns.RcodeServerFailure {
		t.Fatalf("unexpected RCODE: %d", response.Rcode)
	}
}

func TestResolverNotFound(t *testing.T) {
	handler := newTestHandler(t, resolverFunc(func(
		context.Context,
		string,
		string,
	) ([]net.IP, error) {
		return nil, &net.DNSError{
			Err:        "not found",
			IsNotFound: true,
		}
	}))

	response := handler.Resolve(
		query("example.test.", dns.TypeA),
	)

	if response.Rcode != dns.RcodeSuccess {
		t.Fatalf("unexpected RCODE: %d", response.Rcode)
	}

	if len(response.Answer) != 0 {
		t.Fatal("unexpected address records")
	}
}

func TestResolverTimeout(t *testing.T) {
	handler, err := NewHandler(
		context.Background(),
		resolverFunc(func(
			ctx context.Context,
			network string,
			host string,
		) ([]net.IP, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}),
		"gateway.hyperv-connect.test.",
		net.ParseIP("192.168.127.1"),
		20*time.Millisecond,
		config.DefaultDNSMaxLookups,
	)
	if err != nil {
		t.Fatal(err)
	}

	response := handler.Resolve(
		query("example.test.", dns.TypeA),
	)

	if response.Rcode != dns.RcodeServerFailure {
		t.Fatalf("unexpected RCODE: %d", response.Rcode)
	}
}

func TestMalformedQuery(t *testing.T) {
	handler := newTestHandler(t, nil)

	response := handler.Resolve(new(dns.Msg))

	if response.Rcode != dns.RcodeFormatError {
		t.Fatalf("unexpected RCODE: %d", response.Rcode)
	}
}
