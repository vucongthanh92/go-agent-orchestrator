package worker

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

type heartbeatStore struct {
	check  func(context.Context) (bool, error)
	finish int
}

func (s *heartbeatStore) Claim(context.Context, string, int) (Claim, bool, error) {
	return Claim{ID: "fixture", Fence: 1, Version: 1}, true, nil
}
func (s *heartbeatStore) CancellationRequested(ctx context.Context, _ string, _ Claim) (bool, error) {
	return s.check(ctx)
}
func (*heartbeatStore) Renew(context.Context, string, Claim, int) (bool, error) { return true, nil }
func (s *heartbeatStore) Finish(context.Context, string, Claim, string) (bool, error) {
	s.finish++
	return true, nil
}
func (*heartbeatStore) ConfirmCancelled(context.Context, string, Claim) (bool, error) {
	return true, nil
}

func TestHeartbeatProbeCancellation(t *testing.T) {
	sentinel := errors.New("synthetic database unavailable")
	for _, tc := range []struct {
		name           string
		stop           bool
		err, errorWant error
		requested      bool
	}{
		{name: "normal shutdown", stop: true, err: context.Canceled},
		{name: "wrapped shutdown", stop: true, err: fmt.Errorf("connect: %w", context.Canceled)},
		{name: "unrelated cancellation", err: context.Canceled, errorWant: context.Canceled},
		{name: "database error during shutdown", stop: true, err: sentinel, errorWant: sentinel},
		{name: "deadline during shutdown", stop: true, err: context.DeadlineExceeded, errorWant: context.DeadlineExceeded},
		{name: "durable cancellation", requested: true, errorWant: ErrCancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			store := &heartbeatStore{check: func(context.Context) (bool, error) {
				if tc.stop {
					cancel()
				}
				return tc.requested, tc.err
			}}
			w := Worker{Store: store, ID: "fixture", LeaseSeconds: 30, Heartbeat: time.Millisecond}
			err := w.renewUntilStopped(ctx, Claim{ID: "fixture"})
			if tc.errorWant == nil {
				if err != nil {
					t.Fatal("shutdown reported as heartbeat failure", err)
				}
			} else if !errors.Is(err, tc.errorWant) {
				t.Fatalf("lost real error: %v want %v", err, tc.errorWant)
			}
		})
	}
}

func TestCompletedStepCancelsInFlightProbe(t *testing.T) {
	started := make(chan struct{})
	calls := 0
	store := &heartbeatStore{check: func(ctx context.Context) (bool, error) {
		calls++
		if calls == 1 {
			close(started)
			<-ctx.Done()
			return false, fmt.Errorf("connect: %w", ctx.Err())
		}
		return false, nil
	}}
	w := Worker{Store: store, ID: "fixture", LeaseSeconds: 30, Heartbeat: 10 * time.Millisecond}
	found, err := w.RunOnce(t.Context(), func(ctx context.Context, _ Claim) (string, error) {
		select {
		case <-started:
			return "NEEDS_HUMAN", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
	if !found || err != nil || store.finish != 1 {
		t.Fatalf("completed step not persisted: found=%t finish=%d err=%v", found, store.finish, err)
	}
}
