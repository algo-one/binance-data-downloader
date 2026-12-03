# Adopting a moved baseline

Load only when the gate or status reports `stale` solely because HEAD moved from
the recorded baseline.

If the gate or status reports `stale` only because HEAD moved from the recorded
baseline, and no implementation has started (no round, no implementation commits,
no check recorded; `sf status --project ROOT --work ID --full --json` lists saved
rounds and checks), do not make the owner learn the record. Confirm the plan review
is a current pass on that HEAD, inspect `git diff <baseline>..HEAD`, and, when a
build request for the current plan is recorded, adopt HEAD under an implement
guard with an inspected `snapshot` and that diff as evidence.
Tell the owner in one sentence what moved and why. Once implementation has started,
or when the plan review is not current or the diff touches the plan's scope or
bindings, stop and ask instead. Never invent authority for this step.
