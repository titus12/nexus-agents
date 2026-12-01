package projectjobs

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	defaultPollInterval = 30 * time.Second
	cancelWaitTimeout   = 30 * time.Second
)

func logf(format string, args ...any) {
	log.Printf("[projectjobs] "+format, args...)
}

type ProjectRef struct {
	ID   string
	Root string
}

type Job func(ctx context.Context, project ProjectRef, head string) error

type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

type WatcherOptions struct {
	Clock      Clock
	HeadReader HeadReader
	Interval   time.Duration
	StateDir   string
}

type Watcher struct {
	clock    Clock
	head     HeadReader
	interval time.Duration
	stateDir string

	root       context.Context
	cancelRoot context.CancelFunc
	stopOnce   sync.Once
	stopped    chan struct{}

	mu       sync.Mutex
	projects map[string]*projectState
	started  bool

	wg sync.WaitGroup
}

type projectState struct {
	ref  ProjectRef
	jobs []Job

	mu            sync.Mutex
	baselineSet   bool
	lastProcessed string
	activeHead    string
	cancel        context.CancelFunc
	done          chan struct{}
	paused        bool
	loopStarted   bool
	loopCancel    context.CancelFunc
	loopDone      chan struct{}
}

func NewWatcher(opts WatcherOptions) *Watcher {
	clock := opts.Clock
	if clock == nil {
		clock = realClock{}
	}
	head := opts.HeadReader
	if head == nil {
		head = GitHeadReader{}
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = defaultPollInterval
	}
	stateDir := opts.StateDir
	if stateDir == "" {
		stateDir = filepath.Join(os.TempDir(), "nexus-projectjobs")
	}
	root, cancel := context.WithCancel(context.Background())
	return &Watcher{
		clock:      clock,
		head:       head,
		interval:   interval,
		stateDir:   stateDir,
		root:       root,
		cancelRoot: cancel,
		stopped:    make(chan struct{}),
		projects:   map[string]*projectState{},
	}
}

func (w *Watcher) Start(parent context.Context) {
	if w == nil {
		return
	}
	if parent == nil {
		parent = context.Background()
	}
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return
	}
	w.started = true
	var toStart []*projectState
	for _, state := range w.projects {
		if !state.loopStarted {
			state.loopStarted = true
			toStart = append(toStart, state)
		}
	}
	w.mu.Unlock()

	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		select {
		case <-parent.Done():
			w.cancelRoot()
		case <-w.stopped:
		case <-w.root.Done():
		}
	}()

	for _, state := range toStart {
		w.startLoop(state)
	}
}

func (w *Watcher) Stop() {
	if w == nil {
		return
	}
	w.stopOnce.Do(func() {
		close(w.stopped)
		w.cancelRoot()
	})
	w.wg.Wait()
}

func (w *Watcher) Register(project ProjectRef, jobs ...Job) {
	if w == nil || project.ID == "" {
		return
	}
	w.mu.Lock()
	state := w.projects[project.ID]
	if state == nil {
		state = &projectState{}
		if head, ok := w.loadHead(project.ID); ok {
			state.baselineSet = true
			state.lastProcessed = head
		}
		w.projects[project.ID] = state
	}
	state.ref = project
	state.jobs = append([]Job(nil), jobs...)
	needsLoop := w.started && !state.loopStarted
	if needsLoop {
		state.loopStarted = true
	}
	w.mu.Unlock()

	if needsLoop {
		w.startLoop(state)
	}

	head, err := w.head.Read(w.root, project.Root)
	if err != nil {
		logf("register head read project=%s error=%v", project.ID, err)
		return
	}
	state.mu.Lock()
	if !state.baselineSet {
		state.baselineSet = true
		if state.activeHead == "" {
			state.lastProcessed = head
		}
		w.persistHead(project.ID, head)
		state.mu.Unlock()
		return
	}
	if !state.paused && state.activeHead == "" && head != state.lastProcessed {
		w.startLocked(state, head)
	}
	state.mu.Unlock()
}

func (w *Watcher) Unregister(projectID string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	state := w.projects[projectID]
	delete(w.projects, projectID)
	w.mu.Unlock()
	if state == nil {
		return
	}
	state.mu.Lock()
	state.paused = true
	loopCancel := state.loopCancel
	loopDone := state.loopDone
	cancel := state.cancel
	done := state.done
	state.mu.Unlock()

	if loopCancel != nil {
		loopCancel()
	}
	if loopDone != nil {
		<-loopDone
	}
	if cancel != nil {
		cancel()
		w.waitForTask(done)
	}
}

func (w *Watcher) TriggerNow(projectID string) {
	if w == nil {
		return
	}
	state := w.project(projectID)
	if state == nil {
		return
	}
	state.mu.Lock()
	ref := state.ref
	state.mu.Unlock()
	head, err := w.head.Read(w.root, ref.Root)
	if err != nil {
		logf("trigger head read project=%s error=%v", projectID, err)
		return
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.paused || len(state.jobs) == 0 {
		return
	}
	w.startLocked(state, head)
}

func (w *Watcher) WithExclusive(projectID string, fn func(ctx context.Context) error) error {
	if fn == nil {
		return nil
	}
	state := w.project(projectID)
	if state == nil {
		return fn(w.root)
	}
	state.mu.Lock()
	state.paused = true
	cancel := state.cancel
	done := state.done
	state.mu.Unlock()
	if cancel != nil {
		cancel()
		w.waitForTask(done)
	}
	err := fn(w.root)

	state.mu.Lock()
	state.paused = false
	hasJobs := len(state.jobs) > 0
	state.mu.Unlock()
	if hasJobs {
		w.TriggerNow(projectID)
	}
	return err
}

func (w *Watcher) project(projectID string) *projectState {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.projects[projectID]
}

func (w *Watcher) startLoop(state *projectState) {
	ctx, cancel := context.WithCancel(w.root)
	done := make(chan struct{})
	state.mu.Lock()
	state.loopCancel = cancel
	state.loopDone = done
	state.mu.Unlock()

	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.clock.After(w.interval):
			}
			w.tick(ctx, state)
		}
	}()
}

func (w *Watcher) tick(ctx context.Context, state *projectState) {
	state.mu.Lock()
	if state.paused {
		state.mu.Unlock()
		return
	}
	ref := state.ref
	state.mu.Unlock()

	head, err := w.head.Read(ctx, ref.Root)
	if err != nil {
		logf("head read project=%s error=%v", ref.ID, err)
		return
	}

	state.mu.Lock()
	defer state.mu.Unlock()
	if state.paused {
		return
	}
	if !state.baselineSet {
		state.baselineSet = true
		state.lastProcessed = head
		w.persistHead(ref.ID, head)
		return
	}
	if head == state.activeHead {
		return
	}
	if state.activeHead == "" && head == state.lastProcessed {
		return
	}
	w.startLocked(state, head)
}

func (w *Watcher) startLocked(state *projectState, head string) {
	if state.cancel != nil {
		state.cancel()
		done := state.done
		state.mu.Unlock()
		w.waitForTask(done)
		state.mu.Lock()
	}
	state.activeHead = head
	if len(state.jobs) == 0 {
		state.activeHead = ""
		state.lastProcessed = head
		w.persistHead(state.ref.ID, head)
		return
	}
	ctx, cancel := context.WithCancel(w.root)
	done := make(chan struct{})
	state.cancel = cancel
	state.done = done
	jobs := append([]Job(nil), state.jobs...)
	ref := state.ref

	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		for _, job := range jobs {
			if ctx.Err() != nil {
				break
			}
			if err := job(ctx, ref, head); err != nil {
				logf("job project=%s head=%s error=%v", ref.ID, head, err)
			}
		}
		completed := ctx.Err() == nil
		close(done)
		if !completed {
			return
		}
		state.mu.Lock()
		if state.activeHead == head {
			state.activeHead = ""
			state.lastProcessed = head
			w.persistHead(ref.ID, head)
		}
		state.mu.Unlock()
	}()
}

func (w *Watcher) waitForTask(done chan struct{}) {
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-w.root.Done():
	case <-w.clock.After(cancelWaitTimeout):
		logf("canceling task did not exit within %s; continuing", cancelWaitTimeout)
	}
}

func (w *Watcher) loadHead(projectID string) (string, bool) {
	data, err := os.ReadFile(w.headsPath())
	if err != nil {
		return "", false
	}
	var stored map[string]string
	if err := json.Unmarshal(data, &stored); err != nil {
		return "", false
	}
	head, ok := stored[projectID]
	return head, ok && head != ""
}

func (w *Watcher) persistHead(projectID, head string) {
	path := w.headsPath()
	stored := map[string]string{}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &stored)
	}
	stored[projectID] = head
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		logf("head state encode project=%s error=%v", projectID, err)
		return
	}
	if err := writeFileAtomic(path, data); err != nil {
		logf("head state save project=%s error=%v", projectID, err)
	}
}

func (w *Watcher) headsPath() string {
	return filepath.Join(w.stateDir, "heads.json")
}