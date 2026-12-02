package tui

import (
	"fmt"
	"strings"

	"github.com/yusiwen/tinycode/config"
	"github.com/yusiwen/tinycode/i18n"
	"github.com/yusiwen/tinycode/tool"
	"github.com/yusiwen/tinycode/types"
)

// The permission dialog's answers. "Always allow" is the only one that outlives
// the session, so its label names the file it writes: a person choosing it is
// changing a file they will otherwise never see, and the choice is only
// deliberate if that is visible when it is made.
const (
	allowOnceLabel    = "Allow once"
	allowSessionLabel = "Allow session"
	alwaysAllowPrefix = "Always allow"
)

func alwaysAllowLabel() string {
	path, err := config.UserConfigPath()
	if err != nil {
		return i18n.T("Always allow (saves to your config)")
	}
	return i18n.T("Always allow (saves to %s)", path)
}

// sandboxReport renders what actually confines file operations in this process,
// for the /sandbox command.
//
// The facts come from the tool package, where they otherwise exist only as a
// log line. Printing them here is what makes a degraded host visible to the
// person running the agent — and what a scenario can assert, since a fact that
// lives only in a tool result is never drawn on screen.
func sandboxReport() string {
	info := tool.ContainmentInfo()

	required := "no"
	if tool.HardBoundaryRequired() {
		required = "yes"
	}

	root := tool.DefaultSandbox.ProjectRoot
	if root == "" {
		root = "(unset — file fencing is off)"
	}

	var b strings.Builder
	b.WriteString("Sandbox\n")
	fmt.Fprintf(&b, i18n.T("  containment: %s\n"), info.String())
	fmt.Fprintf(&b, i18n.T("  hard boundary required: %s\n"), required)

	// Command confinement is its own capability and its own switch: a host can
	// enforce the agent's opens and still have no way to confine a subprocess.
	// The line says why when it is off, so the per-platform default (off where
	// no mechanism exists) is stated on the host it applies to rather than
	// leaving commands silently unconfined.
	fmt.Fprintf(&b, i18n.T("  command confinement: %s\n"), tool.CommandConfinementStatus())
	// The tier answers a different question: what a command runs *under*, not
	// whether the host can confine one. A run that requires the container tier
	// says so here, on the host it was configured on (roadmap C6).
	fmt.Fprintf(&b, i18n.T("  tier: %s\n"), tool.TierStatus())
	// A read-only agent narrows to the container when the host has one, so the
	// report says what a delegated explore run would actually use (roadmap C6).
	fmt.Fprintf(&b, i18n.T("  read-only agents: %s\n"), tool.ReadOnlyTierStatus())

	fmt.Fprintf(&b, i18n.T("  project root: %s\n"), root)

	// The roots come from the same resolver a run uses, so the report cannot
	// describe a writable set the fence would not grant.
	roots := tool.PolicyFor(types.SandboxWorkspaceWrite).Roots
	if len(roots) == 0 {
		b.WriteString("  writable roots: none\n")
	} else {
		b.WriteString("  writable roots:\n")
		for _, r := range roots {
			b.WriteString("    " + r + "\n")
		}
	}

	// The cache roots are the part of the writable set nobody chose by hand, so
	// the report says what grants them and what grants more. Without this line the
	// only way to learn why a toolchain's cache is writable — or why `go mod
	// download` failed on a cold one — is to read the source (issue #166).
	b.WriteString(i18n.T("  toolchain caches: granted for the toolchains installed on this host (go, cargo, npm, pnpm), " +
		"and never a directory on PATH; grant another path in your own ~/.tinycode/config.json, " +
		"under \"sandbox.allowed_path_grants\"\n"))

	// Which write guard is in force is the same kind of fact, and its omission
	// points the wrong way in `off`: a user who reads the checkpoint block and
	// concludes an overwrite needs a read has been misled (issue #391).
	switch tool.WriteGuardMode() {
	case tool.WriteGuardOff:
		b.WriteString(i18n.T("  write guard: off — an overwrite needs no read\n"))
	case tool.WriteGuardRequireRead:
		b.WriteString(i18n.T("  write guard: require_read — an existing file must be read first\n"))
	default:
		b.WriteString(i18n.T("  write guard: partial — an overwrite from a partial read is refused\n"))
	}

	// What can be undone is part of the safety posture this command reports, and
	// the line that matters is the one naming what is *not* captured: a user who
	// reads "checkpoints" and assumes their bash edits are recoverable has been
	// misled by omission (issue #234).
	// The checkpoint block: what is kept, what it covers, and the half a user
	// would otherwise assume. The tool layer returns the numbers and the
	// interface writes the words, so these lines are translated like the ones
	// above them (issue #396).
	stats := tool.CheckpointStatsNow()
	switch {
	case stats.Dir == "":
		b.WriteString(i18n.T("  checkpoints: unavailable (no home directory, so no write can be recorded)\n"))
	case stats.Err != nil:
		b.WriteString(i18n.T("  checkpoints: %s (unreadable: %v)\n", stats.Dir, stats.Err))
	default:
		b.WriteString(i18n.T("  checkpoints: %s\n", stats.Dir))
		b.WriteString(i18n.T("    %d call(s) kept, %d still undoable; the newest %d calls and %d MiB are kept, oldest undone calls first\n",
			stats.Calls, stats.Undoable, stats.MaxCalls, stats.MaxBytesMiB))
		b.WriteString(i18n.T("    file tools: recorded before every write\n"))
		b.WriteString(i18n.T("    bash commands: recorded from a snapshot of the project tree taken before the command\n"))
		b.WriteString(i18n.T("    not captured: paths outside the project root, files over %d MiB, and effects outside the filesystem\n", stats.MaxFileMiB))
	}

	return b.String()
}
