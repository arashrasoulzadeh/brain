package plugin

import (
	"context"
	"time"

	"brain/internal/database"
)

// fencedDatabaseDeliveryStore serializes each native lease mutation with
// durable lifecycle and grant writers. It holds no reservation while the
// delivery runner moves between transactions or invokes its consumer.
type fencedDatabaseDeliveryStore struct {
	registry  *Registry
	store     *database.Store
	projectID string
}

func (s fencedDatabaseDeliveryStore) reserve(ctx context.Context, authorize func() error) (func(), error) {
	release, err := s.registry.fenceRelationalPolicyLocked(ctx, s.projectID, false)
	if err != nil {
		return nil, err
	}
	if err := authorize(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func (s fencedDatabaseDeliveryStore) ClaimChanges(ctx context.Context, limit int, lease time.Duration, authorize func() error) ([]database.ChangeLease, error) {
	release, err := s.reserve(ctx, authorize)
	if err != nil {
		return nil, err
	}
	defer release()
	return s.store.ClaimChanges(ctx, limit, lease, authorize)
}

func (s fencedDatabaseDeliveryStore) RenewChangeLease(ctx context.Context, sequence int64, token string, lease time.Duration, authorize func() error) (time.Time, error) {
	release, err := s.reserve(ctx, authorize)
	if err != nil {
		return time.Time{}, err
	}
	defer release()
	return s.store.RenewChangeLease(ctx, sequence, token, lease, authorize)
}

func (s fencedDatabaseDeliveryStore) FinishChange(ctx context.Context, sequence int64, token string, outcome database.DeliveryOutcome, authorize func() error) error {
	release, err := s.reserve(ctx, authorize)
	if err != nil {
		return err
	}
	defer release()
	return s.store.FinishChange(ctx, sequence, token, outcome, authorize)
}
