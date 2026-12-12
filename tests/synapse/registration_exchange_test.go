package synapse_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	registrationhandshake "brain/internal/synapse/handshake"
)

func TestRegistrationExchangeErrorPrecedence(t *testing.T) {
	sendFailure := errors.New("send failure")
	peerRejection := errors.New("peer rejected registration")
	for _, tc := range []struct {
		name                         string
		sendErr, receiveErr, wantErr error
		wantReceive                  bool
	}{
		{"registered", nil, nil, nil, true},
		{"send failure", sendFailure, nil, sendFailure, false},
		{"receive failure", nil, peerRejection, peerRejection, true},
		{"early peer rejection", io.EOF, peerRejection, peerRejection, true},
		{"wrapped EOF", fmt.Errorf("transport: %w", io.EOF), peerRejection, peerRejection, true},
		{"EOF without rejection status", io.EOF, nil, io.EOF, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			sent, received := 0, 0
			response, err := registrationhandshake.Exchange(time.Second, cancel, func() error {
				sent++
				return tc.sendErr
			}, func() (string, error) {
				received++
				if sent != 1 {
					t.Fatal("receive preceded registration send")
				}
				return "registered", tc.receiveErr
			})
			if !errors.Is(err, tc.wantErr) || sent != 1 || (received == 1) != tc.wantReceive || received > 1 {
				t.Fatalf("unexpected result: response=%q error=%v sends=%d receives=%d", response, err, sent, received)
			}
			if (err == nil && response != "registered") || (err != nil && response != "") {
				t.Fatalf("incorrect response on exchange outcome: %q, %v", response, err)
			}
			if ctx.Err() != nil {
				t.Fatal("completed exchange canceled live transport")
			}
		})
	}
}

func TestRegistrationExchangeDeadline(t *testing.T) {
	peerRejection := errors.New("peer rejected registration")
	for _, tc := range []struct {
		name                         string
		sendErr, receiveErr, wantErr error
	}{
		{"late acknowledgement", nil, nil, context.DeadlineExceeded},
		{"late receive error", nil, peerRejection, peerRejection},
		{"EOF status lookup remains bounded", io.EOF, context.Canceled, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			response, err := registrationhandshake.Exchange(time.Millisecond, cancel, func() error {
				return tc.sendErr
			}, func() (string, error) {
				select {
				case <-ctx.Done():
				case <-time.After(time.Second):
					t.Fatal("registration deadline did not cancel transport")
				}
				return "late", tc.receiveErr
			})
			if response != "" || !errors.Is(err, tc.wantErr) || !errors.Is(ctx.Err(), context.Canceled) {
				t.Fatalf("deadline outcome: response=%q error=%v context=%v", response, err, ctx.Err())
			}
		})
	}
}
