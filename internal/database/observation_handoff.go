package database

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"brain/internal/project"
)

const ObservationQueuePrincipal = "system:observation-delivery"

const (
	maxObservationHandoffRecipients = 32
	maxProjectObservationHandoffs   = 10000
	maxProjectObservationQueue      = 1000
	maxObservationEnvelopeBytes     = 128 << 10
)

var ErrObservationQueueCapacity = errors.New("observation queue capacity exhausted")

// ObservationQueueItem contains an opaque envelope produced by the trusted
// observation planner. The planner, not the storage layer, validates the
// manifest, event fields, and recipient authorization.
type ObservationQueueItem struct {
	TargetPlugin  string
	TargetVersion string
	Envelope      json.RawMessage
}

// ObservationHandoff identifies the source event and its original fanout.
// Replays of the same identity and digest preserve the first accepted plan.
type ObservationHandoff struct {
	Publisher      string
	ID             string
	Digest         string
	SourceSequence int64
	Deliveries     []ObservationQueueItem
}

func validateObservationHandoff(plan ObservationHandoff) error {
	if !keyPattern.MatchString(plan.Publisher) || !validFingerprint(plan.ID) ||
		!validFingerprint(plan.Digest) || plan.SourceSequence < 0 ||
		len(plan.Deliveries) > maxObservationHandoffRecipients {
		return ErrQuery
	}
	for _, item := range plan.Deliveries {
		body := bytes.TrimSpace(item.Envelope)
		if !keyPattern.MatchString(item.TargetPlugin) || item.TargetPlugin == plan.Publisher ||
			item.TargetVersion == "" || len(item.TargetVersion) > 128 ||
			!utf8.ValidString(item.TargetVersion) || strings.ContainsRune(item.TargetVersion, 0) ||
			len(item.Envelope) > maxObservationEnvelopeBytes || len(body) == 0 || body[0] != '{' ||
			!utf8.Valid(item.Envelope) || !json.Valid(body) {
			return ErrQuery
		}
	}
	return nil
}

// EnqueueObservationHandoff is a transaction primitive for trusted host
// code. The caller must use WithinProject and its commit-time authorization
// guard. This helper never commits or acknowledges a source delivery itself.
func EnqueueObservationHandoff(ctx context.Context, tx *sql.Tx, ns Namespace, plan ObservationHandoff) error {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != ObservationQueuePrincipal {
		return ErrScopeRequired
	}
	expected, err := Names(caller.ProjectID)
	if err != nil || expected != ns || tx == nil {
		return ErrScopeRequired
	}
	if err := validateObservationHandoff(plan); err != nil {
		return err
	}
	handoffs, err := qualifiedRelation(ns, "_brain_observation_handoffs")
	if err != nil {
		return err
	}
	queue, err := qualifiedRelation(ns, "_brain_observation_queue")
	if err != nil {
		return err
	}

	// Serialize admissions for the project, including capacity checks, across
	// independent host connections. Unique constraints still fence replays.
	if _, err := tx.ExecContext(ctx, "SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended($1, 0))", ns.Schema+":observation-admission"); err != nil {
		return err
	}
	var digest string
	var sequence int64
	err = tx.QueryRowContext(ctx, "SELECT digest,source_sequence FROM "+handoffs+" WHERE publisher=$1 AND observation_id=$2", plan.Publisher, plan.ID).Scan(&digest, &sequence)
	if err == nil {
		if digest != plan.Digest || sequence != plan.SourceSequence {
			return ErrIdempotency
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if len(plan.Deliveries) == 0 {
		return ErrQuery
	}
	var receiptCount, deliveryCount int
	if err := tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM "+handoffs+"), (SELECT count(*) FROM "+queue+")").Scan(&receiptCount, &deliveryCount); err != nil {
		return err
	}
	if receiptCount >= maxProjectObservationHandoffs || deliveryCount > maxProjectObservationQueue-len(plan.Deliveries) {
		return ErrObservationQueueCapacity
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO "+handoffs+" (publisher,observation_id,digest,source_sequence) VALUES ($1,$2,$3,$4)", plan.Publisher, plan.ID, plan.Digest, plan.SourceSequence); err != nil {
		return err
	}
	for _, item := range plan.Deliveries {
		if _, err := tx.ExecContext(ctx, "INSERT INTO "+queue+" (publisher,observation_id,target_plugin,target_version,delivery_json) VALUES ($1,$2,$3,$4,$5)", plan.Publisher, plan.ID, item.TargetPlugin, item.TargetVersion, string(item.Envelope)); err != nil {
			return err
		}
	}
	return nil
}
