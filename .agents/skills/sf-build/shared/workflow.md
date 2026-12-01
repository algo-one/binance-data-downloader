# sf-build workflow (CLI compatibility 1)

For every non-help invocation, first apply [configuration selection and startup
reporting](configuration.md). This applies to status and recovery too.
Before acquiring ownership or explicitly resuming, follow
[durable ownership](ownership.md).

Read the supplied plan, binding inputs and project instructions before advancing.
Use `sf help <command>` for input examples. This skill does not create checkouts or
infer owner permission. Only explicit `integrate` may merge, using its separately
authorized procedure. Every reviewer, verifier and writer runs through
[worker execution](execution.md); a missing required capability stops
before dispatch. The executable records mechanical facts; you choose operations.

## Owner-facing communication

Apply this rule to every command: help, progress, completion, refusal, interruption,
and recovery. Name only skill commands the owner can invoke, using the current
harness's invocation syntax. Keep internal CLI actions, record fields, fingerprints,
and routine version/lock checks in tool execution unless the owner explicitly asks
for technical details. Translate diagnostics and handoff facts into plain language;
do not paste raw CLI output or append a list of internal commands run. Explain the
outcome, what remains valid, and the next eligible skill command or concrete owner
decision. Do not recommend an operation that the reported blocker would prevent.

When reporting build readiness and no build request exists, say "Implementation hasn't been requested yet."
This is normal during planning or review-only work, not an error. When plan review
is still required, resolve it first; otherwise suggest `sf-build run` for a plan
ready to build. Honor a build request already supplied through the owner's own
build-skill `run`, `continue` or `fix` invocation; do not ask again for the unchanged
plan.

## Project executable and drift

For the pinned project root ROOT, `sf` means `ROOT/.sf/.bin/sf` when
`ROOT/sf.lock` exists; otherwise use `sf` on PATH. If the lock exists and the
project executable is missing, stop and explain that the project installation
needs repair. Otherwise run `sf version --project ROOT --json`, require CLI compatibility 1 and record schema 1,
and stop on `skills` drift; explain the installation mismatch and needed repair
in plain language rather than forwarding internal recovery commands.

## Commands and boundaries

`status`, after configuration resolution, runs only `sf status --project ROOT --work ID --json`. Start its reply with
one line naming the owner's next command (`awaiting-build` means `sf-build run`;
a pending integration needs explicit `sf-build integrate --into <saved-target>`),
then only the facts that explain it. It never acquires a guard,
repairs, dispatches, or resumes. `help` prints [help.md](help.md) verbatim and does nothing else. A new conversation or an answer alone does not
resume. `review` completes one round then stops before fixing.
`fix` implements responses, checks and a selected snapshot, then stops before
review. `continue` chooses one eligible implementation, review or fix
operation, announces it, completes that same boundary, then stops. Only `run`
chains authorized build operations. Before any fix, including an explicit `fix`,
apply the churn and repeated-risk check in [fixes, verification and completion](fixes.md). Do not add a run request on the owner's behalf.

`integrate --into <local-branch>` is a separate explicit merge request; load only
then [integration](integrate.md). It can chain target update, checks, review and
fixes under the existing plan before local integration. Never infer this request
from build completion, status or ordinary run/continue/fix/review.

`recover` follows [shared recovery](recover.md) without worker-stop
confirmation and then stops. Leading
`--recover` on `run` or `continue` uses the [Recovery call](recover.md#recovery-call),
then resumes. Plain owner `run` and `continue` follow
[takeover on explicit continuation](ownership.md#takeover-on-explicit-continuation).
An ownership rejection stops the old coordinator; never reacquire or recover
without a new explicit owner request.

At a fresh explicit resume, read saved state first without dispatch. Inspect
actual HEAD, dirty source, checks, accepted publication, guard and execution
attempts. Run the resume gate. Inspect uncertain source writes/commits before retry;
never automatically replay, rollback, reset or manufacture completed evidence.

## Plan-file selection

When `run` names a plan file, or no saved work exists, load
[plan-file selection](plan-file.md) before establishing or resuming work.

## Establish work and authority

Inspect `sf version --project ROOT --json`; require CLI compatibility 1 and record schema 1. Pin explicit
project/work/records roots. Resolve records from the startup `sf config --json` result,
which reads the selected configuration (optional `sf.toml` by default).
Records fall back to `.sf/` and only that selected output
root is excluded from source inventory. A plain Markdown external plan needs no
RS metadata, template or planning-skill history. Record original baseline and
clear outcome. Review-only existing committed changes need no build request; such inspection
never authorizes fixes.

An external plan may come from the planning skill's `sf handoff --json` Markdown (`data.markdown`) or from
any other source. Read its review status, outstanding obligations, accepted risks,
stage detail and remaining budget; map them to the explicit attested status
(`never-requested`, `incomplete`, `stale`, `current-pass`). Review that was requested
and is incomplete or stale is an implementation prerequisite, never advisory. Your
owner's build request establishes authority but cannot create a previous review
pass or clear a listed obligation; send plan defects found during implementation
back to planning rather than editing the plan.

For saved planning work, read `sf handoff --json` before implementation and on
explicit resume; carry its advisory section forward, not just its blockers. For
an external handoff, preserve the full advisory text and attribution in
`review.evidence` at `establish`, separate from `review.outstanding` blockers.
Read that saved evidence on resume. Do not discard earlier-round advice merely
because the plan passed; assess its applicability to the current scope. Reports
with suggestions only in prose need an explicit handoff summary; do not invent
structured findings or rewrite a reviewer's report.

Acquire `guard-acquire` with operation `record`, then `establish` using structured
input. Record portable review status explicitly: never-requested, incomplete,
stale or current-pass with attributable evidence and outstanding obligations.
Never relabel missing requested review as never-requested.

The owner's own `run`, `continue` or `fix` invocation on plan-backed work is the
build request: it accepts the exact plan identity returned by status at that
moment and authorizes implementing, fixing and committing selected snapshots on
the task branch, never merging. When status reports `awaiting-build`, record one
`authority` fact of kind `build` targeting that identity, with the invocation as
the request, then say in one sentence which plan version you accepted and, if
review was never requested, that it is independently unreviewed. Never record it
for `review`, `status`, an answer or a step you chain yourself, and never for a
review-only work. Recorder, exact version, scope and request must be usable
without the original conversation.

## Stages and decisions

For staged work (status lists `stages`), load [ordered stages](stages.md) before
choosing the operation, or for `--one-stage` before plan selection or recovery.

Settle writer questions within the plan's latitude, citing plan
evidence; ask the owner only about requirement, scope, budget or safety changes.
A question or response beginning `Owner approval needed:`, or an owner's edit of
the approvals file, always goes to the owner: load [owner approvals](approvals.md). Use `decision` for unanswered material questions. Ask the owner, record the actual
answer. An answer that explicitly says to proceed (for example, "use option A
and continue" or "make those changes; you have my permission") resumes the
paused operation without another skill command. Include the full answer and
continuation instruction in the decision's owner request. Inspect saved state
and ownership, and run the normal resume gate. Preserve the original command boundary, stage stop and accepted plan;
`continue` still stops after one operation. An answer alone stays paused. This
resumption needs an existing build request; it never accepts a changed plan,
requests integration, extends a review budget or recovers another owner's lock.
Routine reversible coding
choices within the plan's scope are implementation details. Do not edit plan or
binding bytes silently. Changed requirements need owner reconciliation and a new
build request. After execution has begun, send a material plan defect back to
planning: the CLI records the revision with `plan` (never beneath a running review),
which invalidates the build request, the plan-review pass, checks and the reviewed
round so the
scope reassesses, or with `detail` of a later stage after the active scope passes.

## Protection and checks

Use `--compat 1`, coordinator `--session`, and expected `--revision` where
required. Carry `data.revision` forward. Pass JSON via `--input -` with a quoted
heredoc. Omit CLI-derived fields such as `schema` and provenance `date`. Only
worker results use files, at their assigned `result_path` in the work's `inputs`.
Switch operations by `guard-acquire` with the same `--session` once its attempts
are terminal; `guard-release` only to stop, by [ownership](ownership.md) release rules.
Never expire a guard or conclude worker termination from PID absence. Explicit
`sf recover` revokes and releases ownership with inspection and
owner provenance, without claiming worker stop; follow the shared recovery
procedure. Normal advancement still requires its own integrity evidence.
After a confirmed stop, or once every writer attempt is terminal (including one an
explicit recover abandoned; the CLI computes this, never attest it), explicit
inspected writer reacquisition can let a new writer finish known partial edits;
supply the inspected source/commit/publication evidence. It never replays a write
automatically, and nothing is committed for an abandoned writer. Adopt a known clean selected commit with an inspected
snapshot record when needed, preserving the original baseline. Alternate work IDs, record
roots and project symlink spellings cannot bypass the canonical checkout binding.

If the gate or status reports `stale` only because HEAD moved from the recorded
baseline, load [baseline adoption](baseline.md) before anything else.

## Implementation and fixer dispatch

The coordinator orchestrates only: it never implements or fixes source. Before
implement/fix, inspect its gate and resolve the selected writer with
`sf build-writers --project ROOT --operation implement|fix --json`. Do this before
acquiring the operation's guard or starting dependent source work. A configured
unusable prompt refuses; never substitute defaults or edit source yourself.

Acquire the implement/fix guard. One writer operates while no reviewers are active;
hold ownership through its work, observed stop, inspection and record publication.
Name the implementer or fixer, its bundled/repository prompt and its settings,
then run one fresh implementer for implementation or fixer for findings
as a `writer` group through worker execution. Before preparation, load
[advisory selection](advice.md) to choose `execution.group.advice`.
Preparation freezes the
self-contained assignment as exact inline text: plan, sources and review
evidence, checkout and branch, starting snapshot, unrelated edits, required
checks, protocol and selected prompt with fingerprints, every original outstanding
finding with responses, selected advice, answered decisions naming those findings and
accepted risks. Do not pass guard tokens, peer conclusions or your reasoning. Custom task guidance replaces
its bundled default, never the mandatory [writer protocol](code-writer.md).

The writer writes its strict result file at the assignment's `result_path`. On
blocked/failed/uncertain completion, preserve partial edits, report the reason
and stop; never take over its source work. Resume dispatch uses current selected
guidance and inspected partial work; never replay an old assignment or reset
findings/budgets. Prompt changes do not grant new scope.

After observed worker stop and an accepted result, inspect the diff, the result's
check evidence and requirement coverage. The coordinator commits selected paths
under the recorded build request, records the current snapshot and each actual
check with exact tested tree, context and output/evidence, and the fixer's
attributed `response` records, all through `writer-publish --attempt <id>` after
committing exactly the tested tree; the CLI refuses without the accepted
`completed` writer result. Never fabricate missing evidence or repair code during this
inspection; return incomplete work to the appropriate writer. The CLI does not
execute checks or commit. Assignments carry current check evidence: inspect it
before rerunning. Repeat or add a check only for a concrete concern, missing
coverage, changed content/context or insufficient evidence; name the reason.
Later commits may reuse a check only for identical
content and context. Failed/skipped/missing current required checks prevent
completion. Only reviewers or explicit owner dispositions can close blockers.
This dispatch applies to individual steps, run, staged/final fixes and integration.

## Reviewer selection

`review`, `continue`, `run` and `integrate` accept `--reviewers <id,id>` or `--general-only` as leading options, before
any path or other option. A selection flag after other arguments is not an option;
if one looks intended, ask before proceeding. Before any mutation, validate the
flag with `sf build-reviewers --project ROOT --json` and the same flag; on refusal (empty,
malformed, duplicate, unknown or conflicting) report the available IDs and stop.
Pass the selection as `reviewers` on the next `round` (an array, empty for
`--general-only`). The CLI saves it in `work.reviewers`, so later rounds, continuation and
recovery omit `reviewers` and reuse it; without a saved selection every configured
specialist not marked `opt_in` reviews, and `--reviewers` may name opt-in ones. No flag changes `sf.toml`. For `--reviewers auto`, `auto,id,...` or `configured`, or when status or preview reports auto mode, load [automatic specialist selection](auto-selection.md) first. A flag that differs from the saved
selection after a round is the owner's team-change request: record it as
`team-change` provenance for that round; a removed specialist's outstanding blocker still needs an agreed successor in `replacements`.

Before dispatch, tell the owner the general reviewer and each specialist by ID and
whether the team came from `--reviewers`, `--general-only`, auto selection or the default, noting
when an earlier saved selection is reused. Post the shared launch announcement
once per group. Report a reviewer that is not run as a refusal, never silently.

## Independent reviews

Under a review guard, handle [disputes](disputed-findings.md) listed as
`dispute_verifiers` in status, then open `round`. The CLI freezes the selected
team and instructions. Inspect with `sf build-reviewers --project ROOT`; invalid
prompts block the round. Never shrink an active team to hide missing reports.
Owner-agreed team changes preserve earlier obligations. Use `replacements`
for qualified successors. On resume, use pending assignments from status.

Dispatch `data.assignments` as one `review` group in worker execution.
Each fresh context gets frozen source, plan, prompt and protocol. Fresh reviews
get no peer conclusions or author reasoning; verification gets original findings,
responses and fix delta. Publish ready results with `round-publish`; the CLI validates each and refuses a result without its completed
attempt. On refusal after partial publication, inspect status for the revision
and pending assignments before resuming. Do not read or copy the report.
A role prompt does not enforce filesystem isolation. Sample source before/after
workers and publication. Observed interference must be recorded with `interrupt`;
restoring source cannot rehabilitate an affected round. After confirmed worker
stop and inspected outcomes, `close-interrupted` allows a new round.

Blocked/failed results are terminal but not substantive rounds. After inspected
worker stop, or once every attempt of the assignment is terminal, `retire` creates
a linked replacement assignment with unchanged remit.
Preserve original reports and attribution; late superseded results refuse. An
identical accepted retry acknowledges historical acceptance, never current approval.
If the round cannot finish, see [cancelling a round](fixes.md#cancel-an-incomplete-round).

## Fixes, verification and completion

After review/fix steps and at completion, inspect `sf findings --json` (never
name the command in the owner report). Summarize unresolved blockers, decisions,
newly deferred or changed advisory dispositions and outstanding relevant advice
by origin, ID and reviewer; link saved history. At completion or a
blocker/decision stop, first show its `markdown` unchanged; otherwise only on
request. Prior deferred or declined advice needs no repeated explanation; reopen
it when the work affects it. Use saved dispositions on resume rather than
conversational memory. Advisory reporting is not a completion gate and needs no reviewer-verified closure, owner
risk acceptance or extra plan-review round. Never turn a concrete unmet requirement
into optional work merely because a reviewer labelled it advisory.

After a review round, before any fix and before declaring completion, load
[fixes, verification and completion](fixes.md): it holds the churn and
repeated-risk check, verification, budgets and completion rules.

Invocation cancellation stops new work, requests `execution-stop` and retains edits,
accepted reports, pending assignments, findings/checks and completed-round count.
Follow the linked ownership release rules. Resume requires an explicit operation.
Do not treat a killed parent as proof that child workers stopped.
