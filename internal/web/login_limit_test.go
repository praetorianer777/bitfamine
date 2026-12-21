package web

import (
	"testing"
	"time"
)

func TestLoginLockGrowsAndExpires(t *testing.T) {
	var l loginLimiter
	keys := []string{"account:bob", "ip:1.2.3.4"}
	now := time.Unix(1_800_000_000, 0)
	for range FreeLoginFailures {
		l.fail(keys, now)
	}
	if got := l.wait(keys, now); got != LoginLockBase {
		t.Fatalf("first lock %v", got)
	}
	l.fail(keys, now)
	if got := l.wait(keys, now); got != 2*LoginLockBase {
		t.Fatalf("second lock %v", got)
	}
	if got := l.wait(keys, now.Add(2*LoginLockBase)); got != 0 {
		t.Fatalf("still locked after the lock: %v", got)
	}
	if got := l.wait([]string{"account:bob", "ip:5.6.7.8"}, now); got == 0 {
		t.Error("the account lock does not hold from another address")
	}
	l.succeed(keys)
	if got := l.wait(keys, now); got != 0 {
		t.Errorf("a login does not reset the lock: %v", got)
	}
}

func TestLoginLimiterChecksOneAttemptPerKeyAtATime(t *testing.T) {
	var l loginLimiter
	now := time.Unix(1_800_000_000, 0)
	first := []string{"account:alice", "ip:1.2.3.4"}
	if got := l.begin(first, now); got != 0 {
		t.Fatalf("first attempt waits %v", got)
	}
	if got := l.begin([]string{"account:alice", "ip:9.9.9.9"}, now); got != busyWait {
		t.Errorf("a parallel guess at the same account waits %v", got)
	}
	if got := l.begin([]string{"account:bob", "ip:1.2.3.4"}, now); got != busyWait {
		t.Errorf("a parallel guess from the same address waits %v", got)
	}
	l.done(first)
	if got := l.begin(first, now); got != 0 {
		t.Errorf("after done the next attempt waits %v", got)
	}
}
