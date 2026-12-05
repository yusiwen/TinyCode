package serve

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/yusiwen/tinycode/sessionrun"
	"github.com/yusiwen/tinycode/types"
)

// runEvent is one SSE event ready to write: its name and the JSON envelope a
// client receives on the data line.
type runEvent struct {
	name string
	seq  int
	data []byte
}

// run is one accepted run: the journal a stream replays, the signal a waiting
// stream wakes on, and the cancel the stream owns once it disconnects.
type run struct {
	id   string
	now  func() time.Time
	ctx  context.Context
	stop context.CancelFunc

	mu       sync.Mutex
	events   []runEvent
	seq      int
	finished bool
	attached bool
	info     sessionrun.RunInfo

	wake chan struct{}
	done chan struct{}

	// started closes when the run's session exists; early receives a failure
	// that happened before that, so the POST can answer instead of waiting.
	started chan struct{}
	early   chan error
}

func newRun(id string, now func() time.Time, ctx context.Context) *run {
	ctx, cancel := context.WithCancel(ctx)
	return &run{
		id:      id,
		now:     now,
		ctx:     ctx,
		stop:    cancel,
		wake:    make(chan struct{}, 1),
		done:    make(chan struct{}),
		started: make(chan struct{}),
		early:   make(chan error, 1),
	}
}

// emit appends one event to the journal under the run's mutex, so seq is
// monotonic and the envelope's id matches the SSE id line.
func (r *run) emit(name string, payload map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	envelope := map[string]any{
		"v":      1,
		"run_id": r.id,
		"seq":    r.seq,
		"ts":     r.now().UTC().Format(time.RFC3339Nano),
		"type":   name,
	}
	for key, value := range payload {
		envelope[key] = value
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		// The envelope is a map of strings, numbers and bytes we produced; a
		// marshal failure would be a programming error, and dropping the event
		// is still better than writing a half line.
		return
	}
	r.events = append(r.events, runEvent{name: name, seq: r.seq, data: data})
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// start records the run's identity and emits run.start. It is called by the
// session run once the session and the agent exist.
func (r *run) start(info sessionrun.RunInfo) {
	r.mu.Lock()
	r.info = info
	r.mu.Unlock()
	r.emit("run.start", map[string]any{
		"session_id":   info.SessionID,
		"model":        info.Model,
		"provider":     info.Provider,
		"mode":         info.Mode,
		"project_root": info.ProjectRoot,
		"grants":       info.Grants,
	})
	close(r.started)
}

// finish emits run.end, marks the journal complete and wakes every stream so it
// can drain and close.
func (r *run) finish(stop string, steps int) {
	r.emit("run.end", map[string]any{"stop_reason": stop, "steps": steps})
	r.mu.Lock()
	r.finished = true
	r.mu.Unlock()
	close(r.done)
}

// snapshot returns the events after cursor and whether the run has finished.
func (r *run) snapshot(cursor int) ([]runEvent, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cursor > len(r.events) {
		cursor = len(r.events)
	}
	out := append([]runEvent(nil), r.events[cursor:]...)
	return out, r.finished
}

// attach returns the cursor a stream starts at: the journal's beginning for the
// first stream of a run (the handshake after POST), and the current end for a
// later one (design §5: a reconnect sees only what happened after it).
func (r *run) attach() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.attached {
		return len(r.events)
	}
	r.attached = true
	return 0
}

// cancelled reports whether the Cancel endpoint already ended the run.
func (r *run) cancelled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.finished
}

// sessionID is what the POST answers with.
func (r *run) sessionID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.info.SessionID
}

// registry holds the accepted runs. v1 admits one at a time; the gate is what
// makes 409 a policy answer rather than a mutex accident (design §10).
type registry struct {
	mu     sync.Mutex
	active *run
	runs   map[string]*run
}

func newRegistry() *registry {
	return &registry{runs: map[string]*run{}}
}

// admit accepts r, or returns the run that is already active.
func (g *registry) admit(r *run) (*run, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active != nil {
		return g.active, false
	}
	g.active = r
	g.runs[r.id] = r
	return nil, true
}

func (g *registry) release(r *run) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active == r {
		g.active = nil
	}
}

func (g *registry) get(id string) *run {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.runs[id]
}

// cancelActive stops the run in flight, if any. Server shutdown uses it: a run
// nobody can observe is not one to leave running (design §6).
func (g *registry) cancelActive() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active != nil {
		g.active.stop()
	}
}

// activeRun returns the run in flight, or nil.
func (g *registry) activeRun() *run {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active
}

// toolPayload maps the agent's tool event to the wire fields §5 names.
func toolPayload(event types.RunEvent) map[string]any {
	switch event.Type {
	case types.RunEventToolCall:
		return map[string]any{"call_id": event.CallID, "name": event.Name}
	case types.RunEventToolResult:
		return map[string]any{"call_id": event.CallID, "status": event.Status, "bytes": event.Bytes}
	case types.RunEventStepDone:
		return map[string]any{"step": event.Step}
	default:
		return map[string]any{"name": event.Name}
	}
}
