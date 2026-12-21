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
	// checking holds the keys with a password check under way; a second
	// attempt under one of them waits, so parallel guesses cannot all pass
	// before the first failure counts.
	checking map[string]bool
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

// busyWait is what a login hears while another attempt under its account
// or address is being checked.
const busyWait = time.Second

// begin is how long logins under these keys stay locked; when it is zero,
// the attempt holds the keys until done.
func (l *loginLimiter) begin(keys []string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range keys {
		if l.checking[key] {
			return busyWait
		}
	}
	if wait := l.wait(keys, now); wait > 0 {
		return wait
	}
	if l.checking == nil {
		l.checking = map[string]bool{}
	}
	for _, key := range keys {
		l.checking[key] = true
	}
	return 0
}

func (l *loginLimiter) done(keys []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range keys {
		delete(l.checking, key)
	}
}

// wait is how long logins under these keys stay locked; l.mu is held.
func (l *loginLimiter) wait(keys []string, now time.Time) time.Duration {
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
