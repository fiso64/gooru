package serve

import (
	"context"
	"testing"
	"time"
)

func waitForWaiters(t *testing.T, s *generationSlots, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		got := len(s.waiters)
		s.mu.Unlock()
		if got == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("expected %d waiters", n)
}

func TestGenerationSlotsGrantNewestWaiterFirst(t *testing.T) {
	slots := newGenerationSlots(1)
	release, err := slots.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	order := make(chan string, 2)
	for i, name := range []string{"skipped", "landed"} {
		go func() {
			next, err := slots.acquire(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			order <- name
			next()
		}()
		waitForWaiters(t, slots, i+1)
	}
	release()
	if first := <-order; first != "landed" {
		t.Fatalf("first grant went to %q, want the newest waiter", first)
	}
	if second := <-order; second != "skipped" {
		t.Fatalf("second grant went to %q", second)
	}
}

func TestGenerationSlotsCancelledWaiterLeavesQueue(t *testing.T) {
	slots := newGenerationSlots(1)
	release, _ := slots.acquire(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := slots.acquire(ctx)
		done <- err
	}()
	waitForWaiters(t, slots, 1)
	cancel()
	if err := <-done; err == nil {
		t.Fatal("cancelled waiter acquired a slot")
	}
	waitForWaiters(t, slots, 0)
	release()
	// The slot is free again, not leaked to the abandoned waiter.
	next, err := slots.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	next()
	next() // releasing twice must not create an extra slot
	a, _ := slots.acquire(context.Background())
	blocked, cancelBlocked := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancelBlocked()
	if _, err := slots.acquire(blocked); err == nil {
		t.Fatal("double release created an extra slot")
	}
	a()
}

func TestGenerationSlotsHandoverDuringCancelIsPassedOn(t *testing.T) {
	for i := 0; i < 200; i++ {
		slots := newGenerationSlots(1)
		release, _ := slots.acquire(context.Background())
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			if next, err := slots.acquire(ctx); err == nil {
				next()
			}
			close(done)
		}()
		waitForWaiters(t, slots, 1)
		go cancel()
		release()
		<-done
		// Whatever won the race, exactly one slot must be available afterwards.
		next, err := slots.acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		probe, cancelProbe := context.WithTimeout(context.Background(), time.Millisecond)
		if _, err := slots.acquire(probe); err == nil {
			t.Fatal("slot count grew")
		}
		cancelProbe()
		next()
	}
}
