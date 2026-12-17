package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name      string
		maxActive int
		timeout   time.Duration
	}{
		{"zero capacity", 0, time.Second},
		{"negative capacity", -1, time.Second},
		{"negative timeout", 1, -time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(tt.maxActive, tt.timeout)

			if !errors.Is(err, ErrInvalidConfiguration) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestCapacity(t *testing.T) {
	m, err := New(2, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	if m.Capacity() != 2 {
		t.Fatalf("unexpected capacity: %d", m.Capacity())
	}

	_, release1, err := m.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release1()

	_, release2, err := m.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release2()

	if m.Active() != 2 {
		t.Fatalf("unexpected active count: %d", m.Active())
	}

	_, _, err = m.Acquire(context.Background())
	if !errors.Is(err, ErrCapacity) {
		t.Fatalf("expected capacity error, got %v", err)
	}

	release1()

	_, release3, err := m.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release3()
}

func TestReleaseIsIdempotent(t *testing.T) {
	m, err := New(1, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	ctx, release, err := m.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	release()
	release()

	if m.Active() != 0 {
		t.Fatalf("unexpected active count: %d", m.Active())
	}

	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("unexpected context error: %v", ctx.Err())
	}
}

func TestSessionTimeout(t *testing.T) {
	m, err := New(1, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}

	ctx, release, err := m.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	select {
	case <-ctx.Done():
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatalf("unexpected context error: %v", ctx.Err())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("session deadline not enforced")
	}
}

func TestParentCancellation(t *testing.T) {
	m, err := New(1, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	parent, cancel := context.WithCancel(context.Background())
	defer cancel()

	ctx, release, err := m.Acquire(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	cancel()

	select {
	case <-ctx.Done():
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("unexpected context error: %v", ctx.Err())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("parent cancellation not propagated")
	}
}

func TestCanceledParent(t *testing.T) {
	m, err := New(1, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	parent, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err = m.Acquire(parent)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected error: %v", err)
	}

	if m.Active() != 0 {
		t.Fatal("canceled acquisition leaked a session slot")
	}
}

func TestConcurrentRelease(t *testing.T) {
	m, err := New(1, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	_, release, err := m.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup

	for i := 0; i < 32; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()
			release()
		}()
	}

	wg.Wait()

	if m.Active() != 0 {
		t.Fatalf("unexpected active count: %d", m.Active())
	}
}

func TestUnlimitedSessionLifetime(t *testing.T) {
	m, err := New(1, 0)
	if err != nil {
		t.Fatal(err)
	}

	parent, cancel := context.WithCancel(
		context.Background(),
	)
	defer cancel()

	ctx, release, err := m.Acquire(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	if _, exists := ctx.Deadline(); exists {
		t.Fatal("unlimited session must not have a deadline")
	}

	if err := ctx.Err(); err != nil {
		t.Fatalf("unexpected context error: %v", err)
	}

	if m.Active() != 1 {
		t.Fatalf("unexpected active count: %d", m.Active())
	}

	cancel()

	select {
	case <-ctx.Done():
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("unexpected context error: %v", ctx.Err())
		}

	case <-time.After(2 * time.Second):
		t.Fatal("parent cancellation not propagated")
	}

	release()

	if m.Active() != 0 {
		t.Fatal("session slot not released")
	}
}

func TestUnlimitedSessionInheritsParentDeadline(t *testing.T) {
	m, err := New(1, 0)
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(time.Second)

	parent, cancel := context.WithDeadline(
		context.Background(),
		deadline,
	)
	defer cancel()

	ctx, release, err := m.Acquire(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	actual, exists := ctx.Deadline()

	if !exists {
		t.Fatal("parent deadline was not inherited")
	}

	if !actual.Equal(deadline) {
		t.Fatalf(
			"unexpected deadline: got %v, want %v",
			actual,
			deadline,
		)
	}
}
