# Planning workflow (CLI compatibility 1)

For every non-help invocation, first apply [configuration selection and startup
reporting](configuration.md). This applies to status and recovery too.
Before acquiring ownership or explicitly resuming, follow
[durable ownership](ownership.md).

Draft a plan from a Markdown brief or adopt existing Markdown unchanged.
Independent review is on by default. Planning never implements, commits product
code, merges or infers permission. The owner's build request accepts the plan.
Carry `data.revision` forward and inspect `data.plan_review` for progress or
status for saved details.

Load a linked file only at the point that names it. For a CLI operation's input,
run `sf help <command>`: it gives examples, accepted fields and the reference
section; read only that section of the CLI reference if help leaves a field
unclear. Never read reviewer protocols or prompts (reviewers receive their own),
this skill's help outside `help`, or the whole CLI reference.
Every plan reviewer and reassessment runs through [worker execution](execution.md).

## Owner-facing communication

Apply this rule to every command: help, progress, completion, refusal, interruption,
and recovery. Name only skill commands the owner can invoke, using the current
harness's invocation syntax. The findings inspection command below is an exception.
Keep internal CLI actions, record fields, fingerprints, and routine version/lock
checks in tool execution unless the owner explicitly asks for technical details.
Translate diagnostics and handoff facts into plain language.
do not paste raw CLI output or append a list of internal commands run. Explain the
outcome, what remains valid, and the next eligible skill command or concrete owner
decision. Do not recommend an operation that the reported blocker would prevent.

At publication and handoff, show the actual absolute managed plan path as a
clickable link. For adoption, distinguish it from the unchanged original binding
source; later revisions update the managed copy. At a current pass or after
`--no-review`, apply the [build handoff check](input-readiness.md#build-handoff)
and load [handoff and discoveries](handoff.md); load it also for `status` and when
implementation reports a material plan defect. When ready,
give the exact harness-specific build invocation and the working folder.
For the saved current work, no plan-path argument is needed: explain that
this folder remembers the work and its current plan. Do not imply another folder
or worktree inherits the local records. Preserve a saved `--config` selection in
the handoff. When an adoption review finds blockers, offer both `continue` (one
revision or review step) and `run` (repeat to a pass or a stopping condition);
neither bypasses a material decision or exhausted budget.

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

## Commands

`create <brief.md> [--name <name>] [--no-review]` makes or resumes a plan from an
explicit brief path, then follows [continue and run](continue-run.md) as `run`:
review and revision repeat to a current pass or a stopping condition. `adopt
<plan.md> [--name <name>] [--no-review]` saves an existing plan and runs one
required-team review round. With `--no-review`, either command saves the plan and
stops without review. `continue` performs one saved review or revision step; `run`
repeats those steps to a pass or stopping condition. Both explicitly request
review, including after `--no-review`. For either operation read [continue and
run](continue-run.md). `review` runs one required-team plan-review round. `revise`
answers findings and saves a new plan version. For `create`, `adopt`, `revise`
and stage detailing, and before any revision step of `continue` or `run`, load
[drafting and plan records](drafting.md) before any mutation. Before drafting, revising
or detailing, follow [plan writing](plan-writing.md).
Only `create` and explicit `revise` accept leading `--guidance id,id`. Refuse it
elsewhere before mutation. Reject `--work` in skill requests before mutation and
direct the owner to `--name`; it is not an alias. After configuration,
`status` reads `sf status --json` and `sf handoff --json`. It never dispatches. Start its
reply with the owner's next command or decision, then the facts that explain it. Omit hashes and
empty sections. For stale review evidence, recommend `sf-plan continue` when recovery is
eligible. If an owner decision is already known to be required, present the
concrete choice and why it is needed instead of promising automatic recovery.
See [stale status examples](examples.md#stale-plan-review-status).
`recover` follows [shared recovery](recover.md) and stops. Owner
`continue` and `run` follow
[takeover on explicit continuation](ownership.md#takeover-on-explicit-continuation).
An ownership rejection stops the old coordinator; never reacquire or recover
without a new explicit owner request.
`help` is answered by the skill entry point and does nothing else.
No planning command accepts a plan or authorizes implementation: the owner does
that by running the build skill. A new conversation or an answer alone does not
resume work: perform only the operation the owner requests.

## Adopting an existing plan

For `adopt`, load [adopting an existing plan](adopt.md) before any mutation.

## Reviewer selection

`create`, `adopt`, `review`, `continue` and `run` accept `--reviewers <id,id>` or
`--general-only` as leading options, before any path or trailing option.
A selection flag after other arguments is not an option;
if one looks intended, ask before proceeding. Before any mutation, validate the
flag with `sf plan-reviewers --project ROOT --json` and the same flag; on refusal (empty,
malformed, duplicate, unknown or conflicting) report the available IDs and stop.
Pass the selection as `reviewers` on the next `plan-round` (an array, empty for
`--general-only`). The CLI saves it in `work.plan_review.reviewers`, so later rounds, continuation and
recovery omit `reviewers` and reuse it; without a saved selection every configured
specialist not marked `opt_in` reviews, and `--reviewers` may name opt-in ones. No flag changes `sf.toml`. For `--reviewers auto`, `auto,id,...` or `configured`, or when status or preview reports auto mode, load [automatic specialist selection](auto-selection.md) first. A flag that differs from the saved
selection after a round is the owner's team-change request: record it as
`team-change` provenance for that round; a removed specialist's outstanding blocker still needs an agreed replacement. `--no-review` with a selection flag refuses: nothing would review.

Before dispatch, tell the owner which reviewers are assigned, whether the round
is full or focused, and whether the saved team came from `--reviewers`, `--general-only`, auto selection or the default, noting
when an earlier saved selection is reused. Post the shared launch announcement
once per group. Report any assigned reviewer who could not run.

## Independent plan review

For a first round, apply the [input check](input-readiness.md#before-first-review)
before ownership unless already resolved in this invocation.

An explicit `review` request also enables review when the saved plan is
`never-requested` (meaning not requested yet). Keep the existing work and checkout
binding. Under a `record` guard, call `plan` with the saved plan path, all existing
binding `sources`, the unchanged `stages`, and `review:{"status":"requested"}`;
omit `plan_content` so the CLI reads the saved plan without republishing it. Keep
its contents and bindings unchanged so its identity survives.
Switch directly from the record guard with `guard-acquire` for `plan-review`
in the same session. The owner's `review` needs no separate confirmation or new
workflow. Never reset review history or budget or switch the checkout binding.

Preview the CLI-resolved team with `sf plan-reviewers --project ROOT --json`.
Report its errors; never infer a roster or supply `roles`. Under a `plan-review`
guard, `plan-round` freezes the team. Use its `data.assignments` to dispatch together
as a fresh `review` group in scope `plan-review`.
Role instructions do not guarantee read-only execution.
Every assigned reviewer is required, and a team change (a changed selection,
prompt file or prompt path) needs the owner's agreement, `team-change` provenance, and a
new round; with a removed specialist's outstanding blocker, name the agreed
replacement in `replacements` once; later rounds carry it. A broken configured
prompt launches no one: report the named reviewer and path. Record the
inspected code: the CLI captures HEAD plus the exact content of dirty and untracked
files. Changed inspected code never invalidates a build request for an unchanged plan. When inspected code, reviewer selection, a prompt or the shared reviewer protocol
changed after a complete round, load [reassessment](reassess.md) before opening
another round. Missing source evidence or an
unavailable prompt is a blocked assessment, not a pass.

What a reviewer assesses is its prompt's business; the shared protocol only fixes
evidence, independence, allowed writes, the result shape and verification. Do not
demand coding details that can safely be settled during implementation. Each
reviewer writes to its assigned `result_path`. Submit the round's completion
receipts in one `execution-observe` batch, then use `round-publish` once for
the ready results. If publication refuses after accepting some, inspect status
for the current revision and pending assignments before resuming. Do not read
the report back or copy it into another file. After a full round, show the
owner the paraphrase the general agent returned (unless it is "none") with the
round result, noting that a mismatch with their intent is worth raising. This is
relayed text, not a new report or record; the full paraphrase stays in the saved
report. A delta reassessment returns only its outcome word; relay nothing.

## Revision and verification

For `revise`, and before any revision step of `continue` or `run`, load
[revision and verification](revision.md): it holds responses, verification,
disputes and the churn and repeated-accepted-risk check.

After a whole-team review, a Markdown revision, including one that splits,
merges, adds or reorders stages, can get focused review from the general
reviewer and responsible roles for outstanding blockers. Describe every stage
change in the plan Markdown: reviewers see stages only there. Changed binding
inputs, code, reviewer instructions, detailing an outline stage, a stage change
without a Markdown change or a general reviewer's request for broader coverage
require a full round. Only
`plan-advance` records a current pass with complete, current coverage and no
open original blocker. Completed-round budget (`plan.review_rounds` in the selected configuration, default three; read
the remaining rounds from status, never assume a number) persists
across revisions and sessions; an unsuccessful last round stops for an owner
decision, and an extension (`plan-extension`) needs owner provenance. You may fix
routine omissions, but you must not silently settle a material choice or accept
risk for the owner; present alternatives and consequences. Withdrawal by the
original role or explicit owner acceptance of that finding's consequence are the
only alternatives to verification.

No unanswered material question may be marked ready. Planning records no owner
approval: the owner's build request accepts the exact plan identity current when
it is made, covering plan bytes, binding sources and stage detail, and any later
change, even cosmetic, needs a new build request. Requested review must reach a
current pass before that request can start implementation. For an unreviewed
plan, say it is independently unreviewed.

When review or revision stops, lead with the saved plan-review outcome, the reason
for stopping, and the next eligible action or owner decision. Inspect the
`plan-review` section of `sf findings --open --json` for open blockers and missing
reports, and `sf findings --finding ID --json` for one finding's evidence. Briefly
describe every outstanding blocker with its ID and verification state, name any
missing or incomplete required review, and include all unanswered material
questions. Use saved status and the workflow gates for readiness and remaining
budget. Summarize relevant new or changed advisories briefly. Omit the historical
finding list and raw output from the default reply. Point the owner to
`sf findings --project ROOT --work ID` for the complete list, with the actual
project, work ID and any selected `--config` file.

## Stopping and resumption

Use the saved plan and CLI records, not the conversation. Cancellation retains
accepted reports, pending assignments, findings and the completed-round count;
release a guard by the [ownership](ownership.md) release rules. Explicit `recover` follows
[shared recovery](recover.md), which does not establish worker termination. Stop for material owner
decisions, unavailable required reviewers, stale or missing evidence, uncertain
interrupted writes, or an exhausted budget, and report what remains valid and the
smallest next action. A failed or blocked reviewer is not a pass or a completed
round. For an open round that cannot finish, see
[cancellation](continue-run.md#cancel-an-incomplete-round). Never claim native
support beyond coordinator-reported evidence.
