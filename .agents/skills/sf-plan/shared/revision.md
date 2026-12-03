# Revision and verification

Load for `revise` and before any revision step of `continue` or `run`.

Before revising, follow [plan writing](plan-writing.md#repository-guidance).
Resolve the guides before recording any finding responses or reconciling the
snapshot for the revision. Review steps that only refresh response evidence
continue to use the existing review prerequisites.

Read the open blockers with `sf findings --open --json` and each one's evidence
and latest response with `sf findings --finding ID --json` (repeat `--finding`
for several); the complete list is for the owner.

Before recording responses, reconcile changed inspected code with `plan-snapshot`
under a `record` guard when a new round is needed; no pending round may remain.
Batch every blocking finding in `responses` with one `plan-response` under a
`plan-fix` guard. Use `kind` `change` (the plan covers it) or `dispute` (concrete
evidence it is wrong). Copy the full `plan_review.snapshot` from the mutation
output, or `work.plan_review.snapshot` from status, including `dirty` when present.
Save the revised plan with `plan`. Immediately before opening the
next round, reread status and confirm each outstanding blocker has a response on
that snapshot. The CLI decides whether previously verified findings can be
considered for carry during focused review. A commit between response and review requires a new snapshot and
fresh responses before dispatch; do not open a round hoping to repair them later.
After a complete round, responses can be recorded while reviewer configuration
changes are present; the next changed team still needs owner agreement and a new
full-team round. Never temporarily restore or move configuration or prompts to
bypass freshness checks. An incomplete round retains its frozen-team restrictions.

Do not dispute a comprehension gap: if a fresh reviewer could not follow the plan,
a fresh implementer cannot either, so clarify the plan. If a finding is wrong only
because of evidence the reviewer could not read (for example, a convention or
decision held only in conversation), neither dispute it on that basis nor silently
change the plan: record a `decision` naming the finding ID, ask the owner and
stop; recording the answer does not resume. Reviewers never receive recorded
decisions, so on the next explicit operation write the settled fact into the
revised plan as an owner decision with its date, and respond by pointing to that
plan text. If the owner says the finding does not matter and nothing should be
written down, record owner risk acceptance of its consequence (`plan-disposition`
with owner provenance) instead of a dispute. The author's wish to dispute is not
evidence.

Before a revision starts, check each new blocking finding that no answered
`decision` already names:

- Churn: it sits at the location of a change made by the previous revision, and
  undoing that change would resolve it.
- Repeated accepted risk: it states a consequence the owner already accepted for
  an earlier finding.

On either, do not revise: record a `decision` whose question names the finding
IDs and the choices, ask the owner and stop. The stop neither consumes nor resets
the round budget. An explicit `continue`, `run` or `revise` proceeds from the
answer. Keeping the change, or an earlier acceptance that covers the new finding,
is owner risk acceptance of the new finding (`plan-disposition` with owner
provenance naming it and citing any earlier one). Undoing the change is a revision
that reopens the earlier finding, which needs a new response or owner acceptance.
Another owner direction is a revision that responds to both findings. A repeated
risk the earlier acceptance does not cover is an ordinary blocker.
