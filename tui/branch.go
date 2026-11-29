package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/yusiwen/tinycode/i18n"
	"github.com/yusiwen/tinycode/session"
)

// sessionTreeText renders the branch forest for /session: the same shape
// --list-sessions shows, marked so the branch this TUI is on is visible, and
// with the fork point where the CLI shows the last-active time.
//
// The tree is the point of the view: before it, a branch could only be told
// apart from its parent by decoding the id, which is not the authoritative link
// (roadmap H3).
func sessionTreeText(store *session.Store, current string) string {
	roots := store.Tree()
	if len(roots) == 0 {
		return i18n.T("No saved sessions.")
	}
	var b strings.Builder
	b.WriteString(i18n.T("Sessions and branches:\n"))
	session.Walk(roots, func(n *session.Node) {
		mark := " "
		if n.ID == current {
			mark = "*"
		}
		title := n.Title
		if title == "" {
			title = i18n.T("(no title)")
		}
		detail := i18n.T("%d msgs", n.MessageCount)
		switch {
		case n.Orphan:
			detail += i18n.T(", parent %s missing", n.ParentSessionID)
		case n.Cycle:
			detail += i18n.T(", parent %s: cycle broken", n.ParentSessionID)
		case n.ParentSessionID != "":
			detail += i18n.T(", forked at %d", n.ForkAt)
		}
		// The guides go inside the id column so the titles line up at every depth.
		fmt.Fprintf(&b, "%s %-34s %s (%s)\n", mark, n.Indent+n.Connector+n.ID, title, detail)
	})
	return strings.TrimRight(b.String(), "\n")
}

// FormatComparison renders /compare -- and the command line's --compare, which
// must answer the same two questions: where the two branch chains meet, and
// where their transcripts stop agreeing. The two are reported separately because
// they can disagree — a fork copies its parent's transcript, but a drop, a
// compaction or an edited file can leave the records saying something the link
// does not.
func FormatComparison(c *session.Comparison) string {
	var b strings.Builder
	b.WriteString(i18n.T("Branch comparison\n"))
	fmt.Fprintf(&b, i18n.T("  a  %-30s %s (%d msgs)\n"), c.A.ID, branchTitle(c.A.Title), c.A.MessageCount)
	fmt.Fprintf(&b, i18n.T("  b  %-30s %s (%d msgs)\n"), c.B.ID, branchTitle(c.B.Title), c.B.MessageCount)

	switch {
	case c.CommonAncestor == "":
		b.WriteString(i18n.T("  common ancestor  none: the two sessions are not related\n"))
	case c.AncestorOf == "a":
		fmt.Fprintf(&b, i18n.T("  common ancestor  %s: a is an ancestor of b\n"), c.CommonAncestor)
	case c.AncestorOf == "b":
		fmt.Fprintf(&b, i18n.T("  common ancestor  %s: b is an ancestor of a\n"), c.CommonAncestor)
	default:
		fmt.Fprintf(&b, i18n.T("  common ancestor  %s: siblings\n"), c.CommonAncestor)
	}
	for _, f := range c.Forks {
		fmt.Fprintf(&b, i18n.T("  fork             %s forked at message %d\n"), f.ID, f.At)
	}
	noun := i18n.T("messages")
	if c.CommonPrefix == 1 {
		noun = i18n.T("message")
	}
	fmt.Fprintf(&b, i18n.T("  common prefix    %d %s identical\n"), c.CommonPrefix, noun)
	switch {
	case c.AFirstDiff == "" && c.BFirstDiff == "":
		b.WriteString(i18n.T("  transcripts      identical\n"))
	default:
		if c.AFirstDiff == "" {
			fmt.Fprintf(&b, i18n.T("  a ends at        message %d\n"), c.CommonPrefix)
		} else {
			fmt.Fprintf(&b, i18n.T("  a then           %s\n"), c.AFirstDiff)
		}
		if c.BFirstDiff == "" {
			fmt.Fprintf(&b, i18n.T("  b ends at        message %d\n"), c.CommonPrefix)
		} else {
			fmt.Fprintf(&b, i18n.T("  b then           %s\n"), c.BFirstDiff)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func branchTitle(title string) string {
	if title == "" {
		return i18n.T("(no title)")
	}
	return title
}

// forkPointLimit is how many of the newest messages /fork ? lists. A long
// conversation cannot be addressed on one screen, and the point of the listing
// is the tail the user is about to fork from.
const forkPointLimit = 20

// parseForkArgs reads /fork's arguments: an optional @<n> fork point, an
// optional label, or "?" for the listing. A missing fork point comes back as -1,
// which the caller reads as "the newest message".
//
// @ cannot appear in a session id or a fork label (session.ValidateID), so an
// argument starting with @ is never ambiguous with a label: "/fork 5" is still
// the label "5", which is what it meant before this syntax existed.
func parseForkArgs(args []string) (at int, label string, list bool, err error) {
	at = -1
	for _, arg := range args {
		switch {
		case arg == "?":
			list = true
		case strings.HasPrefix(arg, "@"):
			if at >= 0 {
				return 0, "", false, errors.New(i18n.T("Only one fork point is allowed."))
			}
			n, convErr := strconv.Atoi(arg[1:])
			if convErr != nil || n < 1 {
				return 0, "", false, errors.New(i18n.T("Invalid fork point %q: use a message number from /fork ?", arg))
			}
			at = n
		default:
			if label != "" {
				return 0, "", false, errors.New(i18n.T("Only one fork label is allowed."))
			}
			label = arg
		}
	}
	if list && (at >= 0 || label != "") {
		return 0, "", false, errors.New(i18n.T("Use /fork ? on its own: it lists the fork points."))
	}
	return at, label, list, nil
}

// formatForkPoints renders what /fork ? shows: the message number @n takes, the
// role, and a one-line preview. Numbers are 1-based and count messages kept,
// the same quantity /fork @n accepts, so "@3" keeps messages 1 to 3.
func formatForkPoints(messages []chatMessage) string {
	if len(messages) == 0 {
		return i18n.T("This session has no messages yet.")
	}
	start := 0
	if len(messages) > forkPointLimit {
		start = len(messages) - forkPointLimit
	}
	var b strings.Builder
	b.WriteString(i18n.T("Fork points (the last %d of %d messages; @n keeps the first n):", len(messages)-start, len(messages)))
	b.WriteString("\n")
	for i := start; i < len(messages); i++ {
		fmt.Fprintf(&b, "  %3d  %-9s %s\n", i+1, messages[i].Role, forkPointPreview(messages[i].Content))
	}
	return strings.TrimRight(b.String(), "\n")
}

// forkPointPreview turns a message into the single line /fork ? shows: its first
// line, trimmed, and cut at 60 runes with an ellipsis when it was cut.
func forkPointPreview(content string) string {
	line := content
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return i18n.T("(empty)")
	}
	const limit = 60
	if r := []rune(line); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return line
}
