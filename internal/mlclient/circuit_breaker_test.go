package mlclient

import (
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestCircuitBreakerTransitions(t *testing.T) {
	now := time.Now()
	cb := NewCircuitBreaker(2, 10*time.Second)
	cb.nowFn = func() time.Time { return now }

	if cb.State() != StateClosed {
		t.Fatalf("expected CLOSED")
	}

	// Non-transport business error must not trip the circuit breaker
	cb.RecordResult(status.Error(codes.InvalidArgument, "bad input"))
	if cb.State() != StateClosed {
		t.Fatalf("business error should not trip CB")
	}

	// Two transport failures open the circuit
	cb.RecordResult(status.Error(codes.Unavailable, "down"))
	if cb.State() != StateClosed {
		t.Fatalf("expected still CLOSED after 1 failure")
	}
	cb.RecordResult(status.Error(codes.DeadlineExceeded, "timeout"))
	if cb.State() != StateOpen {
		t.Fatalf("expected OPEN after 2 failures")
	}
	if err := cb.Allow(); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected ErrCircuitOpen while open, got %v", err)
	}

	// Advance past reset timeout -> HALF_OPEN allows exactly one probe
	now = now.Add(11 * time.Second)
	if err := cb.Allow(); err != nil {
		t.Fatalf("expected probe allowed in HALF_OPEN, got %v", err)
	}
	if cb.State() != StateHalfOpen {
		t.Fatalf("expected HALF_OPEN")
	}
	if err := cb.Allow(); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected concurrent call blocked during HALF_OPEN probe")
	}

	// Probe fails -> back to OPEN
	cb.RecordResult(status.Error(codes.Unavailable, "still down"))
	if cb.State() != StateOpen {
		t.Fatalf("expected OPEN after failed probe")
	}

	// Advance again and succeed -> CLOSED
	now = now.Add(11 * time.Second)
	if err := cb.Allow(); err != nil {
		t.Fatalf("expected probe allowed again")
	}
	cb.RecordResult(nil)
	if cb.State() != StateClosed {
		t.Fatalf("expected CLOSED after successful probe")
	}
}
