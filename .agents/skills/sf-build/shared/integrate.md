# Explicit local integration

Load only for the owner's `sf-build integrate --into <local-branch>` request.
Reject missing/duplicate `--into`, extra arguments and unsupported flags before
mutation. The invocation grants merge permission for that explicit local target
under the unchanged accepted plan, including clean automatic merges and in-scope
conflict resolution, checks, focused reviews and fixes. It does not accept a new plan, bypass a blocker, extend the
review budget, push, archive, clean up or create a checkout. Ordinary build
commands never invoke this procedure. Apply the main workflow's executable,
communication, ownership, cancellation and recovery rules throughout.

## Request and inspect

Read saved status and the original plan/advice/risks; require plan-backed single
or final work, the current build request and clean source. An initial request
requires whole-feature completion; a saved pending request can resume its unfinished
check/review/fix loop without pretending the new candidate has already passed.
Resolve the explicit local target, the current named feature branch and existing
worktrees. Reject source equals target, detached HEAD, symbolic target refs,
missing local branches and unfinished Git operations. Never fetch or select a
remote target implicitly. Respect project policy about updating local target
tracking; stop if doing so needs external permission not supplied by the request.

Acquire a `record` guard. Pin the inspected target's full commit ID. With current
expected revision, record `integrate-open` using `into` (short local branch name),
`expected_target` (that pinned commit) and `owner` provenance: kind `merge`, target
`refs/heads/<branch>`, scope `single` or `staged`, recorder and the actual owner's
request. Do not supply a date. The CLI binds permission to the exact plan and
source branch, refuses an initial request without a current whole-feature pass,
retains the reviewed snapshot and pinned target, and, when the target is not
already included, computes Git's automatic merge with `git merge-tree
--write-tree` before the feature branch changes. A failed or unsupported
inspection refuses; it is never a clean merge.
A repeated request for the same pending target and plan preserves its candidate
and original permission; another target requires finishing the pending integration
first. After plan reconciliation, a new explicit integrate request may replace the
old-plan permission only after the new build request and whole-feature pass. It
starts a new preparation and retains old records as history.
Read the returned `data.integration` (`reviewed`, `pinned_target`, `path`,
`merge_base`, `merge_tree` and any `conflicts`) before acting.

If `integrated` is true and the source and target still equal the recorded candidate,
report the saved integration; do not open another request or dispatch reviewers.
If a prepared candidate already equals the target, call `integrate-record` directly:
this retries interrupted record publication without another Git merge, preparation
or review. It still checks the exact source, plan and current pass. If publication was interrupted and source or plan no longer matches its saved
candidate, stop for inspection. On a fresh explicit invocation a changed target
is pinned anew with `integrate-open` and its new `expected_target`; never record
an old candidate against a mismatched target. A historical receipt never approves
subsequent commits. Never reset branches to make a receipt match.

## Target update and review

**Included target.** With path `included` the reviewed
snapshot already contains the pinned target: reuse the existing passing review and matching check evidence.
Do not dispatch another review merely because integration was requested.

**Clean merge.** With path `clean`, commit exactly Git's automatic result:
`git commit-tree <merge_tree> -p <merge_base> -p <pinned_target> -m <message>`, then
`git merge --ff-only <new-commit>` on the feature branch. Dispatch no fixer or
reviewer, run no new checks, record no snapshot and consume no review round; a pass
on the last allowed round still permits this. The CLI accepts the merge commit
only while its parents are exactly the reviewed feature (or previous clean merge)
and the pinned target, in that order, its tree equals the computed tree, the
source is clean and Git has no unfinished operation; the original reviews and
checks stay attributed to the tree they examined. Any other commit, manual edit
or recorded snapshot needs ordinary review. Status reports the clean candidate
separately (`next` `integrate`).

**Conflicts.** When the latest merge lists `conflicts` and the checkout holds an
earlier clean merge commit, first record it as the `snapshot` under the record
guard with inspection evidence. Resolve the fixer with the main workflow's writer
preview, then switch from the record guard with `guard-acquire` for `fix`
in the same session. Before editing, verify there is remaining review budget for a
focused round; the fix gate refuses at an exhausted budget. The coordinator starts a non-committing
merge of the pinned target commit (`git merge --no-ff --no-commit <pinned-target>`).
Dispatch the fixer as the main workflow's `writer` group through worker
execution. The CLI freezes the inspected conflict state into its assignment: the
starting snapshot and `merge` (the merged pinned `commit`, the pending target
`into`, the merge's `paths` and `conflicted` paths, never counted as
`unrelated_edits`). The fixer resolves routine conflicts
within the accepted plan and runs affected checks, then returns evidence without
committing or issuing another merge. The coordinator never resolves source
conflicts itself. Stop with the partial state preserved for material behavior/scope
decisions. Do not rebase reviewed history, change the
original baseline, reset findings or reopen earlier stages. If binding requirements,
plan bytes or required reviewer instructions changed, stop for the main workflow's
reconciliation and authority rules rather than silently restoring or accepting them.

After observed fixer stop, its accepted result and inspection, commit the merge
(parents: base, pinned target) and record `snapshot` and the fixer's actual required
automated check results. Use the main workflow's independent review step with
the saved team. The CLI makes this a
focused integration round (`kind` `integration`) of every saved role, whose
assignments carry `task.integration` (reviewed commit, pinned target, base, automatic
merge tree, conflicted paths and resolved candidate) and the delta from the
reviewed snapshot. It supplements the original whole-feature review; report it as
conflict-resolution coverage, not a new whole-feature assessment. Retain completed
rounds, every original finding, verification, accepted risk and advisory
disposition. Later findings use the main workflow's fix, delta-review and
responsible-role verification loop. Conflict rounds consume the scope's remaining
budget. Do not use plan-only reassessment to carry code approval.
Record the resolution merge commit itself as the snapshot; round opening refuses
a snapshot that contains the pinned target but is not that exact merge (for
example, the merge plus a follow-up commit) until the focused round covers the
merge. That round covers only snapshots containing the merge it reviewed; a
different resolution after backing one out gets its own focused round. A recorded snapshot without the target, such as an in-plan ordinary commit
made after the fixer stopped for a decision and the merge was aborted, gets
ordinary review. Once it passes, status reports next `integrate`:
a repeated integrate request for the same target re-pins it from that snapshot.
Automatic in-scope progress is authorized by this integrate request; do not ask
permission for each routine step. Stop on the existing decision, failure,
cancellation and budget boundaries.

## Prepare and publish

With a clean candidate or after the pass, hold a `record` guard. Reinspect the target; if it moved from the
pinned commit during this invocation, stop and report that another explicit integrate
request is needed to pin and reassess it. Do not spin through repeated target updates.
Call `integrate-ready` with `expected_target` equal to the pinned commit. It
freezes the exact candidate, target and `approval` (`reused`, `conflict-review`
or `re-review` for ordinary review of later changes)
only when a fast-forward is possible.
Read `candidate` and `pinned_target` from the returned `data.integration`. Run
`sf gate --project ROOT --work ID --operation integrate --json` immediately before
publication, retaining the record guard. Never change the selected snapshot between
preparation, publication and `integrate-record`.

Inspect `git worktree list --porcelain -z` immediately before publication. If the
target has a single existing worktree, require it to be accessible, unlocked,
on the exact prepared branch/commit, with a clean index and tracked files and
without unfinished merge/rebase/cherry-pick/revert or active sf ownership. The CLI
integration gate checks the checkout binding without needing its work ID and
compares untracked paths with the exact candidate's changes. Missing work records
do not establish inactive ownership. Unrelated untracked files may remain.
A collision with any untracked file, including an ignored file, stops publication.
Do not manually edit or lock binding files, recover another task's ownership,
switch its checkout, or move, stash or delete its files to make the gate pass.
In that worktree run
`git merge --ff-only --no-edit --no-autostash --no-overwrite-ignore <candidate-head>` and confirm
HEAD is exactly the candidate. If Git refuses, report its diagnostic and stop.
Leave any unrelated Git operation in place.

If the target is not checked out in any worktree, recheck worktree inventory and
use `git update-ref <target-ref> <candidate-head> <expected-target-head>`: the
expected old commit makes publication compare-and-swap. Refuse symbolic refs and
uncertain or changing checkout inventory; never use an unconditional ref update.
The inventory check is detection, not a lock against arbitrary external Git use;
report concurrent interference rather than claiming repository-wide isolation.

Confirm the target ref is exactly the prepared candidate and call `integrate-record`
with the current revision and record guard. This records publication only; it does
not run Git or infer permission from a pass. If Git succeeded but recording failed,
report “merged; completion recording pending” with both exact commits. Preserve the
prepared receipt and retry recording on a later explicit integrate request. Do not
report that a record failure rolled back a successful merge. Release guards by the
[ownership](ownership.md) release rules; unknown outcomes require inspection/recovery.

Report the target and resulting commit and whether integration reused approval
(for a clean merge, say explicitly that no new checks or reviews ran), reviewed
conflict resolutions or ordinarily re-reviewed later changes, actual checks and coverage limits, changed/relevant advisory dispositions with history links, and
accepted risks. Say “passed with
accepted risks” when applicable. Integration ends here; push and cleanup require
separate explicit instructions.
