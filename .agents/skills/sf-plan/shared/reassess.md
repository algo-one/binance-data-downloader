# Reassessing a complete round

Load only when inspected code, reviewer selection, a prompt or the shared
reviewer protocol changed after a complete plan-review round, before opening
another round.

If a complete round has no unresolved blocking finding and reviewer selection
and instructions are unchanged, use a `record` guard. Check
`plan_review.reassessing` and the saved attempts first. For the current delta,
observe a remaining attempt or inspect its preserved report before opening
another assignment. A cross-guard `result-ready` identifies its assignment and
report path. If the current assignment was never prepared, dispatch it directly.
If there is no assignment for this delta, run `plan-reassess-open` and dispatch
the `data.reassessing` assignment as a `reassess` group. The worker receives
its frozen prompt, delta and result path.

The assignment references earlier verified findings, their responses (by path)
and verification evidence.
The general reviewer judges whether the delta invalidates those resolutions or
the plan conclusions. For a report beginning with `Unaffected:`, record
`plan-reassess` citing the assignment ID to carry the verified resolutions
without spending another round. For an affected or blocked verdict, unresolved
blocker or missing report from a settled attempt, preserve the evidence and
use `plan-snapshot` and a new round for the code-dependent conclusions. If reviewer
selection, a prompt, or the shared reviewer protocol changed after a complete
round, code-only reassessment does not apply: ask the owner whether to restore
it or to approve a team change, then open a new full-team round with
`team-change` provenance. Honor agreement already supplied; do not ask again. A
protocol change means the shared reviewer instructions differ from the ones used
for the saved round; it does not mean the plan changed or failed. Compare the
frozen and current instructions when available and describe the actual edit. If
the old content is unavailable, say the exact edit is unknown; a fingerprint
difference alone does not establish whether behavior changed. Even a
wording-only edit changes the fingerprint and cannot be cleared through
code-only reassessment. Preserve prior reports, findings and the remaining
budget; a new round does not reset them.
