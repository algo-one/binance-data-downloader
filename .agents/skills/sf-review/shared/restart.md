# Restarting a stale standalone review

Load for a round that cannot finish or an explicit owner restart after changes
to source, scope or the frozen team.

If the current round cannot finish, offer “cancel this round.” On the owner's
explicit choice, use `cancel-round` with inspection evidence and `round-cancel`
provenance under a record or matching review guard. Every recorded attempt in
the round must be terminal. If any remains active, use the reported recovery or
worker-settlement path. Cancellation preserves reports, findings, responses
and remaining budget. Release or transition the review guard by the
[ownership rules](ownership.md). Unprepared assignments in a
cancelled round do not need dispatch. Use the interruption procedure for
observed source interference.

After cancellation, the next explicit resume can open a new round for the
current identity and team. For source, scope or owner-authorized team changes,
follow the restart procedure below before opening the round.

Under a record guard, run `review-restart` with the new `subsystem` (description, paths,
context, exclusions and reviewers; in auto mode `selection` with a fresh choice
from [automatic specialist selection](auto-selection.md) instead of
reviewers), `inspected:true`, concrete inspection
evidence. After owner cancellation of the current round, the CLI checks that
every recorded attempt of the work is terminal. Unprepared assignments can stay
undispatched. Otherwise, the CLI needs at least one recorded attempt, all
attempts terminal, and an execution attempt for every unfinished assignment of
the current round, or inspected evidence of worker stop. Attest a stop only when
you observed it. Then open a new full-team round. The restart preserves prior
findings, reports, responses, budget and supplied plan-review evidence. The
new round supplies coverage for the new identity.
