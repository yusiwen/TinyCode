# Sessions and branches

A session is one JSON file under the session directory (`~/.tinycode/sessions` by default, `--session-dir`
to point elsewhere). It holds the transcript, the model and provider route, the task list, the goal, the
branch link and what the session has read (the write guard's record — see
[docs/checkpoints.md](checkpoints.md)); writes go through a temporary file and a rename, so a crash
cannot leave half a transcript behind, and the file is created `0600`.

The CLI can resume (`--resume`), list (`--list-sessions`), search (`--search-sessions`), export
(`--export-session`), branch (`--fork`), compare (`--compare`), rename (`--rename-session`), re-parent
(`--reparent`) and delete (`--delete-session`) a session. The TUI owns the interactive side: `/session` switches, `/fork` branches and `/compare`
relates two branches. This page documents the branch view and the comparison; the file format is the
`session.Session` struct.

## Branches

`/fork [@n] [label]` copies the conversation into a new session and switches to it. Without `@n` it
copies everything, up to the newest message; `@n` keeps the first n messages instead. n is 1-based and
counts what the session holds, so `@3` keeps messages 1 to 3, and the parent is written to disk just
before the fork, which is what makes the number agree with the screen.

`/fork ?` lists the fork points — the last 20 messages with the number `@n` takes, the role and a
one-line preview — because a number the user cannot see is not addressable. An unusable point (`@0`,
`@x`, or a number past the last message) is refused in one line and writes nothing: `Store.Fork` clamps,
which is right for an in-memory count and wrong for a number someone typed. A bare `/fork 5` still
means the label `5`, because `@` is not a legal label character, so the two cannot collide.

The new session records two fields the rest of this page is built on:

- `parent_session` — the id it forked from. This is the authoritative link.
- `fork_at` — the message count at the fork.

The branch id is derived from the parent (`<parent>-<label>`, or `<parent>-branch-<n>` without a
label), which is convenient to read but is **not** the link: a renamed file or a hand-written session
carries the same fields without following the naming rule. The task list and the goal travel with the
branch, and the goal arrives disarmed, because activation is process-local and no file ever carries it.

## The tree

`--list-sessions` and the TUI's `/session` draw the store as a forest, a branch indented under the
session it forked from:

```text
Available sessions:
  TUI-20260101-000000          write the parser     12 msgs  2026-01-01 00:00
  └─ TUI-20260101-000000-fast  write the parser      9 msgs  2026-01-01 00:10  [forked at 7]
```

- Roots are ordered least recently updated first, the same order the flat list used, so the newest
  session stays closest to the prompt. Siblings are ordered by creation time.
- A session whose `parent_session` names a file that is not in the store — or itself — is drawn at the
  top level and marked as an orphan. Deleting a parent does not delete its branches.
- A parent cycle can only be produced by editing files by hand (a fork's id is always longer than its
  parent's). One member of the cycle — the smallest id, so the choice is repeatable — drops its link
  and is drawn as a root marked as the broken end. Every member stays visible; the view never drops a
  session because its history is inconsistent.
- A file that cannot be parsed is skipped by the listing and the tree alike, exactly as the flat list
  skipped it. `--resume` on that id reports the real error.

The tree reads every session file in the directory, so it costs one `Load` per session. That is the
same cost the flat list already paid, and the forest is computed from those reads rather than from a
second pass.

## Comparing two branches

`/compare <a> <b>` answers two questions that are deliberately independent:

- **Where do the branch chains meet?** The nearest session that is an ancestor of both, whether one is
  an ancestor of the other, and the fork point recorded on each side below that ancestor.
- **Where do the transcripts stop agreeing?** The number of identical leading messages, and the first
  message that differs on each side.

The second question is not answered from the link: a `/drop`, a compaction or an edited copy can leave
the transcripts agreeing for fewer messages than `fork_at` records, and reporting both is what makes
that visible instead of letting the link paper over it. Messages are compared on what the model is
sent — role, name, tool-call identity and content. Reasoning is not compared because it is not resent.

A session compared with itself is refused, as is an id that is not in the store; both print one line
and leave the transcript untouched.

## From the command line

Branching and comparing do not need the terminal UI: a script, a cron job or a machine with no
terminal uses the same storage calls.

`--fork <id>[@<n>] [--label <name>]` creates a branch and prints its id:

```bash
./bin/tinycode --fork TUI-20260101-000000@7 --label fast
# Created branch: TUI-20260101-000000-fast (forked at message 7 from TUI-20260101-000000)
```

Without `@n` the fork point is the newest saved message. n counts messages kept, 1-based, and counts
what the **file** holds: unlike `/fork @n`, the CLI has no live transcript, so a run whose result has
not been written yet is not part of the count (the TUI writes at the end of every run). An unusable
point — below 1, past the last message, or malformed — is refused and nothing is written; a label
already in use is refused by `Store.Fork` rather than clobbered.

`--compare "<a> <b>"` prints the same block `/compare` prints: the nearest common ancestor, the fork
point recorded below it, the number of identical leading messages and each side's first differing
message. The two ids are split on whitespace — no session id can contain a space — and anything else
(two ids too few, an unknown session, a session compared with itself) is refused.

## Renaming and re-parenting

Both change files, not a live conversation, so both are command-line operations.

`--rename-session "<id> <new-id>"` rewrites the file name and the `id` field, and re-links every
session whose `parent_session` named the old id — in one operation, because a rename that left a
branch pointing at the old id would silently orphan it. It refuses an unknown id, an id that is
already taken, and an id `session.ValidateID` rejects; every refusal happens before the first write.
Children keep their own ids: the id is not the link, and a branch whose name was built from the old
id still points at the renamed parent through `parent_session`.

`--reparent "<id> <parent>[@<n>]"` records a new link and fork point. Without `@n` the fork point is
the parent's newest saved message. It refuses a missing session, self-parenting, a cycle, and a point
below 1 or past the parent's messages. The transcripts are **not** rewritten: after a re-parent the
branch can disagree with its link, and `/compare` or `--compare` reports that from the transcripts
instead of the link papering over it.

## What this does not do

- **No merge.** A branch is a separate conversation; the tree shows the relationship, not a way to
  combine two.
- **No remote sessions.** The forest is one directory on one machine.
- **No shared read record.** What a session has read travels with its own file and nowhere else; a
  branch starts without it, and a different checkout of the same repository has to read again.
