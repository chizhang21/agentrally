package execution

import (
	"context"
	"time"
)

// Lease cancels a stream at five seconds unless a fresh authorization succeeds.
// A blocked refresh never moves the independent expiry timer.
func Lease(parent context.Context, check func(context.Context) error) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	renew := make(chan struct{}, 1)
	go func() {
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				refresh, stop := context.WithTimeout(ctx, 2*time.Second)
				err := check(refresh)
				stop()
				if err != nil {
					cancel()
					return
				}
				select {
				case renew <- struct{}{}:
				default:
				}
			}
		}
	}()
	go func() {
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				cancel()
				return
			case <-renew:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(5 * time.Second)
			}
		}
	}()
	return ctx, cancel
}
