package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"brain/internal/project"
)

// ChangeDeliveryStore is implemented by Store. Claims, renewals and finishes are fenced
// by the PostgreSQL lease; a consumer is never given a database connection.
type ChangeDeliveryStore interface {
	ClaimChanges(context.Context, int, time.Duration, func() error) ([]ChangeLease, error)
	RenewChangeLease(context.Context, int64, string, time.Duration, func() error) (time.Time, error)
	FinishChange(context.Context, int64, string, DeliveryOutcome, func() error) error
}

// DeliveryEvent is a host-internal envelope, not a public subscription event.
// The consumer must recheck the current authorization and durably deduplicate
// this identity before returning a delivered outcome.
type DeliveryEvent struct {
	ID        string
	ProjectID string
	Lease     ChangeLease
}

type ChangeConsumer func(context.Context, DeliveryEvent) DeliveryOutcome

// StableChangeID remains unchanged across leases and retry attempts. Include
// immutable event identity to avoid collisions if a restored sequence is reused.
func StableChangeID(projectID string, event ChangeLease) (string, error) {
	if _, err := Names(projectID); err != nil {
		return "", err
	}
	if event.Sequence < 1 || event.RecordVersion < 1 || !uuidPattern.MatchString(event.RecordID) || !identifier.MatchString(event.Table) || event.OccurredAt.IsZero() {
		return "", ErrQuery
	}
	switch event.Operation {
	case "INSERT", "UPDATE", "DELETE":
	default:
		return "", ErrQuery
	}
	encoded, err := json.Marshal([]any{projectID, event.Sequence, event.Table, event.Operation, event.RecordID, event.RecordVersion, event.OccurredAt.UTC()})
	if err != nil {
		return "", ErrQuery
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

// DrainChangeBatch claims bounded work without assuming sequence order is
// commit order. Consumers may acknowledge only after durable handoff. Unknown
// outcomes remain retryable. If cancellation, revocation or a lease loss
// prevents finishing, PostgreSQL makes the unfinished claim available again.
func DrainChangeBatch(ctx context.Context, store ChangeDeliveryStore, limit int, lease time.Duration, authorize func() error, consume ChangeConsumer) (int, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != DeliveryPrincipal || authorize == nil {
		return 0, ErrScopeRequired
	}
	if store == nil || consume == nil {
		return 0, ErrUnavailable
	}
	if limit < 1 || limit > 100 || lease < time.Second || lease > 5*time.Minute {
		return 0, ErrQuery
	}
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return authorize()
	}
	if err := guard(); err != nil {
		return 0, err
	}
	events, err := store.ClaimChanges(ctx, limit, lease, guard)
	if err != nil {
		return 0, err
	}
	if len(events) > limit {
		return 0, ErrQuery
	}
	finished := 0
	for _, event := range events {
		if err := guard(); err != nil {
			return finished, err
		}
		// Renew immediately before dispatch, rather than spending the
		// original batch lease waiting for earlier consumers. The database
		// fences stale claims and supplies the authoritative lease expiry.
		started := time.Now()
		until, err := store.RenewChangeLease(ctx, event.Sequence, event.Token, lease, guard)
		if errors.Is(err, ErrDeliveryLease) {
			continue
		}
		if err != nil {
			return finished, err
		}
		event.LeaseUntil = until
		// Use a conservative monotonic local budget, not the database's
		// wall-clock timestamp. Renewal guarantees at least this duration
		// from its database update, which occurred after started.
		deadline := started.Add(time.Duration(lease.Milliseconds()) * time.Millisecond)
		if err := guard(); err != nil {
			return finished, err
		}
		if !time.Now().Before(deadline) {
			continue
		}
		id, err := StableChangeID(caller.ProjectID, event)
		outcome := DeliveryOutcome{Status: "dead", Code: "invalid"}
		if err == nil {
			eventCtx, cancel := context.WithDeadline(ctx, deadline)
			outcome = consume(eventCtx, DeliveryEvent{ID: id, ProjectID: caller.ProjectID, Lease: event})
			cancel()
			if validateDeliveryOutcome(outcome) != nil {
				outcome = DeliveryOutcome{Status: "retry", Code: "consumer_error"}
			}
		}
		if err := guard(); err != nil {
			return finished, err
		}
		if err := store.FinishChange(ctx, event.Sequence, event.Token, outcome, guard); err != nil {
			if errors.Is(err, ErrDeliveryLease) {
				continue
			}
			return finished, err
		}
		finished++
	}
	return finished, nil
}
