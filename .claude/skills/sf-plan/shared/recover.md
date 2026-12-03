# Explicit recovery for planning, build and standalone review

Load only for an explicit owner `sf-plan recover`, `sf-build recover` or `sf-review recover <work>` request.
After the calling workflow strips its leading configuration option and, for
standalone review, the required work ID, reject remaining flags and positional
arguments before mutation. The request itself
authorizes immediate ownership revocation: do not ask for confirmation or proof
that the old coordinator or workers stopped. Do not claim they stopped. Recovery
does not accept a plan or grant a build request. A caller expressly routed here
by [durable ownership](ownership.md#takeover-on-explicit-continuation) or build
`--recover` uses only the Recovery call section, with its own arguments and
continuation boundary.

## Recovery call

Resolve the existing project/work/records binding, executable compatibility and
skill drift using the calling workflow. Read
`sf status --project ROOT --work ID --full --json` (with history and full frozen
assignments) and inspect actual HEAD, index, dirty files, commits, plan, accepted
records, publication outcomes, unfinished assignments and their result files. Preserve
partial edits; neither a dirty tree nor unknown worker stop blocks ownership
recovery. Stop on ambiguous work, `guard.error`, corrupt records or conflicting
bindings; never switch work or records to bypass ownership. For command details
use `sf help recover`.

For takeover on explicit continuation, use the original guard ID and revision
for the call. They come from the status response used to assess eligibility.
Stop if either value differs on a later status read.

Make one call, for every scope and guard operation, and for an inactive guard too:
`sf recover --project ROOT --work ID --compat 1 --session S --revision N --input -`,
with S the coordinator-reported session derived as in [durable ownership](ownership.md).
Use the work revision N and guard ID from the same status response as specified
above (N is 0 when the work has no records). Supply only:

- `guard_id`: `guard.id` from status when `guard.active`, otherwise `""`.
- `inspected: true` and `evidence` describing the source, commit, publication
  and result-file inspection.
- `owner`: kind `recovery`, target the work ID, scope `single` or `staged`
  matching the work, recorder your identity and the explicit owner request.
  Omit the CLI-derived date.

Omit `workers_stopped`, `no_dispatch` and any private token. Under the checkout
lock the CLI replaces the guard with a takeover guard, checks each unfinished
attempt with the runtime outside the lock, then abandons the ones nobody can
observe, keeps each valid reviewer report (also from a completed reviewer of the
revoked guard), replaces unfinished assignments whose attempts it abandoned,
and releases ownership. The CLI decides eligibility; never argue attempts it reports
`remaining`; they are settled later through observe and stop. A `remaining`
reviewer that completes can still publish its result. Changed review inputs or
an interrupted round keep and replace nothing. Follow `stale.next`, settling any
remaining workers before closing the round. Recovery carries an unaffected
reassessment and leaves other verdicts for inspection. Writer results are never kept.

A changed guard or stale revision means inspection lost its race: stop and do
not repeatedly take ownership. A failure after fencing leaves a takeover guard;
inspect status and retry the same request with both `guard.id` and the current work
revision from that refreshed status response. A retry adds no replacements and
keeps no result twice.

## Stop and report

Never manually delete locks, edit structured records, replay or roll back source
writes, commit changes, dispatch workers, accept a plan, fabricate a pass, clear
findings or reset scope/budget. Recovery preserves saved assignments, reports,
findings and budgets; it does not rehabilitate stale or interrupted reviews.
Preserve existing build authority without manufacturing a new request.

Read status again and confirm inactive ownership before claiming success. Stop
after recovery. Report the `abandoned`, `kept`, `replaced` and `remaining`
attempts, preserved work, partial edits and remaining blockers in plain
language, with the CLI's warning that abandoned workers may still run, edit files
and consume tokens. Recommend an explicit
`sf-plan continue`/`sf-plan run` or `sf-build continue`/`sf-build run` or `sf-review resume <work>` only when
eligible; otherwise name the required reconciliation. Normal resume and integrity
checks still apply, but they must not delay releasing ownership during recover.
If an open round cannot finish, offer “cancel this round” as a separate owner
choice. After the owner chooses it, the calling skill records `round-cancel`
provenance and follows its next-round procedure. For observed source
interference, follow the skill's interruption procedure.
