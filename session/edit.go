package session

import (
	"fmt"
	"os"

	"github.com/yusiwen/tinycode/internal/readstate"
)

// Rename rewrites a session's id: the file name, the id field, and the
// parent_session link of every session that named it. The id is not the link
// (see Tree), so children keep their own ids; only their link changes.
//
// It returns the renamed session and the number of branches re-linked. Every
// refusal — an unknown session, an id that is already taken, an illegal id, an
// id equal to the old one — happens before the first write, so the store is
// untouched when one fires.
func (st *Store) Rename(oldID, newID string) (*Session, int, error) {
	if err := ValidateID(newID); err != nil {
		return nil, 0, fmt.Errorf("new session id: %w", err)
	}
	if oldID == newID {
		return nil, 0, fmt.Errorf("session %q already has that id", oldID)
	}
	oldPath, err := pathFor(st.Dir, oldID)
	if err != nil {
		return nil, 0, err
	}
	if _, err := os.Stat(oldPath); err != nil {
		return nil, 0, fmt.Errorf("load session %q: %w", oldID, err)
	}
	newPath, err := pathFor(st.Dir, newID)
	if err != nil {
		return nil, 0, err
	}
	if _, err := os.Stat(newPath); err == nil {
		return nil, 0, fmt.Errorf("session %q already exists", newID)
	}

	s, err := st.Load(oldID)
	if err != nil {
		return nil, 0, fmt.Errorf("load session %q: %w", oldID, err)
	}
	s.ID = newID
	// The session now lives at another path, so the digest of the old file says
	// nothing about the new one: the rename is not a foreign write.
	s.resetFileBase()
	// Flush rewrites the field from the live store, which is keyed by the new id
	// and therefore empty. Carry the observations across explicitly, or a rename
	// would silently disarm the guard for the session being renamed (issue #389).
	readstate.Restore(newID, s.Observations)
	if err := s.Flush(); err != nil {
		return nil, 0, fmt.Errorf("write session %q: %w", newID, err)
	}
	if err := os.Remove(oldPath); err != nil {
		return nil, 0, fmt.Errorf("remove old session file: %w", err)
	}

	relinked := 0
	for _, info := range st.List() {
		if info.ParentSessionID != oldID {
			continue
		}
		child, err := st.Load(info.ID)
		if err != nil {
			return s, relinked, fmt.Errorf("re-link branch %q: %w", info.ID, err)
		}
		child.ParentSessionID = newID
		if err := child.Flush(); err != nil {
			return s, relinked, fmt.Errorf("re-link branch %q: %w", info.ID, err)
		}
		relinked++
	}
	return s, relinked, nil
}

// SetParent re-attaches a session in the branch forest: it records parentID as
// the session's parent and forkAt (messages kept) as the point below it. A
// negative forkAt means the parent's newest saved message.
//
// The transcripts are never rewritten. A re-parented branch can therefore
// disagree with its new link, and Compare reports that disagreement from the
// transcripts rather than letting the link paper over it.
//
// Every refusal — a missing session, self-parenting, a cycle, a fork point
// outside the parent's messages — happens before the first write.
func (st *Store) SetParent(childID, parentID string, forkAt int) (int, error) {
	if childID == parentID {
		return 0, fmt.Errorf("session %q cannot be its own parent", childID)
	}
	child, err := st.Load(childID)
	if err != nil {
		return 0, fmt.Errorf("load session %q: %w", childID, err)
	}
	parent, err := st.Load(parentID)
	if err != nil {
		return 0, fmt.Errorf("load parent %q: %w", parentID, err)
	}
	if len(parent.Messages) == 0 {
		return 0, fmt.Errorf("parent %q has no messages", parentID)
	}
	if forkAt < 0 {
		forkAt = len(parent.Messages)
	}
	if forkAt < 1 || forkAt > len(parent.Messages) {
		return 0, fmt.Errorf("fork point %d is outside parent %q's %d messages", forkAt, parentID, len(parent.Messages))
	}
	// A cycle is a parent chain that comes back to the child. A chain that ends
	// at a file which is gone is an orphan, not a cycle; the walk stops there.
	for id := parentID; id != ""; {
		if id == childID {
			return 0, fmt.Errorf("re-parenting %q under %q would create a cycle", childID, parentID)
		}
		next, err := st.Load(id)
		if err != nil {
			break
		}
		id = next.ParentSessionID
	}
	child.ParentSessionID = parentID
	child.ForkAt = forkAt
	if err := child.Flush(); err != nil {
		return 0, fmt.Errorf("write session %q: %w", childID, err)
	}
	return forkAt, nil
}
