package control

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
)

type backgroundChecks struct {
	mu                     sync.Mutex
	stopped                bool
	workers, pending, size int
	queue                  []func()
	idle                   chan struct{}
}

func (s *Service) enqueue(p snapshot, rule *Rule, in Input) bool {
	return s.background.schedule(len(in.Body), in.RequestID, rule.ID, func() func() {
		in.Body = bytes.Clone(in.Body)
		return func() {
			if _, err := s.evaluate(context.Background(), p, rule, in); err != nil {
				slog.Error("Jev background check failed", "requestId", in.RequestID, "ruleId", rule.ID, "error", err)
			}
		}
	})
}

func (b *backgroundChecks) schedule(size int, requestID, ruleID string, prepare func() func()) bool {
	b.mu.Lock()
	if b.stopped || b.pending >= 128 || size > 128<<20-b.size {
		b.mu.Unlock()
		slog.Warn("Jev background check skipped: unavailable or full", "requestId", requestID, "ruleId", ruleID)
		return false
	}
	if b.pending == 0 {
		b.idle = make(chan struct{})
	}
	b.pending++
	b.size += size
	b.mu.Unlock()

	job := prepare()
	b.mu.Lock()
	b.queue = append(b.queue, func() {
		defer func() {
			if recover() != nil {
				slog.Error("Jev background check panicked", "requestId", requestID, "ruleId", ruleID)
			}
			b.mu.Lock()
			b.size -= size
			b.pending--
			if b.pending == 0 {
				close(b.idle)
			}
			b.mu.Unlock()
		}()
		job()
	})
	if b.workers < 16 {
		b.workers++
		go b.run()
	}
	b.mu.Unlock()
	return true
}

func (b *backgroundChecks) run() {
	for {
		b.mu.Lock()
		if len(b.queue) == 0 {
			b.workers--
			b.mu.Unlock()
			return
		}
		job := b.queue[0]
		b.queue[0] = nil
		b.queue = b.queue[1:]
		b.mu.Unlock()
		job()
	}
}

// Flush waits for the current batch, including actions and event persistence.
func (s *Service) Flush(ctx context.Context) error {
	if err := s.background.flush(ctx); err != nil {
		return err
	}
	return s.shadows.flush(ctx)
}
func (b *backgroundChecks) flush(ctx context.Context) error {
	b.mu.Lock()
	idle := b.idle
	b.mu.Unlock()
	if idle == nil {
		return nil
	}
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) Stop() {
	b := &s.background
	b.mu.Lock()
	b.stopped = true
	b.mu.Unlock()
	_ = b.flush(context.Background())
	s.shadows.mu.Lock()
	s.shadows.stopped = true
	s.shadows.mu.Unlock()
	_ = s.shadows.flush(context.Background())
}
