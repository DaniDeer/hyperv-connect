package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"

	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

func TestTCPCallbackGateUnscheduledPacket(t *testing.T) {
	runtime := lifecycle.New(t.Context())
	gate := newTCPCallbackGate(runtime, 2)

	id := stack.TransportEndpointID{
		LocalPort:  9443,
		RemotePort: 40000,
	}

	handled := gate.dispatch(
		id,
		nil,
		func(stack.TransportEndpointID, *stack.PacketBuffer) bool {
			if runtime.Active() != 1 {
				t.Fatal("packet dispatch was not admitted")
			}

			return false
		},
	)

	if handled {
		t.Fatal("unhandled packet reported as handled")
	}

	if runtime.Active() != 0 || len(gate.pending) != 0 {
		t.Fatal("unhandled packet retained ownership")
	}

	runtime.Stop()

	if err := runtime.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestTCPCallbackGatePendingDrain(t *testing.T) {
	runtime := lifecycle.New(t.Context())
	gate := newTCPCallbackGate(runtime, 2)

	id := stack.TransportEndpointID{
		LocalPort:  9443,
		RemotePort: 40000,
	}

	if !gate.dispatch(
		id,
		nil,
		func(stack.TransportEndpointID, *stack.PacketBuffer) bool {
			return true
		},
	) {
		t.Fatal("callback dispatch failed")
	}

	if runtime.Active() != 1 {
		t.Fatal("scheduled callback missing from runtime accounting")
	}

	runtime.Stop()

	// The callback has deliberately not started yet.
	waitCtx, cancel := context.WithTimeout(
		context.Background(),
		25*time.Millisecond,
	)
	defer cancel()

	if err := runtime.Wait(waitCtx); !errors.Is(
		err,
		context.DeadlineExceeded,
	) {
		t.Fatalf("premature runtime drain: %v", err)
	}

	ctx, release := gate.begin(id)

	if ctx.Err() == nil {
		t.Fatal("late callback received an active context")
	}

	completions := 0

	gate.complete(id, func() {
		completions++
	})

	if completions != 1 || len(gate.pending) != 0 {
		t.Fatal("pending request was not completed")
	}

	if runtime.Active() != 1 {
		t.Fatal("request completion released callback ownership prematurely")
	}

	release()

	if err := runtime.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}

	if runtime.Active() != 0 {
		t.Fatal("callback ownership was not released")
	}
}

func TestTCPCallbackGateCapacityAndDuplicates(t *testing.T) {
	runtime := lifecycle.New(t.Context())
	gate := newTCPCallbackGate(runtime, 1)

	first := stack.TransportEndpointID{
		LocalPort:  9443,
		RemotePort: 40000,
	}

	second := stack.TransportEndpointID{
		LocalPort:  9443,
		RemotePort: 40001,
	}

	calls := 0

	handle := func(
		stack.TransportEndpointID,
		*stack.PacketBuffer,
	) bool {
		calls++
		return true
	}

	if !gate.dispatch(first, nil, handle) {
		t.Fatal("initial dispatch failed")
	}

	if !gate.dispatch(first, nil, handle) {
		t.Fatal("duplicate packet handling changed")
	}

	if runtime.Active() != 1 || len(gate.pending) != 1 {
		t.Fatal("duplicate packet created additional callback ownership")
	}

	if !gate.dispatch(second, nil, handle) {
		t.Fatal("capacity packet handling changed")
	}

	if runtime.Active() != 1 || len(gate.pending) != 1 {
		t.Fatal("callback capacity exceeded")
	}

	if calls != 3 {
		t.Fatal("upstream packet handling was bypassed")
	}

	_, releaseFirst := gate.begin(first)

	gate.complete(first, func() {})

	if !gate.dispatch(second, nil, handle) {
		t.Fatal("callback capacity did not recover")
	}

	if runtime.Active() != 2 || len(gate.pending) != 1 {
		t.Fatal("request and callback lifecycles were not independent")
	}

	_, releaseSecond := gate.begin(second)

	gate.complete(second, func() {})

	releaseFirst()
	releaseSecond()

	runtime.Stop()

	if err := runtime.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}

	if runtime.Active() != 0 || len(gate.pending) != 0 {
		t.Fatal("callback capacity was not fully released")
	}
}

func TestTCPCallbackGateRejectsAfterStop(t *testing.T) {
	runtime := lifecycle.New(t.Context())
	gate := newTCPCallbackGate(runtime, 1)

	runtime.Stop()

	called := false

	handled := gate.dispatch(
		stack.TransportEndpointID{},
		nil,
		func(stack.TransportEndpointID, *stack.PacketBuffer) bool {
			called = true
			return true
		},
	)

	if !handled || called {
		t.Fatal("stopped runtime delegated TCP packet")
	}

	if runtime.Active() != 0 || len(gate.pending) != 0 {
		t.Fatal("stopped runtime admitted new callback ownership")
	}
}

func TestTCPCallbackGateIncompleteShutdown(t *testing.T) {
	r := &Runtime{
		lifecycle: lifecycle.New(t.Context()),
	}

	gate := newTCPCallbackGate(r.lifecycle, 1)

	id := stack.TransportEndpointID{
		LocalPort:  9443,
		RemotePort: 40000,
	}

	if !gate.dispatch(
		id,
		nil,
		func(stack.TransportEndpointID, *stack.PacketBuffer) bool {
			return true
		},
	) {
		t.Fatal("callback dispatch failed")
	}

	err := r.shutdown(nil, 50*time.Millisecond)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("incomplete shutdown was not reported: %v", err)
	}

	if errors.Is(err, ErrRuntimeTelemetryShutdown) {
		t.Fatal("incomplete network shutdown misclassified")
	}

	if r.lifecycle.Active() != 1 {
		t.Fatal("shutdown lost pending callback ownership")
	}

	// Release the deliberately delayed callback so the test
	// itself does not retain resources after qualification.
	_, release := gate.begin(id)
	gate.complete(id, func() {})
	release()

	if err := r.lifecycle.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}

	if r.lifecycle.Active() != 0 {
		t.Fatal("remaining callback ownership")
	}
}

func TestTCPCallbackGateBlockedCompletion(t *testing.T) {
	r := &Runtime{
		lifecycle: lifecycle.New(t.Context()),
	}

	gate := newTCPCallbackGate(r.lifecycle, 1)

	id := stack.TransportEndpointID{
		LocalPort:  9443,
		RemotePort: 40000,
	}

	handle := func(
		stack.TransportEndpointID,
		*stack.PacketBuffer,
	) bool {
		return true
	}

	if !gate.dispatch(id, nil, handle) {
		t.Fatal("callback dispatch failed")
	}

	_, release := gate.begin(id)

	entered := make(chan struct{})
	unblock := make(chan struct{})
	finished := make(chan struct{})

	go func() {
		defer close(finished)
		defer release()

		gate.complete(id, func() {
			close(entered)
			<-unblock
		})
	}()

	t.Cleanup(func() {
		close(unblock)

		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("blocked completion did not terminate")
		}
	})

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("completion did not reach barrier")
	}

	err := r.shutdown(nil, 50*time.Millisecond)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked completion was not reported: %v", err)
	}

	if r.lifecycle.Active() != 1 {
		t.Fatal("blocked completion lost runtime ownership")
	}

	t.Log("PASS: Blocked completion produces bounded shutdown failure")
}
