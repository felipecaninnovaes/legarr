package auth

import (
	"net/netip"
	"slices"
	"sync"
	"time"
)

const (
	// maxFailures wrong passwords from a client within window block it until
	// the oldest is a window old.
	maxFailures = 5
	window      = time.Minute
	// maxTracked bounds the memory: the client idle for longest makes room.
	maxTracked = 4096
)

// limiter counts password attempts by client. The zero value is ready to use.
type limiter struct {
	mu       sync.Mutex
	attempts map[netip.Addr][]time.Time // by clientKey; oldest first, never empty
}

// clientKey is what ip counts as: its /64 in IPv6, because one client
// usually has all of it, and the address itself in IPv4.
func clientKey(ip netip.Addr) netip.Addr {
	ip = ip.Unmap()
	if !ip.Is6() {
		return ip
	}
	block, _ := ip.Prefix(64) // 64 always fits, and the zone is dropped
	return block.Addr()
}

// take counts an attempt by ip, or returns how long ip has to wait. It runs
// before the password is checked, so attempts sent at once count too; give
// the attempt back if the password was right.
func (l *limiter) take(ip netip.Addr, now time.Time) (wait time.Duration) {
	ip = clientKey(ip)
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := slices.DeleteFunc(l.attempts[ip], func(at time.Time) bool { return now.Sub(at) >= window })
	if len(recent) >= maxFailures {
		l.attempts[ip] = recent
		return window - now.Sub(recent[0])
	}
	if l.attempts == nil {
		l.attempts = map[netip.Addr][]time.Time{}
	}
	if _, tracked := l.attempts[ip]; !tracked && len(l.attempts) >= maxTracked {
		l.makeRoom(now)
	}
	l.attempts[ip] = append(recent, now)
	return 0
}

// makeRoom drops the clients whose attempts are all old, or else the one idle
// for longest.
func (l *limiter) makeRoom(now time.Time) {
	var idlest netip.Addr
	var since time.Time
	for ip, attempts := range l.attempts {
		last := attempts[len(attempts)-1]
		if now.Sub(last) >= window {
			delete(l.attempts, ip)
		} else if !idlest.IsValid() || last.Before(since) {
			idlest, since = ip, last
		}
	}
	if len(l.attempts) >= maxTracked {
		delete(l.attempts, idlest)
	}
}

// giveBack forgets the attempt that ip took at the given time.
func (l *limiter) giveBack(ip netip.Addr, at time.Time) {
	ip = clientKey(ip)
	l.mu.Lock()
	defer l.mu.Unlock()
	attempts := l.attempts[ip]
	i := slices.IndexFunc(attempts, at.Equal)
	if i < 0 {
		return
	}
	if len(attempts) == 1 {
		delete(l.attempts, ip)
		return
	}
	l.attempts[ip] = slices.Delete(attempts, i, i+1)
}
