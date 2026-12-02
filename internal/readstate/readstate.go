// Package readstate remembers which bytes of which files a session has actually
// seen, so a full-file replacement can be refused when its payload cannot be
// justified by that view (issue #387).
//
// Two properties are deliberate:
//
//   - It fails open on unknown state. A file this session never read, one read
//     with `cat`, a cleared store: none of them can be judged, and refusing
//     those writes would change the agent's behaviour far more than the loss it
//     prevents. Only an observation that exists and provably does not cover the
//     file can refuse a write.
//   - The record belongs to the session, and travels in its file. It is written
//     on every save and restored where a session is adopted (issue #389), so a
//     resume keeps the guard; a branch starts without one. What a session was
//     only loaded-and-re-saved for — a rename re-linking it — keeps the field it
//     came with rather than being overwritten by an empty snapshot.
package readstate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"sort"
	"strconv"
	"sync"

	"github.com/yusiwen/tinycode/tlog"
	"github.com/yusiwen/tinycode/types"
)

// Range is an inclusive, 1-based line window.
type Range struct {
	Start int
	End   int
}

// Status is what the store can assert about a target.
type Status int

const (
	// Unobserved means this scope has no record for the path, so nothing can be
	// asserted and a write proceeds (fail open).
	Unobserved Status = iota
	// Complete means the recorded windows cover every line at the recorded
	// checksum.
	Complete
	// Partial means something was read, but not every line.
	Partial
	// Truncated means a read of the path was cut by the harness before it
	// reached the model, so no window can be claimed at all.
	Truncated
	// Stale means the bytes on disk no longer match the recorded checksum.
	Stale
)

// Verdict is one judgement about a target.
type Verdict struct {
	Status  Status
	Total   int
	Covered []Range
	Missing []Range
}

// maxEntries bounds the store. Exceeding it drops everything rather than
// evicting one entry: the degradation has to be "the guard stops knowing" and
// never "the guard refuses a write nobody can satisfy", which is what an
// arbitrary single eviction would produce for exactly one unlucky path.
const maxEntries = 4096

// maxPersisted bounds what one session file carries. A long session touches
// many paths and the session file is rewritten every turn, so only the most
// recently used entries travel; the rest are re-read after a resume, which is
// the same fail-open state as never having read them.
const maxPersisted = 512

type entry struct {
	session   string
	task      string
	path      string
	checksum  string
	total     int
	ranges    []Range
	truncated bool
	// seq orders entries by last use, so a snapshot can keep the newest ones
	// without depending on map order.
	seq uint64
}

var (
	mu      sync.Mutex
	seen    = map[string]entry{}
	adopted = map[string]bool{}
	nextSeq uint64
)

// Observation is one path's view as it travels in a session file. The fields
// are exported and tagged because this is a wire format: a renamed field is a
// silent loss of every session's record.
type Observation struct {
	Path      string   `json:"path"`
	SHA256    string   `json:"sha256"`
	Total     int      `json:"total"`
	Windows   [][2]int `json:"windows"`
	Truncated bool     `json:"truncated,omitempty"`
}

func stamp() uint64 {
	nextSeq++
	return nextSeq
}

// Canonical turns a tool argument into the key every reader and writer of the
// same file agrees on. It is deliberately lexical (absolute + clean, no
// symlink resolution and no sandbox lookup): the callers that record and the
// callers that check must be able to compute it without I/O.
func Canonical(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return abs
}

// Sum is the content checksum an observation is anchored to.
func Sum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// target is the (scope, path) identity of one observation. A context without a
// tool-call scope records nothing, which keeps direct callers — tests and the
// tools' own helpers — behaving as before.
type target struct {
	key     string
	session string
	task    string
	path    string
}

func keyFor(ctx context.Context, path string) (target, bool) {
	scope, ok := types.ToolCallScopeFrom(ctx)
	if !ok {
		return target{}, false
	}
	canonical := Canonical(path)
	if canonical == "" {
		return target{}, false
	}
	return target{
		key:     scope.Session + "\x00" + scope.Task + "\x00" + canonical,
		session: scope.Session,
		task:    scope.Task,
		path:    canonical,
	}, true
}

// Note records that lines [start, end] of total were read at checksum. A read
// at a different checksum replaces the record: the old view no longer describes
// the file, and keeping it would only manufacture a stale verdict later.
func Note(ctx context.Context, path, checksum string, start, end, total int) {
	t, ok := keyFor(ctx, path)
	if !ok || total < 1 || start < 1 || end < start {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	e, found := seen[t.key]
	if !found || e.checksum != checksum || e.truncated {
		e = entry{}
	}
	e.session, e.task, e.path = t.session, t.task, t.path
	e.checksum = checksum
	e.total = total
	e.ranges = merge(append(e.ranges, Range{Start: start, End: end}), total)
	e.truncated = false
	e.seq = stamp()
	seen[t.key] = e
	boundLocked()
}

// NoteComplete records a view of every line: what a read that returned the
// whole file observed, and what a write of that whole file implies.
func NoteComplete(ctx context.Context, path, checksum string, total int) {
	Note(ctx, path, checksum, 1, total, total)
}

// Reanchor records that an edit this session made changed the file, without
// widening what the session has seen: a view that covered every line stays
// complete (the model knows the file plus the change it asked for), and a
// windowed view stays a window. Calling this after a bounded edit is what keeps
// a later full-file write from being judged stale against bytes the session has
// already accounted for.
func Reanchor(ctx context.Context, path, checksum string, total int) {
	t, ok := keyFor(ctx, path)
	if !ok || total < 1 {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	e, found := seen[t.key]
	if !found || e.truncated {
		return
	}
	covered := normalize(e.ranges, e.total)
	complete := len(missing(covered, e.total)) == 0
	e.checksum = checksum
	e.total = total
	if complete {
		e.ranges = []Range{{Start: 1, End: total}}
	} else {
		e.ranges = normalize(covered, total)
	}
	e.seq = stamp()
	seen[t.key] = e
}

// Clear forgets a path. A bounded edit changes bytes the model's view no longer
// describes, so the next full-file write has to re-read rather than reason from
// a view that the edit moved underneath it.
func Clear(ctx context.Context, path string) {
	t, ok := keyFor(ctx, path)
	if !ok {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	delete(seen, t.key)
}

// Truncate records that a read of the path was cut before the model saw it. It
// replaces any coverage claim, including a complete one, because after the cut
// there is no defensible answer to "what has this session seen".
func Truncate(ctx context.Context, path string) {
	t, ok := keyFor(ctx, path)
	if !ok {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	seen[t.key] = entry{session: t.session, task: t.task, path: t.path, truncated: true}
	boundLocked()
}

// Check judges a full-file replacement of path whose current bytes hash to
// checksum. It performs no I/O.
func Check(ctx context.Context, path, checksum string) Verdict {
	t, ok := keyFor(ctx, path)
	if !ok {
		return Verdict{Status: Unobserved}
	}
	mu.Lock()
	e, found := seen[t.key]
	mu.Unlock()
	if !found {
		return Verdict{Status: Unobserved}
	}
	if e.truncated {
		return Verdict{Status: Truncated}
	}
	covered := normalize(e.ranges, e.total)
	if e.checksum != checksum {
		return Verdict{Status: Stale, Total: e.total, Covered: covered, Missing: missing(covered, e.total)}
	}
	miss := missing(covered, e.total)
	if len(miss) == 0 {
		return Verdict{Status: Complete, Total: e.total, Covered: covered}
	}
	return Verdict{Status: Partial, Total: e.total, Covered: covered, Missing: miss}
}

// Snapshot returns this session's own observations, newest first, for the
// session file. Two kinds are deliberately left out: sub-agent entries, whose
// task labels are per-run and would never match again, and truncated reads — a
// cut that happened in an earlier process is not evidence about this one, and
// restoring it would refuse a write with a remedy the model cannot perform.
func Snapshot(session string) []Observation {
	obs, _ := SnapshotFor(session)
	return obs
}

// SnapshotFor is Snapshot plus the answer to "does this process know anything
// about this session at all". A session that was merely loaded from disk and
// re-saved — a branch whose parent link a rename rewrites — must keep the field
// it came with, because a snapshot of nothing would delete a record this process
// never had a chance to observe. An adopted session counts even when its record
// is now empty: that emptiness is a fact worth persisting.
func SnapshotFor(session string) ([]Observation, bool) {
	mu.Lock()
	entries := make([]entry, 0, len(seen))
	for _, e := range seen {
		if e.task != "" || e.truncated || e.path == "" {
			continue
		}
		// An entry recorded before the session had an id belongs to this session:
		// the TUI mints its id on the first save, so the first turn's calls carry
		// an empty session. The checkpoint manifests use the same rule for the
		// same reason ("a call with no session recorded stays a candidate for any
		// session").
		if e.session != session && e.session != "" {
			continue
		}
		entries = append(entries, e)
	}
	known := adopted[session] || len(entries) > 0
	mu.Unlock()

	sort.Slice(entries, func(i, j int) bool { return entries[i].seq > entries[j].seq })
	if len(entries) > maxPersisted {
		entries = entries[:maxPersisted]
	}
	obs := make([]Observation, 0, len(entries))
	for _, e := range entries {
		windows := make([][2]int, 0, len(e.ranges))
		for _, r := range e.ranges {
			windows = append(windows, [2]int{r.Start, r.End})
		}
		obs = append(obs, Observation{
			Path:    e.path,
			SHA256:  e.checksum,
			Total:   e.total,
			Windows: windows,
		})
	}
	return obs, known
}

// Restore installs a session's observations. It replaces every entry, not only
// this session's: the TUI holds one live session, and keeping the others would
// grow the store until its bound cleared it — the guard silently switching
// itself off after a handful of session switches, which is the failure this
// store must never produce. Adoption happens between runs, so nothing else is
// live when this is called.
func Restore(session string, obs []Observation) {
	mu.Lock()
	defer mu.Unlock()
	seen = map[string]entry{}
	adopted = map[string]bool{session: true}
	// obs is newest-first; assigning from the end keeps the newest newest.
	for i := len(obs) - 1; i >= 0; i-- {
		o := obs[i]
		if o.Path == "" || o.Truncated || o.Total < 1 {
			continue
		}
		canonical := Canonical(o.Path)
		if canonical == "" {
			continue
		}
		ranges := make([]Range, 0, len(o.Windows))
		for _, w := range o.Windows {
			ranges = append(ranges, Range{Start: w[0], End: w[1]})
		}
		seen[session+"\x00"+"\x00"+canonical] = entry{
			session:  session,
			path:     canonical,
			checksum: o.SHA256,
			total:    o.Total,
			ranges:   normalize(ranges, o.Total),
			seq:      stamp(),
		}
	}
	boundLocked()
}

// Reset drops every observation. Tests use it; nothing in production should
// need to, because the store is scoped and bounded.
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	seen = map[string]entry{}
	adopted = map[string]bool{}
}

// boundLocked keeps the store from growing with the session count. Called with
// mu held.
func boundLocked() {
	if len(seen) <= maxEntries {
		return
	}
	seen = map[string]entry{}
	tlog.Warn("readstate", "dropped", "reason", strconv.Itoa(maxEntries)+" observations exceeded; the write guard stops knowing, which is the same fail-open state as a file no session read")
}

// merge unions windows, clamping them to the file and joining adjacent ones so
// "read 1-200, then 201-400" counts as one continuous view.
func merge(ranges []Range, total int) []Range {
	clamped := make([]Range, 0, len(ranges))
	for _, r := range ranges {
		if r.Start < 1 {
			r.Start = 1
		}
		if r.End > total {
			r.End = total
		}
		if r.Start > r.End {
			continue
		}
		clamped = append(clamped, r)
	}
	sort.Slice(clamped, func(i, j int) bool {
		if clamped[i].Start != clamped[j].Start {
			return clamped[i].Start < clamped[j].Start
		}
		return clamped[i].End < clamped[j].End
	})
	out := clamped[:0]
	for _, r := range clamped {
		if n := len(out); n > 0 && r.Start <= out[n-1].End+1 {
			if r.End > out[n-1].End {
				out[n-1].End = r.End
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

// normalize returns the coverage windows clamped to total.
func normalize(ranges []Range, total int) []Range {
	return merge(append([]Range(nil), ranges...), total)
}

// missing returns the line windows the covered ranges leave out.
func missing(covered []Range, total int) []Range {
	var out []Range
	next := 1
	for _, r := range covered {
		if r.Start > next {
			out = append(out, Range{Start: next, End: r.Start - 1})
		}
		if r.End+1 > next {
			next = r.End + 1
		}
	}
	if next <= total {
		out = append(out, Range{Start: next, End: total})
	}
	return out
}
