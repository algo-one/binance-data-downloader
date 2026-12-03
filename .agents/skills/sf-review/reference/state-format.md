# Local record format 1

Each selected records root contains `<work>/CURRENT`, `generations/<sha256>` and
`blobs/<sha256>`. `<work>/inputs/` holds that work's input files: each reviewer
assignment's `result_path` (`<scope>-<assignment>.json`) and any request a caller
keeps as a file. Inputs are scratch, not records; every accepted input is also
stored as a blob in the work's history. CURRENT contains revision and the content hash of a complete
immutable state generation. State references immutable copies of plans, inputs,
assignments/results, instruction contents, responses, decisions and check inputs
through content-addressed blobs. Original baseline stays fixed while snapshots
advance. Single scopes have no dummy stage. [CLI fields](cli.md) document actions.

A frozen writer assignment records `findings[].reviewed_snapshot` for each
outstanding blocker, copied from the assignment that reported it.

Each execution group records a `profile` ID and, for new groups, its own
content-addressed `profile_blob`. The blob's `profile_hash` must match the hash
recorded for the ID in `execution.profiles`. Loading refuses a missing, damaged
or wrong-profile blob. The shared entry preserves the first blob stored for
that hash. Older groups without `profile_blob` use the shared entry.

An attempt started since launch by reference records `assignment_blob`, the
blob of the exact assignment bytes its worker reads through the launch
pointer's `assignment_file`. Loading checks it with the other recorded blobs, so
a missing or altered file refuses the work as corruption until the exact bytes
(the blob name is their SHA-256) are restored.

Status and preparation expose a prepared attempt's `group`, its group's
`launch_header`, and its multi-line `launch_announcement` block. Compact status
lists every non-terminal attempt, so a prepared attempt always appears there with
its public `guard` ID; `status --full` lists every attempt. Neither view changes
the saved records. The block shows
`<worker>:` followed by indented `harness`, `model` and `effort` lines, each
`value (source)`, with `harness default (unset)` for each unset field. A legacy profile missing a
worker row uses the attempt's frozen target and labels its set fields
`unknown`. A profile without coordinator harness evidence uses
`coordinator unknown` in the header.

A plan or build review round also records the reviewer selection the CLI resolved
(`selection`: ID, kind, origin, source, the prompt and protocol content hashes,
and a repository prompt's `source_dir`, the directory its relative links resolve
from) and each assignment's `role.origin`, `role.protocol`, `role.source` and
`role.source_dir` plus its `task`. The protocol and every prompt, bundled or from
the repository, are stored as blobs and referenced by their blob paths, so a
reviewer reads exactly the frozen bytes; an edit of the live repository file is
also detected by its hash rather than silently followed. A selection entry
recorded without `source_dir` compares against the `role.source_dir` frozen for
that reviewer in the same round or, when that round did not assign it, the most
recent earlier round of the scope that did; with neither, its directory is not
compared. Records are not rewritten. A build verification
round records `kind:"verify"` and `from`, the snapshot the earlier complete rounds
covered; its assignments carry `task.delta` and, per verification, any grouped
`duplicates`. A `duplicate` disposition names its primary in `of`, and a stage may
record `reviewers`. A build `dispute` execution group freezes each verifier
assignment under `execution.groups[].disputes` as an ID and blob. Its identity
covers the scope, original finding and its reviewed Git snapshot, grouped
duplicates and exact response including its blob. Each attempt's
`dispute_result` names immutable accepted bytes. A matching responsible review
task freezes `second_opinion` with the verdict, evidence and result blob, or
with verdict `unavailable` when no accepted result exists. Source interference
is recorded on the attempt as `dispute_source_error`. Earlier attempts and
outputs remain attributable when the response changes. None of these fields
records a review round or a verification. A plan-review round may hold one open `reassessing` delta assignment, and a `carry` names the assignment it
answered. Optional `task.delta.verified` and `task.plan_delta.verified` entries
reference earlier verified blockers. Each entry retains `finding` (`id`,
`location`, `problem`), the responsible `role` and verification `assignment`,
`response` (`blob`, absolute `path`) and `verification` (`outcome`, `evidence`).
The response file is a frozen JSON record containing `text`. State loading checks
that its path matches its response hash and that the artifact is intact. Carries
extend those resolutions to their target snapshot without changing the original
response or report. A cancelled round has
`cancelled:true` and `closed:true`. Its accepted reports and findings remain
attributed to their assignments, and its verifications provide no clearance.
The completed-round count stays unchanged.

A plan or build review round can also record `approvals` with the configured
absolute `path`, absolute artifact `blob` path and content `fingerprint`,
plus the in-project symlink `target` of the path when it has one.
The general review task and any reassessment task reference the same frozen
blob. A build general task for a round with approvals also retains the answered
`task.decisions` at opening. Build dispute assignments copy both fields from
the round that reported the finding. The CLI checks frozen approvals blobs
when loading work, including those referenced by reassessment and dispute
assignments. The approvals input is separate from the round's reviewer
selection and team identity.

Plan rounds record `plan_blob` for their immutable Markdown and `plan_basis`
for the plan path, binding-source fingerprints and the names of outline-only
stages. Other stage changes are judged through the Markdown. A focused
plan round records `plan_from`, the earlier complete round whose coverage it
assesses. It can carry earlier coverage only with all assigned reports and a
general `plan_delta: "carry"` verdict. A `"full"` verdict requires a full review
and leaves the completed-round count unchanged.

Automatic specialist selection (see [CLI fields](cli.md#automatic-specialist-selection))
stores the auto team as an ordinary saved list plus an auto record
`selection` `{mode:"auto", named, chosen:[{id, reason}]}`. Plan review keeps both on
`plan_review` (`reviewers`, `selection`) and standalone review on `subsystem`. A
build keeps its mode and named IDs in `work.selection` (`chosen` is null there) and the active
scope's complete specialist list (general excluded) in `work.team`
`{reviewers, chosen}`, where `chosen` is present only when the coordinator chose
for that scope; advancing preserves it as the closed scope's `team`. A switch to
configured mode removes the auto record. Absent fields mean configured selection;
these fields are additive within schema 1.

One short exclusive OS advisory lock in checkout private Git metadata serializes
mutations, with a separate expected-revision comparison. A persistent canonical
checkout binding and private random token guard the whole operation, including
native workers; process exit never releases that ownership. There is no daemon,
sidecar repository, distributed lease, expiry or automatic recovery. Status only
reads and validates CURRENT, generation identity and referenced immutable inputs;
corruption refuses without repair or initialization. Preserve damaged files and
inspect them, never edit accepted history to make a gate pass.

Publication writes complete immutable objects to temporary siblings, syncs their
bytes, and hard-links final hash names without clobbering existing objects. A kill
during a write leaves only an unreferenced temporary path. Publication validates
blobs, then complete generation, flushes files and
containing directories, then atomically renames a synced same-directory temporary
CURRENT file and flushes its directory. An interrupted publication selects either
old or new coherent state. Orphaned incomplete/unreferenced files never become
accepted evidence. No cleanup/recovery replay command is provided. If publication
returns an I/O error after pointer rename, inspect CURRENT before retrying.

Plan content publication also maintains a readable Markdown export at the
CLI-selected destination. The immutable blob and CURRENT generation remain the
authoritative version. The CLI validates the transition before touching the export,
serializes destination writers with a persistent `.lock` sidecar, atomically
replaces the export, then publishes CURRENT. Ordinary record-commit failures
restore the prior export unless CURRENT already selected the new version. A kill
between export and pointer publication can leave the export ahead of CURRENT;
fingerprint checks make the old plan stale rather than accepting mixed evidence.
Status does not repair it. Inspect CURRENT, then explicitly replay the same save
with its current revision and record guard to finish it, or restore the recorded
blob bytes. A failure after CURRENT moves retains the new export. This is not an
atomic transaction across the mutable export and the immutable record pointer;
accepted record generations themselves remain atomic. Unreferenced blobs and
export temporary files can remain after interruption.

Initial platform scope is local Unix filesystems (macOS Apple Silicon exercised
in development); OS advisory flock/rename/directory-sync behavior is required.
The standard library [Rename](https://pkg.go.dev/os#Rename) documents non-Unix
limits and [Sync](https://pkg.go.dev/os#File.Sync) describes stable-storage flush.
Network filesystems, malicious directory replacement, hardware/power-loss
immunity and enforced agent isolation are not claimed. Static record-path
symlinks and work-ID path traversal refuse; only explicitly selected canonical
roots are writable. Records should remain operator-controlled while commands run.
Native workers are constrained by their actual harness permissions, not this CLI.
Executable archives for macOS arm64 and Linux x86-64 and a development installer are described in installation (`docs/installation.md` in the source repository); cross-builds do not establish native support.
The Linux x86-64 executable has been cross-built and inspected, never run; native
Linux storage, locking and path validation is pending a Linux host.

## Explicit recovery

The checkout binding carries a public ownership `id`, a plan-record `scope` and a
`takeover` flag. A plan-review acquisition records scope `plan-review`. Status
exposes only the public ownership summary, never the private token. These fields
are additive in schema 1.

`recover` (see [CLI rule 13](cli.md#concrete-operations)) serializes against other
mutations, compares the inspected guard ID and state revision, and first fences
ownership by replacing the binding with a takeover-only record guard, appending
the inspection/owner provenance to binding history. After its unlocked runtime
check it publishes, in one state generation, the abandonments, kept results and
linked replacements, then releases ownership. An interruption leaves the marked,
fenced takeover guard; ordinary advancement and acquisition are refused beneath
that marker until the explicit recovery is retried with its ID. Accepted
generations and report blobs remain immutable. This revokes ownership without
asserting native worker termination; it is not automatic recovery or permission
to replay source writes. Existing reports, findings, budget and build authority
remain unchanged, and recovery does not make stale or interrupted evidence fresh.

A result kept through recovery carries `kept` on the assignment's `result`:
`attempt`, `state` (`abandoned` or `completed`), `profile`, `harness` and the
`guard` that recorded it. The kept attempt's `result` is `accepted`, so an
`abandoned` attempt can now hold an accepted result. Keeping reactivates the
original assignment (`retired:false`) and retires its unprepared linked
replacements. An assignment retired through `retire` or `plan-retire` carries
`discarded:true`; neither it nor an assignment whose replacement chain contains
it is reactivated, and a retired assignment without that marker is reactivated
only from an abandoned attempt. A reassessment kept through recovery carries the
same `kept` object on its `carry`. `kept` and `discarded` are additive within
schema 1; existing records need no change, and an earlier recovery's abandoned
attempts whose replacements were never prepared can still have their result
files kept.

## Explicit integration

Optional `work.integration` holds `source` and `target` full local refs, accepted
`plan` identity, owner `merge` provenance, the passed `reviewed` snapshot, the
pinned `target_head`, and `merges`: Git's automatic merges of pinned targets since
`reviewed` (`base`, `target`, `tree`, `conflicts`, and `commit` once a later pin
builds on a committed clean merge). Preparation adds the `candidate` snapshot and
its `approval` (`reused`, `conflict-review` or `re-review`). `integrated` records confirmation
that the target reached that candidate. A clean candidate leaves `work.snapshot`
at `reviewed`, so checks and reports keep naming the tree they examined. Rounds of
`kind` `integration` hold a conflict resolution's focused review. Preparation and completion use ordinary guarded, revision-checked
publication; prior record generations and input artifacts retain history.

This is separate from build authority and completion. The original baseline,
review rounds, findings, dispositions, checks and remaining budget stay intact.
A pending preparation survives interruption between Git publication and recording.
A receipt names only that exact plan/candidate/target; it never makes later edits
reviewed or authorizes another merge. CLI recording does not move Git references.

Standalone review records carry `subsystem` scope and selection and use inspected
working-tree identity, without a source commit. Their assignments examine current
behavior, not a comparison baseline. Reports and original attributed findings
remain in the records. A complete assessment is not a build pass; missing, blocked
or failed reports leave coverage incomplete. Exports are immutable, content-addressed
Markdown files beneath `reviews/<work>/` in the configured records root.

## Saved configuration selection

Work and checkout bindings carry optional `config_file`: the absolute explicitly
selected configuration path. Omission means optional project-root `sf.toml`, then
built-in defaults if absent. Bound work resolves this selection before loading
configuration; otherwise work is looked up in known checkout records, default `.sf`, then
the selected records root, without scanning directories. A
conflicting selection refuses. Plan review views, resume and same-work build
handoff retain the selection. The handoff renders the absolute loaded file (or
built-in-defaults notice) and a project-relative explicit selection when portable.
External handoffs require the configuration and referenced prompts at the
destination. Selection stores a path, not frozen TOML bytes: existing prompt
freshness and per-scope budget rules still govern content edits.

The plan's optional `guidance` array stores its selected repository guide names
in order. Future writing resolves those names and any configured default in the
saved configuration. Plan identity still covers the Markdown, binding sources
and stage detail. The saved names are omitted from the review and check context.

## Coordinator credentials

The configured records root also holds private, ignored `.credentials/` files,
separate from immutable work history. Acquisition persists and syncs its
credential before publishing the active checkout binding, which records the
coordinator-reported session. An interrupted acquisition can leave an inert
credential; it cannot be used unless the current binding matches its generation
and full identity. Later acquisition, release and recovery remove such files for
that session key; release/recovery fence ownership before best-effort cleanup.
Old files cannot restore a released or recovered guard. This is additive local
ownership metadata in schema 1. Exact paths and commands:
[durable coordinator credentials](cli.md#durable-coordinator-credentials).

A completed JSON review attempt with malformed output records
`review_format_error` and a rejected result. The assignment's `previous`
chain and earlier rejection records determine whether its one format
replacement has been used. The rejected file remains at its assigned input
path and never becomes an accepted report.

## Upgrading saved re-check entries

Schema stays at 1. The current CLI refuses to load a work whose
saved state still contains a full earlier verified finding in either delta list.
The diagnostic is `incompatible: legacy verified finding entry` and identifies the
finding. This applies to current and historical assignments in retained rounds,
including completed plan rounds and closed scopes. Use the previous CLI to finish
and, where applicable, integrate affected work before upgrading. If recovery is
needed to finish the work, perform it with the previous CLI. Keep that version
available to inspect retained records containing old entries.
