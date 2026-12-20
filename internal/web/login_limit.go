package web

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// FreeLoginFailures are allowed per account and per address before
	// logins are locked.
	FreeLoginFailures = 5
	// LoginLockBase is the first lock; every further failure doubles it, up
	// to LoginLockMax.
	LoginLockBase = 30 * time.Second
	LoginLockMax  = 15 * time.Minute
	// LoginFailureMemory is how long a failure counts.
	LoginFailureMemory = time.Hour
)

type loginFailures struct {
	count int
	last  time.Time
}

// loginLimiter slows down password guessing per account and per address. It
// lives in memory: a restart forgets the failures, which only helps the
// guesser for one lock period.
type loginLimiter struct {
	mu       sync.Mutex
	failures map[string]loginFailures
}

func loginKeys(r *http.Request, login string) []string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return []string{"account:" + strings.ToLower(strings.TrimSpace(login)), "ip:" + host}
}

func lockFor(count int) time.Duration {
	if count < FreeLoginFailures {
		return 0
	}
	lock := LoginLockBase
	for i := FreeLoginFailures; i < count && lock < LoginLockMax; i++ {
		lock *= 2
	}
	return min(lock, LoginLockMax)
}

// wait is how long logins under these keys stay locked.
func (l *loginLimiter) wait(keys []string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	var longest time.Duration
	for _, key := range keys {
		f := l.failures[key]
		if now.Sub(f.last) > LoginFailureMemory {
			continue
		}
		longest = max(longest, f.last.Add(lockFor(f.count)).Sub(now))
	}
	return longest
}

func (l *loginLimiter) fail(keys []string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failures == nil {
		l.failures = map[string]loginFailures{}
	}
	for key, f := range l.failures {
		if now.Sub(f.last) > LoginFailureMemory {
			delete(l.failures, key)
		}
	}
	for _, key := range keys {
		f := l.failures[key]
		l.failures[key] = loginFailures{count: f.count + 1, last: now}
	}
}

func (l *loginLimiter) succeed(keys []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range keys {
		delete(l.failures, key)
	}
}
