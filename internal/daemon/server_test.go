package daemon

import (
	"errors"
	"testing"
	"time"

	"remote-skill/internal/proto"
)

func TestOpenSessionCountIgnoresClosed(t *testing.T) {
	srv := New(Options{MaxSessions: 2})
	srv.sessions["running"] = &Session{
		name: "running",
		opts: SessionOptions{Name: "running"},
		ring: NewRing(16),
	}
	srv.sessions["closed"] = &Session{
		name:   "closed",
		opts:   SessionOptions{Name: "closed"},
		ring:   NewRing(16),
		closed: true,
	}

	srv.mu.Lock()
	got := srv.openSessionCountLocked()
	srv.mu.Unlock()
	if got != 1 {
		t.Fatalf("openSessionCountLocked = %d want 1", got)
	}
}

func TestServerRejectsNewSessionAtLimit(t *testing.T) {
	srv := New(Options{MaxSessions: 1})
	first, err := srv.session("limit-one", true, &SessionOptions{Name: "limit-one"})
	if err != nil {
		t.Fatalf("start first session: %v", err)
	}
	defer first.Terminate()

	_, err = srv.session("limit-two", true, &SessionOptions{Name: "limit-two"})
	if err == nil {
		t.Fatal("expected the second session to be rejected")
	}
	var perr *proto.Error
	if !errors.As(err, &perr) || perr.Code != proto.CodeConflict {
		t.Fatalf("limit error = %v, want conflict", err)
	}
}

func TestIdleSessionEligibility(t *testing.T) {
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	cutoff := now.Add(-24 * time.Hour)

	if !sessionIdlePast(SessionInfo{LastActive: old}, cutoff) {
		t.Fatal("old idle session should be eligible")
	}
	if !sessionIdlePast(SessionInfo{StartedAt: old}, cutoff) {
		t.Fatal("started-at fallback should be eligible")
	}
	if sessionIdlePast(SessionInfo{LastActive: old, Busy: true}, cutoff) {
		t.Fatal("busy session must not be eligible")
	}
	if sessionIdlePast(SessionInfo{LastActive: old, Subscribers: 1}, cutoff) {
		t.Fatal("subscribed session must not be eligible")
	}
	if sessionIdlePast(SessionInfo{LastActive: now}, cutoff) {
		t.Fatal("recent session must not be eligible")
	}
}

func TestTerminateIsHandledByHostDaemon(t *testing.T) {
	if isSessionMethod(proto.MethodSessionTerminate) {
		t.Fatal("session.terminate must be handled by the host daemon, not proxied")
	}
}
