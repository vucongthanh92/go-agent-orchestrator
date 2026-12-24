package worker

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var ErrLeaseLost = errors.New("worker lease or fence no longer valid")

type Claim struct {
	ID      string
	State   string
	Version int64
	Fence   int64
}

type Store interface {
	Claim(context.Context, string, int) (Claim, bool, error)
	Renew(context.Context, string, Claim, int) (bool, error)
	Finish(context.Context, string, Claim, string) (bool, error)
}

type Worker struct {
	Store        Store
	ID           string
	LeaseSeconds int
	Heartbeat    time.Duration
}

// Step must return only after its runtime stops. A successful result supplies
// the next allowed state. An error leaves the lease for reconciliation.
type Step func(context.Context, Claim) (string, error)

func (w Worker) RunOnce(ctx context.Context, step Step) (bool, error) {
	if w.Store == nil || step == nil || w.ID == "" || w.LeaseSeconds < 1 ||
		w.LeaseSeconds > 300 || w.Heartbeat <= 0 ||
		w.Heartbeat >= time.Duration(w.LeaseSeconds)*time.Second {
		return false, errors.New("invalid worker lease configuration")
	}
	rpcCtx, cancelRPC := context.WithTimeout(ctx, w.Heartbeat)
	run, found, err := w.Store.Claim(rpcCtx, w.ID, w.LeaseSeconds)
	cancelRPC()
	if err != nil || !found {
		return found, err
	}

	stepCtx, cancelStep := context.WithCancel(ctx)
	defer cancelStep()
	heartbeatCtx, stopHeartbeat := context.WithCancel(stepCtx)
	done := make(chan error, 1)
	go func() {
		err := w.renewUntilStopped(heartbeatCtx, run)
		if err != nil {
			cancelStep()
		}
		done <- err
	}()

	next, stepErr := step(stepCtx, run)
	stopHeartbeat()
	if err := <-done; err != nil {
		return true, err
	}
	if stepErr != nil {
		return true, stepErr
	}
	if err := ctx.Err(); err != nil {
		return true, err
	}
	rpcCtx, cancelRPC = context.WithTimeout(ctx, w.Heartbeat)
	defer cancelRPC()
	finished, err := w.Store.Finish(rpcCtx, w.ID, run, next)
	if err != nil {
		return true, err
	}
	if !finished {
		return true, ErrLeaseLost
	}
	return true, nil
}

func (w Worker) renewUntilStopped(ctx context.Context, run Claim) error {
	ticker := time.NewTicker(w.Heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			rpcCtx, cancel := context.WithTimeout(ctx, w.Heartbeat)
			ok, err := w.Store.Renew(rpcCtx, w.ID, run, w.LeaseSeconds)
			cancel()
			if err != nil {
				if ctx.Err() != nil && errors.Is(err, context.Canceled) {
					return nil
				}
				return fmt.Errorf("heartbeat: %w", err)
			}
			if !ok {
				return ErrLeaseLost
			}
		}
	}
}
