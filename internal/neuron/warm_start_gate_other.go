//go:build !darwin

package neuron

import "context"

func acquireWarmStart(ctx context.Context) (func(), error) { return func() {}, ctx.Err() }
