# Fixes, verification and completion

Load after a review round, before any fix (including an explicit `fix`), and
before declaring completion.

After a fix the CLI opens a verification round when the team is unchanged: only
blocker-owning roles, each with its findings, responses and `task.delta` (the
general reviewer alone when none remain). Never add reviewers to it.

Read the open blockers with `sf findings --open --json` and a finding's evidence
and latest response with `sf findings --finding ID --json` (repeat `--finding`
for several); keep the complete list for reporting points.

Before the fixer, group blockers reporting the same defect at the same location:
record `disposition` kind `duplicate` with `of` naming the primary, attributed to
the duplicate's role. Status then lists only primaries; one response answers the
group, and any reporting role's verification closes it. Answer every outstanding
blocker with one `response` call whose `responses` array holds an entry per blocker (a fixer's result goes through `writer-publish`), including concrete checkable dispute evidence. Fixers
cannot withdraw, verify or accept their own findings. Each changed snapshot needs
the next round the CLI opens (a verification round after a full one) with explicit
responsible-role verification naming every outstanding finding, current response
artifact and examined snapshot; a full round re-verifies `carried` blockers
against their earlier response, so they need none. Generic passes do not
replace verification. Only original-role withdrawal or explicit owner acceptance
of that individual consequence provides an alternative closure. Replacing a role
requires owner agreement and assigned outstanding verifications; if the current
CLI cannot express the replacement safely, stop for reconciliation.

When the fixer returns a finding that is wrong only because of evidence the
reviewer could not read, record a `decision` naming the finding ID, ask the owner
and stop. An answer alone does not resume; an explicit instruction to proceed
uses the main workflow's resume rules. On that resume,
give the answer to the fixer to quote in its response, or send the fact to
planning through the material plan-revision path. If the owner says the finding
does not matter and nothing should be written down, record owner risk acceptance
of its consequence (`disposition` with owner provenance) instead of a dispute.

A completed round requires every active reviewer to deliver substantive reports.
Pending/blocked/failed attempts do not consume budget. Each scope's budget is
`build.review_rounds` from the selected configuration when the scope starts (default three; read the
remaining rounds from status, never assume a number), and persists across
snapshots/sessions/teams. A passing last allowed round completes; an unsuccessful
one stops for owner extension. Stop earlier for repeated disagreement
or no substantive progress: record a question, do not arbitrate mechanically.
Before any fix after a review round, whichever command starts it, first
check for two such cases, skipping findings an answered `decision` already names:

- Churn: a new blocking finding sits at the location of a change made by the
  previous fix, and undoing that change would resolve it.
- Repeated accepted risk: a new blocking finding states a consequence the owner
  already accepted for an earlier finding.

On either, do not start the fix: record a `decision` whose question names the
finding IDs and the choices, ask the owner and stop. The stop neither consumes
nor resets the round budget. An explicit `continue`, `run` or `fix`, or an answer explicitly directing
resumption of the paused operation, proceeds from the answer. Keeping the change, or an earlier acceptance that covers the new
finding, is owner risk acceptance of the new finding (`disposition` with owner
provenance naming it and citing any earlier one). Undoing the change is a fix that
reopens the earlier finding, which needs a new response or owner acceptance.
Another owner direction is a fix that responds to both findings. A repeated risk
the earlier acceptance does not cover is an ordinary blocker.

Inspect `gate --operation complete` before declaring completion. Stop for missing,
stale or invalid evidence, decisions, failed checks, capability failures, uncertain
termination or exhausted budget. Report scope/snapshot, actual checks, coverage,
review coverage, advice (pre-existing advice separately, as follow-up candidates
for sf-review or sf-build) and accepted risks. Say “passed with accepted risks” where
applicable. A review-only pass describes only its assigned outcome. Never merge from a build
completion; merging requires the explicit integration procedure.

## Cancel an incomplete round

If the current round cannot finish, offer “cancel this round.” On the owner's
explicit choice, use `cancel-round` with inspection evidence and `round-cancel`
provenance under a record or matching review guard. Every recorded attempt in
the round must be terminal. If any remains active, use the reported recovery or
worker-settlement path. Cancellation preserves reports, findings, responses
and remaining budget. Release or transition the review guard by the
[ownership rules](ownership.md). Unprepared assignments in a
cancelled round do not need dispatch. Open the next round in the same scope
with any owner-authorized team change and ordinary review gates. Observed source
interference follows `close-interrupted`.
