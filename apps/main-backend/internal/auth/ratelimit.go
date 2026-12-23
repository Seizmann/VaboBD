package auth

import (
	"regexp"
	"strings"
	"sync"
	"time"
)

// rateLimiter is an in-memory progressive lockout for a single backend
// instance (v1 runs one home-server container). If the backend is ever
// scaled out, move this state to PostgreSQL/Redis.
type rateLimiter struct {
	mu      sync.Mutex
	entries map[string]*limitEntry
	now     func() time.Time
}

type limitEntry struct {
	failures    int
	lockedUntil time.Time
	lastSeen    time.Time
}

const (
	maxFailuresBeforeLock = 5
	baseLockout           = time.Minute
	maxLockout            = time.Hour
	entryTTL              = 2 * time.Hour
)

func newRateLimiter() *rateLimiter {
	return &rateLimiter{entries: make(map[string]*limitEntry), now: time.Now}
}

// locked reports whether key is currently locked out.
func (l *rateLimiter) locked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	return e != nil && l.now().Before(e.lockedUntil)
}

// fail records a failure; after maxFailuresBeforeLock consecutive failures
// the key locks, doubling on each further failure up to maxLockout.
func (l *rateLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	// Opportunistic cleanup so the map cannot grow without bound.
	if len(l.entries) > 10000 {
		for k, e := range l.entries {
			if now.Sub(e.lastSeen) > entryTTL {
				delete(l.entries, k)
			}
		}
	}
	e := l.entries[key]
	if e == nil || now.Sub(e.lastSeen) > entryTTL {
		e = &limitEntry{}
		l.entries[key] = e
	}
	e.failures++
	e.lastSeen = now
	if e.failures >= maxFailuresBeforeLock {
		shift := e.failures - maxFailuresBeforeLock
		if shift > 6 {
			shift = 6
		}
		lock := baseLockout << shift
		if lock > maxLockout {
			lock = maxLockout
		}
		e.lockedUntil = now.Add(lock)
	}
}

func (l *rateLimiter) succeed(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

var (
	usernameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{2,31}$`)
	emailRe    = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

func validUsername(u string) bool { return usernameRe.MatchString(u) }

func validEmail(e string) bool {
	return len(e) <= 254 && emailRe.MatchString(e)
}

func validPassword(p string) bool {
	n := len([]rune(p))
	return n >= 8 && n <= 128
}

func normalizeEmail(e string) string {
	return strings.ToLower(strings.TrimSpace(e))
}
