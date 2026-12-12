// Package handshake implements the bounded Synapse registration exchange,
// independently of the transport's message encoding and identity checks.
package handshake

import (
	"context"
	"errors"
	"io"
	"time"
)

// Exchange sends one registration and reads its acknowledgement. The cancel
// function must cancel the underlying transport, including an outstanding
// send or receive. A successful exchange leaves the transport alive.
func Exchange[T any](timeout time.Duration, cancel context.CancelFunc, send func() error, receive func() (T, error)) (T, error) {
	var zero T
	timer := time.AfterFunc(timeout, cancel)
	if err := send(); err != nil {
		// An early peer rejection can make Send return EOF; Recv carries
		// the authoritative status. Keep the deadline active while reading it.
		if errors.Is(err, io.EOF) {
			if _, receiveErr := receive(); receiveErr != nil {
				err = receiveErr
			}
		}
		timer.Stop()
		return zero, err
	}
	first, err := receive()
	if !timer.Stop() || err != nil {
		if err != nil {
			return zero, err
		}
		return zero, context.DeadlineExceeded
	}
	return first, nil
}
