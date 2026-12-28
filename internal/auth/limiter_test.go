package auth

import (
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	ip1 = netip.MustParseAddr("203.0.113.1")
	ip2 = netip.MustParseAddr("203.0.113.2")
	t0  = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
)

// CA15
func TestLimiter(t *testing.T) {
	var l limiter
	for i := range maxFailures {
		if wait := l.take(ip1, t0.Add(time.Duration(i)*time.Second)); wait != 0 {
			t.Fatalf("attempt %d has to wait %v", i+1, wait)
		}
	}
	if wait := l.take(ip1, t0.Add(10*time.Second)); wait != 50*time.Second {
		t.Errorf("wait = %v, want 50s", wait)
	}
	if wait := l.take(ip2, t0.Add(10*time.Second)); wait != 0 {
		t.Errorf("another IP has to wait %v", wait)
	}
	// The window slides: only the first failure is a minute old.
	if wait := l.take(ip1, t0.Add(time.Minute)); wait != 0 {
		t.Errorf("after the window: wait = %v", wait)
	}
	if wait := l.take(ip1, t0.Add(time.Minute)); wait != time.Second {
		t.Errorf("wait = %v, want 1s", wait)
	}
}

// A right password does not count, and does not forget the wrong ones.
func TestLimiterGiveBack(t *testing.T) {
	var l limiter
	for range 3 * maxFailures {
		if wait := l.take(ip1, t0); wait != 0 {
			t.Fatalf("wait = %v", wait)
		}
		l.giveBack(ip1, t0)
	}
	if len(l.attempts) != 0 {
		t.Errorf("%d IPs kept", len(l.attempts))
	}
	for range maxFailures {
		l.take(ip1, t0)
	}
	if l.take(ip1, t0) == 0 {
		t.Error("attempt accepted after the failures")
	}
}

// Attempts sent at once cannot all pass before the first failure is counted.
func TestLimiterParallel(t *testing.T) {
	var l limiter
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if l.take(ip1, t0) == 0 {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	if n := accepted.Load(); n != maxFailures {
		t.Errorf("%d attempts accepted, want %d", n, maxFailures)
	}
}

func TestLimiterMemory(t *testing.T) {
	var l limiter
	ip := netip.MustParseAddr("2001:db8::1")
	for i := range maxTracked + 200 {
		l.take(ip, t0.Add(time.Duration(i)*time.Millisecond))
		if len(l.attempts) > maxTracked {
			t.Fatalf("%d IPs tracked, want at most %d", len(l.attempts), maxTracked)
		}
		ip = ip.Next()
	}
}
