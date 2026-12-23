package serve

import (
	"context"
	"sync"
)

// generationSlots is a counting semaphore that grants a freed slot to the most
// recent waiter. Viewer navigation is latest-wins: when a user skips through
// files, the request for the file they stop on arrives last and must not queue
// behind generations for files they have already left. Waiters whose request
// context ends leave the queue without ever starting work.
type generationSlots struct {
	mu      sync.Mutex
	free    int
	waiters []chan struct{} // oldest first; a send on a waiter hands it a slot
}

func newGenerationSlots(limit int) *generationSlots {
	return &generationSlots{free: max(1, limit)}
}

func (s *generationSlots) acquire(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.free > 0 {
		s.free--
		s.mu.Unlock()
		return s.releaseOnce(), nil
	}
	granted := make(chan struct{}, 1)
	s.waiters = append(s.waiters, granted)
	s.mu.Unlock()

	select {
	case <-granted:
		return s.releaseOnce(), nil
	case <-ctx.Done():
		s.mu.Lock()
		for i, waiter := range s.waiters {
			if waiter == granted {
				s.waiters = append(s.waiters[:i], s.waiters[i+1:]...)
				s.mu.Unlock()
				return nil, ctx.Err()
			}
		}
		s.mu.Unlock()
		// The slot was handed over while the context ended: pass it on.
		<-granted
		s.release()
		return nil, ctx.Err()
	}
}

func (s *generationSlots) releaseOnce() func() {
	var once sync.Once
	return func() { once.Do(s.release) }
}

func (s *generationSlots) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.waiters); n > 0 {
		newest := s.waiters[n-1]
		s.waiters = s.waiters[:n-1]
		newest <- struct{}{}
		return
	}
	s.free++
}
