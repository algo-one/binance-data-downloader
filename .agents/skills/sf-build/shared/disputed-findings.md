# Disputed build findings

Load this procedure before opening a build review round when status lists
`dispute_verifiers`. The fixer must have stopped and its responses must be
published. With no entries, continue to the normal review.

Reconcile existing attempts through [worker execution](execution.md).
Reuse accepted evidence and start only eligible prepared attempts. For entries
with state `new`, use `execution-prepare` with `group.kind: "dispute"` under the
build review guard, using the current invocation's backend and capability. For native
dispatch, check whether the verifier role is registered and report `fixed_roles`
accordingly; do this only when a dispute needs a verifier. This
preflights only the verifier slots, so skip the separate preview for this group.
Start and observe them through worker execution. On observed completion, the CLI reads and records the result directly.
Keep using the same invocation for the review group.

If verifier preparation refuses because required capabilities or the bundled
role are known to be unavailable, report that a second opinion is unavailable and
proceed with the normal review. Do the same for a settled attempt without an
accepted result. If the attempt is unsettled or source integrity fails, stop
progression and follow [recovery](recover.md). The pending verifier
gets no replacement for the same dispute.

The next round attaches the opinion to its responsible reviewer's task. The
reviewer independently assesses the dispute and current code and submits the
ordinary verification. No verifier decision changes findings or review budget.
