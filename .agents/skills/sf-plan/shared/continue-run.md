# Continue and run saved planning work

Use this procedure for an explicit `continue` or `run` request, and as `run` after
`create` without `--no-review`. Both opt into independent plan review, even after
`--no-review`; neither accepts a plan or authorizes implementation, product commits
or merge. After consuming supported options, reject remaining flags before any
mutation. Resolve the existing project and work conversationally; do not create,
adopt or select an ambiguous work. Check executable compatibility and skill drift,
then inspect saved status and handoff. Use plan-review evidence, not the top-level
next action, which may describe implementation. Inspect `plan_review.status`,
`current_pass`, `review_state`, `review_next`, `review_reason`, assignments,
missing reports, outstanding blockers and remaining rounds. A missing review
summary for a never-requested plan is not a pass. Treat `plan-advance` as
bookkeeping for a completed review step; `plan-fix` selects revision, and
`plan-review` selects review. Awaiting reports is eligible only with known safe
worker state. Apply the recorded reason and all guards before interpreting a
next action; blocked or uncertain state is never a dispatch instruction.

Before choosing the next operation on an explicit owner `continue` or `run`,
apply [takeover on explicit continuation](ownership.md#takeover-on-explicit-continuation)
and use refreshed status after recovery. When `create` invokes this procedure
internally, follow ordinary ownership checks.

Select and announce one action from current evidence, subject to all existing
mechanical guards:

- No saved plan or ambiguous work: stop and explain the needed create/adopt or
  selection. A material unanswered question, exhausted unsuccessful budget,
  competing owner, invalid input, or uncertain interrupted write or worker stops
  with the existing diagnostic and smallest next action.
- Review never requested: follow Independent plan review, including the
  first-review input check before the unchanged-plan transition. Preserve
  identity and bindings.
- A required round is pending with known safe worker state: finish that round,
  preserving accepted reports and dispatching only genuinely unstarted assignments.
  A blocked or failed required reviewer stops; do not repeatedly replace it.
- The current round requires plan changes: first apply the churn and
  repeated-accepted-risk check in [revision and verification](revision.md); on either, stop for
  the owner without revising. Otherwise perform a revision step. Respond to all
  outstanding blockers and publish the revision; fix routine omissions and record
  material questions without deciding them. Stop before another review.
- A revised plan needs review: first apply the response-freshness preflight in
  [revision and verification](revision.md). Refresh stale responses before opening the round;
  this bookkeeping is part of the selected review step, without rewriting the plan
  or starting another revision step. Recheck the code-dependent response evidence;
  a material change still stops for reconciliation. Then perform a review step.
  Dispatch the assignments in `data.assignments`. A focused round needs the general
  reviewer's carry verdict and responsible-role verification of open blockers.
  A full-review verdict preserves the reports and directs the next review step
  to the full team without spending a round. Respond to any outstanding blockers
  first. Use `round-publish` and run `plan-advance` when eligible. A completed
  blocker-free round awaiting only `plan-advance` needs no new dispatch.
- Stale inspected-code evidence: follow the existing reassessment or new-round
  procedure when sufficient evidence exists. Binding-source changes and team
  changes, including changed shared reviewer instructions, require owner agreement
  and a new full-team round; never use code-only reassessment to clear them.
  Stop for reconciliation when that agreement is missing.
- An exact current pass: stop successfully without another round or rewrite.

Use [workflow.md](workflow.md) for review, revision, verification and reassessment.
Carry the returned revision between calls. Never infer worker stop, replay
uncertain writes, discard accepted reports or reset budget.
Confirmed interruptions follow the existing interruption procedures. Release each
guard by the [ownership](ownership.md) release rules at its operation boundary; do not hold
run-wide ownership. Never automatically detail later stages or change a plan under active implementation; return those cases to explicit revision/detail.

`continue` performs the selected review or revision step and stops. A review step
includes necessary team publication, verification and advancement; an eligible
code-only reassessment that requires a full round remains part of that review step.
A revision step includes responses, publication and guard release, but no review.

`run` repeats this selection after each step, rereading status, identity, bindings,
roster and ownership. Stop at a current pass, a material owner decision, a failed
or unavailable reviewer, uncertain state, no substantive progress, repeated
substantive disagreement requiring the owner, churn, or a new finding repeating an
owner-accepted risk. A pass on the final allowed round
succeeds; an unsuccessful final round stops before another revision or dispatch.
An extension requires actual owner provenance. Do not count bookkeeping or blocked
attempts as completed rounds. If unchanged state cannot legitimately advance, stop
rather than spin. Cancellation preserves evidence; only a fresh explicit operation
resumes, and an answer alone does not restart the loop.

Report the exact plan, selected step, review state, remaining budget, accepted risks
and smallest next action. When a review or revision step ran, use the concise
stop summary in [Revision and verification](workflow.md#revision-and-verification).
When stopping for owner decisions, ask every outstanding
material question together in one message, with options and a recommendation.
After a current pass, follow the [build handoff check](input-readiness.md#build-handoff).

## Cancel an incomplete round

If the current round cannot finish, offer “cancel this round.” On the owner's
explicit choice, use `plan-cancel-round` with inspection evidence and
`round-cancel` provenance under a record or matching review guard. Every
recorded attempt in the round must be terminal. If any remains active, use the
reported recovery or worker-settlement path. Cancellation preserves reports,
findings, responses and remaining budget. Release or transition the review guard
by the [ownership rules](ownership.md). Unprepared assignments in a
cancelled round do not need dispatch. Open the next round with any owner-authorized
team change and ordinary review gates. Observed source
interference follows `plan-close-interrupted`.
