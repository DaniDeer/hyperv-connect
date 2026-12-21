package dnsproxy

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/miekg/dns"
)

func TestResolverParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	defer cancel()

	started := make(chan struct{})

	handler, err := NewHandler(
		ctx,
		resolverFunc(func(
			ctx context.Context,
			network string,
			host string,
		) ([]net.IP, error) {
			close(started)

			<-ctx.Done()

			return nil, ctx.Err()
		}),
		"gateway.hyperv-connect.test.",
		net.ParseIP("192.168.127.1"),
		30*time.Second,
		config.DefaultDNSMaxLookups,
	)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan *dns.Msg, 1)

	go func() {
		done <- handler.Resolve(
			query("example.test.", dns.TypeA),
		)
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("resolver did not start")
	}

	cancel()

	select {
	case response := <-done:
		if response.Rcode != dns.RcodeServerFailure {
			t.Fatalf(
				"unexpected RCODE: %d",
				response.Rcode,
			)
		}

	case <-time.After(5 * time.Second):
		t.Fatal("resolver did not stop after cancellation")
	}
}

func TestResolverConcurrencyLimit(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		testResolverConcurrencyLimit(t, config.DefaultDNSMaxLookups)
	})

	t.Run("configured", func(t *testing.T) {
		testResolverConcurrencyLimit(t, 2)
	})
}

func testResolverConcurrencyLimit(t *testing.T, limit int) {
	t.Helper()

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	started := make(
		chan struct{},
		limit,
	)

	var workers sync.WaitGroup

	defer func() {
		cancel()
		workers.Wait()
	}()

	handler, err := NewHandler(
		ctx,
		resolverFunc(func(
			ctx context.Context,
			network string,
			host string,
		) ([]net.IP, error) {
			select {
			case started <- struct{}{}:
			case <-ctx.Done():
				return nil, ctx.Err()
			}

			<-ctx.Done()

			return nil, ctx.Err()
		}),
		"gateway.hyperv-connect.test.",
		net.ParseIP("192.168.127.1"),
		30*time.Second,
		limit,
	)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < limit; i++ {
		workers.Add(1)

		go func() {
			defer workers.Done()

			handler.Resolve(
				query("example.test.", dns.TypeA),
			)
		}()
	}

	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()

	for i := 0; i < limit; i++ {
		select {
		case <-started:
		case <-timeout.C:
			t.Fatal("resolver capacity was not reached")
		}
	}

	overflow := make(chan *dns.Msg, 1)

	workers.Add(1)

	go func() {
		defer workers.Done()

		overflow <- handler.Resolve(
			query("overflow.test.", dns.TypeA),
		)
	}()

	select {
	case response := <-overflow:
		if response.Rcode != dns.RcodeServerFailure {
			t.Fatalf(
				"unexpected overflow RCODE: %d",
				response.Rcode,
			)
		}

	case <-time.After(5 * time.Second):
		t.Fatal("excess resolver request was not rejected")
	}

	// Local records must remain available while all
	// external resolver slots are occupied.
	local := handler.Resolve(
		query(
			"gateway.hyperv-connect.test.",
			dns.TypeA,
		),
	)

	if local.Rcode != dns.RcodeSuccess ||
		len(local.Answer) != 1 {
		t.Fatal("local DNS unavailable during resolver saturation")
	}

	cancel()
	workers.Wait()

	if remaining := len(handler.lookups); remaining != 0 {
		t.Fatalf(
			"remaining resolver slots: %d",
			remaining,
		)
	}
}
