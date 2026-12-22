package nativeapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

var (
	ErrUnhealthy = errors.New("native application did not return the expected release health response")
	ErrStale     = errors.New("active release changed")
	ErrScope     = errors.New("native application tenant or site mismatch")
)

// Check never uses system proxy settings, DNS, redirects or TCP. Even an
// untrusted response cannot choose another target or inject errors into logs.
func (p Plan) Check(ctx context.Context) error {
	return p.check(ctx, 2*time.Second)
}

// CheckStartup includes the time spent starting a runtime on the first
// connection to the systemd socket. The caller's activation deadline still
// applies, and the release must answer the same health challenge.
func (p Plan) CheckStartup(ctx context.Context) error {
	return p.check(ctx, 8*time.Second)
}

func (p Plan) check(ctx context.Context, timeout time.Duration) error {
	if p.unit == "" {
		return ErrDisabled
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	transport := &http.Transport{
		DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 4096,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", p.socket)
		},
	}
	defer transport.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+p.domain+"/healthz", nil)
	if err != nil {
		return ErrUnhealthy
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return fmt.Errorf("%w: socket unavailable", ErrUnhealthy)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrUnhealthy
	}
	expected := fmt.Sprintf("ok %d\n", p.releaseID)
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(len(expected)+1)))
	if err != nil || string(body) != expected {
		return ErrUnhealthy
	}
	return nil
}

// Slot is a process-local route selector for an isolated preview. It neither
// alters nginx configuration nor persists an activation across restarts.
type Slot struct {
	mu               sync.RWMutex
	active, previous Plan
	revision         uint64
}

// Current returns the checked target and the revision an operator must supply
// when changing it. An empty slot has revision zero and no socket.
func (s *Slot) Current() (Plan, uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.active, s.revision
}

func (s *Slot) Activate(ctx context.Context, revision uint64, candidate Plan) error {
	s.mu.RLock()
	current, observed := s.active, s.revision
	s.mu.RUnlock()
	if revision != observed {
		return ErrStale
	}
	if candidate.unit == "" {
		return ErrDisabled
	}
	if current.unit != "" {
		if candidate.owner != current.owner || candidate.siteID != current.siteID || candidate.domain != current.domain {
			return ErrScope
		}
		if candidate.releaseID == current.releaseID {
			return ErrStale
		}
	}
	if err := candidate.Check(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.revision != revision {
		return ErrStale
	}
	s.active, s.previous = candidate, s.active
	s.revision++
	return nil
}

// Rollback probes the previous release again. A stale or unhealthy rollback
// leaves the current selection unchanged.
func (s *Slot) Rollback(ctx context.Context, revision uint64) error {
	s.mu.RLock()
	previous := s.previous
	s.mu.RUnlock()
	return s.Activate(ctx, revision, previous)
}
