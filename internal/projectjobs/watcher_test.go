package projectjobs

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

const testInterval = 30 * time.Second

type manualClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []*manualWaiter
}

type manualWaiter struct {
	at time.Time
	ch chan time.Time
}

func newManualClock() *manualClock {
	return &manualClock{now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.waiters = append(c.waiters, &manualWaiter{at: c.now.Add(d), ch: ch})
	return ch
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	var fired []chan time.Time
	kept := c.waiters[:0]
	for _, waiter := range c.waiters {
		if !waiter.at.After(now) {
			fired = append(fired, waiter.ch)
			continue
		}
		kept = append(kept, waiter)
	}
	c.waiters = kept
	c.mu.Unlock()
	for _, ch := range fired {
		ch <- now
	}
}

type headReaderFunc func(ctx context.Context, projectRoot string) (string, error)

func (f headReaderFunc) Read(ctx context.Context, projectRoot string) (string, error) {
	return f(ctx, projectRoot)
}

func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestWatcherLatestCommitWins(t *testing.T) {
	stateDir := t.TempDir()
	clock := newManualClock()
	var headMu sync.Mutex
	head := "H0"
	reader := headReaderFunc(func(ctx context.Context, root string) (string, error) {
		headMu.Lock()
		defer headMu.Unlock()
		return head, nil
	})
	setHead := func(value string) {
		headMu.Lock()
		head = value
		headMu.Unlock()
	}

	var mu sync.Mutex
	var starts []string
	h1Canceled := false
	h1ReturnedBeforeH3 := false
	h3Started := false
	release := make(chan struct{})

	job := func(ctx context.Context, p ProjectRef, commit string) error {
		mu.Lock()
		starts = append(starts, commit)
		isFirst := commit == "H1"
		if commit == "H3" {
			h3Started = true
			h1ReturnedBeforeH3 = h1Canceled
		}
		mu.Unlock()
		if isFirst {
			<-ctx.Done()
			mu.Lock()
			h1Canceled = true
			mu.Unlock()
			return ctx.Err()
		}
		<-release
		return nil
	}

	watcher := NewWatcher(WatcherOptions{Clock: clock, HeadReader: reader, Interval: testInterval, StateDir: stateDir})
	watcher.Register(ProjectRef{ID: "p1", Root: "p1"}, job)
	watcher.Start(context.Background())
	time.Sleep(20 * time.Millisecond)

	mu.Lock()
	if len(starts) != 0 {
		t.Fatalf("baseline registration started jobs: %v", starts)
	}
	mu.Unlock()

	setHead("H1")
	clock.Advance(testInterval)
	waitFor(t, "H1 job start", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(starts) == 1 && starts[0] == "H1"
	})

	setHead("H2")
	setHead("H3")
	clock.Advance(testInterval)
	waitFor(t, "H3 job start", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(starts) == 2 && h3Started
	})

	mu.Lock()
	if !h1ReturnedBeforeH3 {
		t.Fatal("H3 started before the H1 task returned")
	}
	if !h1Canceled {
		t.Fatal("H1 task context was not canceled")
	}
	mu.Unlock()

	close(release)
	time.Sleep(20 * time.Millisecond)
	for i := 0; i < 3; i++ {
		clock.Advance(testInterval)
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	if len(starts) != 2 {
		t.Fatalf("stable HEAD started jobs: %v", starts)
	}
	mu.Unlock()
	watcher.Stop()

	// Scenario (a): commits made while the process was down replay once with the latest HEAD.
	setHead("H4")
	setHead("H5")
	clock2 := newManualClock()
	var catchUpMu sync.Mutex
	var catchUps []string
	catchUpJob := func(ctx context.Context, p ProjectRef, commit string) error {
		catchUpMu.Lock()
		catchUps = append(catchUps, commit)
		catchUpMu.Unlock()
		return nil
	}
	watcher2 := NewWatcher(WatcherOptions{Clock: clock2, HeadReader: reader, Interval: testInterval, StateDir: stateDir})
	watcher2.Register(ProjectRef{ID: "p1", Root: "p1"}, catchUpJob)
	watcher2.Start(context.Background())
	waitFor(t, "catch-up run", func() bool {
		catchUpMu.Lock()
		defer catchUpMu.Unlock()
		return len(catchUps) == 1
	})
	time.Sleep(20 * time.Millisecond)
	catchUpMu.Lock()
	if len(catchUps) != 1 || catchUps[0] != "H5" {
		t.Fatalf("catch-up runs = %v, want [H5]", catchUps)
	}
	catchUpMu.Unlock()
	watcher2.Stop()
}

func TestWatcherLatestCommitWinsStubbornJob(t *testing.T) {
	stateDir := t.TempDir()
	clock := newManualClock()
	var headMu sync.Mutex
	head := "H0"
	reader := headReaderFunc(func(ctx context.Context, root string) (string, error) {
		headMu.Lock()
		defer headMu.Unlock()
		return head, nil
	})
	setHead := func(value string) {
		headMu.Lock()
		head = value
		headMu.Unlock()
	}

	var mu sync.Mutex
	var starts []string
	h1Canceled := false
	h1WriteRejected := false
	h1Release := make(chan struct{})
	h1Finished := make(chan struct{})

	job := func(ctx context.Context, p ProjectRef, commit string) error {
		mu.Lock()
		starts = append(starts, commit)
		mu.Unlock()
		if commit != "H1" {
			return nil
		}
		<-h1Release
		mu.Lock()
		h1Canceled = ctx.Err() != nil
		if h1Canceled {
			h1WriteRejected = true
		}
		mu.Unlock()
		close(h1Finished)
		return ctx.Err()
	}

	watcher := NewWatcher(WatcherOptions{Clock: clock, HeadReader: reader, Interval: testInterval, StateDir: stateDir})
	watcher.Register(ProjectRef{ID: "p1", Root: "p1"}, job)
	watcher.Start(context.Background())
	time.Sleep(20 * time.Millisecond)

	setHead("H1")
	clock.Advance(testInterval)
	waitFor(t, "H1 job start", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(starts) == 1
	})

	setHead("H2")
	clock.Advance(testInterval)
	time.Sleep(20 * time.Millisecond)
	// The watcher waits at most 30 seconds for the canceled task.
	clock.Advance(30 * time.Second)
	waitFor(t, "H2 job start", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(starts) == 2
	})
	close(h1Release)
	<-h1Finished
	waitFor(t, "rejected late write", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return h1WriteRejected && h1Canceled
	})
	watcher.Stop()
}

func TestWatcherFailureAndStop(t *testing.T) {
	stateDir := t.TempDir()
	clock := newManualClock()
	var headMu sync.Mutex
	heads := map[string]string{"A": "A0", "B": "B0"}
	failing := 0
	reader := headReaderFunc(func(ctx context.Context, root string) (string, error) {
		headMu.Lock()
		defer headMu.Unlock()
		if root == "A" {
			failing++
			return "", fmt.Errorf("head read failed")
		}
		return heads[root], nil
	})
	setHead := func(id, value string) {
		headMu.Lock()
		heads[id] = value
		headMu.Unlock()
	}

	var mu sync.Mutex
	running := map[string]int{}
	exited := map[string]bool{}
	var starts []string
	exclusiveEntered := false
	exclusiveSawNoTask := false

	job := func(ctx context.Context, p ProjectRef, commit string) error {
		mu.Lock()
		starts = append(starts, p.ID+":"+commit)
		running[p.ID]++
		mu.Unlock()
		<-ctx.Done()
		mu.Lock()
		running[p.ID]--
		exited[p.ID] = true
		mu.Unlock()
		return ctx.Err()
	}

	watcher := NewWatcher(WatcherOptions{Clock: clock, HeadReader: reader, Interval: testInterval, StateDir: stateDir})
	watcher.Register(ProjectRef{ID: "A", Root: "A"}, job)
	watcher.Register(ProjectRef{ID: "B", Root: "B"}, job)
	watcher.Start(context.Background())
	time.Sleep(20 * time.Millisecond)

	setHead("B", "B1")
	clock.Advance(testInterval)
	waitFor(t, "B task start", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(starts) == 1 && starts[0] == "B:B1"
	})

	clock.Advance(testInterval)
	clock.Advance(testInterval)
	waitFor(t, "A read failures", func() bool {
		headMu.Lock()
		defer headMu.Unlock()
		return failing >= 3
	})
	mu.Lock()
	for _, start := range starts {
		if start == "A:A0" {
			t.Fatalf("project A started a task despite read failures: %v", starts)
		}
	}
	mu.Unlock()

	watcher.Unregister("B")
	waitFor(t, "B task exit after unregister", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return exited["B"]
	})

	watcher.Register(ProjectRef{ID: "B", Root: "B"}, job)
	setHead("B", "B2")
	clock.Advance(testInterval)
	waitFor(t, "B2 task start", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return running["B"] == 1
	})

	done := make(chan error, 1)
	go func() {
		done <- watcher.WithExclusive("B", func(ctx context.Context) error {
			mu.Lock()
			exclusiveEntered = true
			exclusiveSawNoTask = running["B"] == 0
			mu.Unlock()
			setHead("B", "B3")
			return nil
		})
	}()
	waitFor(t, "exclusive entry", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return exclusiveEntered
	})
	if err := <-done; err != nil {
		t.Fatalf("WithExclusive: %v", err)
	}
	mu.Lock()
	if !exclusiveSawNoTask {
		t.Error("exclusive function ran while the project task was still running")
	}
	mu.Unlock()
	waitFor(t, "exclusive catch-up", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return running["B"] == 1 && len(starts) > 0 && starts[len(starts)-1] == "B:B3"
	})

	watcher.Stop()
	mu.Lock()
	if running["A"] != 0 || running["B"] != 0 {
		t.Fatalf("tasks still running after Stop: %v", running)
	}
	mu.Unlock()
}