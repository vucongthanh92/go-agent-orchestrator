package worker

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var ErrLeaseLost = errors.New("worker lease or fence no longer valid")
var ErrCancelled = errors.New("run cancellation requested")
var ErrStoppedAfterCancel = errors.New("runtime confirmed stopped after cancellation")
var ErrTerminationUnconfirmed = errors.New("runtime termination unconfirmed; quarantine required")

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
	CancellationRequested(context.Context, string, Claim) (bool, error)
	ConfirmCancelled(context.Context, string, Claim) (bool, error)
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

	stepCtx, cancelStep := context.WithTimeout(ctx, 10*time.Minute)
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
	heartbeatErr := <-done
	if errors.Is(stepErr, ErrTerminationUnconfirmed) {
		if store, ok := w.Store.(interface {
			Quarantine(context.Context, string, Claim) (bool, error)
		}); ok {
			quarantineCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.Heartbeat)
			defer cancel()
			quarantined, err := store.Quarantine(quarantineCtx, w.ID, run)
			if err != nil {
				return true, errors.Join(stepErr, err)
			}
			if !quarantined {
				return true, errors.Join(stepErr, ErrLeaseLost)
			}
		}
		return true, stepErr
	}
	checkCtx, checkCancel := context.WithTimeout(context.WithoutCancel(ctx), w.Heartbeat)
	requested, checkErr := w.Store.CancellationRequested(checkCtx, w.ID, run)
	checkCancel()
	if checkErr != nil {
		return true, checkErr
	}
	if requested || errors.Is(heartbeatErr, ErrCancelled) {
		// A nil result confirms the synchronous step returned after stopping.
		// Interrupted runtimes must explicitly return ErrStoppedAfterCancel.
		if stepErr != nil && !errors.Is(stepErr, ErrStoppedAfterCancel) {
			return true, stepErr
		}
		checkCtx, checkCancel = context.WithTimeout(context.WithoutCancel(ctx), w.Heartbeat)
		defer checkCancel()
		ok, err := w.Store.ConfirmCancelled(checkCtx, w.ID, run)
		if err != nil {
			return true, err
		}
		if !ok {
			return true, ErrLeaseLost
		}
		return true, nil
	}
	if err := heartbeatErr; err != nil {
		return true, err
	}
	if stepErr != nil {
		if errors.Is(stepErr, ErrStoppedAfterCancel) {
			next = "NEEDS_HUMAN"
		} else {
			return true, stepErr
		}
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
			requested, err := w.Store.CancellationRequested(rpcCtx, w.ID, run)
			if err != nil {
				cancel()
				if ctx.Err() != nil && errors.Is(err, context.Canceled) {
					return nil
				}
				return err
			}
			if requested {
				cancel()
				return ErrCancelled
			}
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
