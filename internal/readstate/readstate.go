// Package readstate remembers which bytes of which files a session has actually
// seen, so a full-file replacement can be refused when its payload cannot be
// justified by that view (issue #387).
//
// Two properties are deliberate:
//
//   - It fails open on unknown state. A session that never read a file, a
//     resumed session, a fresh sub-agent and a file read with `cat` are all
//     indistinguishable from "nothing to assert", and refusing those writes
//     would change the agent's behaviour far more than the loss it prevents.
//     Only an observation that exists and provably does not cover the file can
//     refuse a write.
//   - It is per process and in memory. An observation is worth having only
//     while the session that made it is the one writing; a resumed session
//     re-reads instead of inheriting a claim it cannot verify.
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

type entry struct {
	checksum  string
	total     int
	ranges    []Range
	truncated bool
}

var (
	mu   sync.Mutex
	seen = map[string]entry{}
)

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

// key is the (scope, path) identity of one observation. A context without a
// tool-call scope records nothing, which keeps direct callers — tests and the
// tools' own helpers — behaving as before.
func key(ctx context.Context, path string) (string, bool) {
	scope, ok := types.ToolCallScopeFrom(ctx)
	if !ok {
		return "", false
	}
	canonical := Canonical(path)
	if canonical == "" {
		return "", false
	}
	return scope.Session + "\x00" + scope.Task + "\x00" + canonical, true
}

// Note records that lines [start, end] of total were read at checksum. A read
// at a different checksum replaces the record: the old view no longer describes
// the file, and keeping it would only manufacture a stale verdict later.
func Note(ctx context.Context, path, checksum string, start, end, total int) {
	k, ok := key(ctx, path)
	if !ok || total < 1 || start < 1 || end < start {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	e, found := seen[k]
	if !found || e.checksum != checksum || e.truncated {
		e = entry{checksum: checksum}
	}
	e.total = total
	e.ranges = merge(append(e.ranges, Range{Start: start, End: end}), total)
	e.truncated = false
	seen[k] = e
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
	k, ok := key(ctx, path)
	if !ok || total < 1 {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	e, found := seen[k]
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
	seen[k] = e
}

// Clear forgets a path. A bounded edit changes bytes the model's view no longer
// describes, so the next full-file write has to re-read rather than reason from
// a view that the edit moved underneath it.
func Clear(ctx context.Context, path string) {
	k, ok := key(ctx, path)
	if !ok {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	delete(seen, k)
}

// Truncate records that a read of the path was cut before the model saw it. It
// replaces any coverage claim, including a complete one, because after the cut
// there is no defensible answer to "what has this session seen".
func Truncate(ctx context.Context, path string) {
	k, ok := key(ctx, path)
	if !ok {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	seen[k] = entry{truncated: true}
	boundLocked()
}

// Check judges a full-file replacement of path whose current bytes hash to
// checksum. It performs no I/O.
func Check(ctx context.Context, path, checksum string) Verdict {
	k, ok := key(ctx, path)
	if !ok {
		return Verdict{Status: Unobserved}
	}
	mu.Lock()
	e, found := seen[k]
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

// Reset drops every observation. Tests use it; nothing in production should
// need to, because the store is scoped and bounded.
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	seen = map[string]entry{}
}

// boundLocked keeps the store from growing with the session count. Called with
// mu held.
func boundLocked() {
	if len(seen) <= maxEntries {
		return
	}
	seen = map[string]entry{}
	tlog.Warn("readstate", "dropped", "reason", strconv.Itoa(maxEntries)+" observations exceeded; the write guard stops knowing, which is the same fail-open state as a resumed session")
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
