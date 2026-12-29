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
	for i := range maxTracked + 200 {
		block := netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 6: byte(i >> 8), 7: byte(i)})
		l.take(block, t0.Add(time.Duration(i)*time.Millisecond))
		if want := min(i+1, maxTracked); len(l.attempts) != want {
			t.Fatalf("%d blocks tracked after %d attempts, want %d", len(l.attempts), i+1, want)
		}
	}
}

// CA8 and CA9 of spec 0006: IPv6 counts by /64, and IPv4 by address.
func TestLimiterBlocks(t *testing.T) {
	for _, tt := range []struct {
		name            string
		failures        []string // used in turns
		blocked, others []string
	}{
		{
			"IPv6", []string{"2001:db8:0:1::1", "2001:db8:0:1::2", "2001:db8:0:1:ffff::3"},
			[]string{"2001:db8:0:1::9", "2001:db8:0:1::1%eth0"}, []string{"2001:db8:0:2::1", "2001:db8::1"},
		},
		{
			"mapped IPv4", []string{"::ffff:203.0.113.5"},
			[]string{"203.0.113.5", "::ffff:203.0.113.5"}, []string{"203.0.113.6", "::ffff:203.0.113.6"},
		},
	} {
		var l limiter
		for i := range maxFailures {
			if wait := l.take(netip.MustParseAddr(tt.failures[i%len(tt.failures)]), t0); wait != 0 {
				t.Fatalf("%s: attempt %d has to wait %v", tt.name, i+1, wait)
			}
		}
		for _, ip := range tt.blocked {
			if l.take(netip.MustParseAddr(ip), t0) == 0 {
				t.Errorf("%s: %s may try", tt.name, ip)
			}
		}
		for _, ip := range tt.others {
			if wait := l.take(netip.MustParseAddr(ip), t0); wait != 0 {
				t.Errorf("%s: %s has to wait %v", tt.name, ip, wait)
			}
		}
		// The attempt goes back to the block that took it.
		l.giveBack(netip.MustParseAddr(tt.failures[0]), t0)
		if wait := l.take(netip.MustParseAddr(tt.blocked[0]), t0); wait != 0 {
			t.Errorf("%s: %s has to wait %v after a give back", tt.name, tt.blocked[0], wait)
		}
	}
}
