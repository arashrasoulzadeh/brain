//go:build darwin

package neuron

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// Only managed local Neurons share this host-owned private directory. Flock
// is released by the kernel on exit; no stale permits survive a crash.
func acquireWarmStart(ctx context.Context) (func(), error) {
	dir := os.Getenv("BRAIN_DEV_WARM_GATE_DIR")
	if dir == "" {
		return func() {}, nil
	}
	limit := 4
	if raw := os.Getenv("BRAIN_DEV_WARM_STARTS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 8 {
			return nil, ErrInvalidConfig
		}
		limit = n
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for i := 0; i < limit; i++ {
			f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("warm-start-%d.lock", i)), os.O_CREATE|os.O_RDWR, 0600)
			if err != nil {
				return nil, err
			}
			err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
			if err == nil {
				return func() { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN); _ = f.Close() }, nil
			}
			_ = f.Close()
			if err != unix.EWOULDBLOCK && err != unix.EAGAIN {
				return nil, err
			}
		}
		timer := time.NewTimer(15 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
