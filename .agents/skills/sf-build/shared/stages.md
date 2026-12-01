# Ordered stages and final review

Load for staged work (status lists `stages`) or use of `--one-stage`.

Consume `--one-stage` as a skill option before resolving the plan path or
recovering ownership. Accept it once on `run`, after reviewer options and
before the plan path. Keep `--recover` first when supplied. Refuse duplicates,
misplaced flags and use on another non-help command before mutation.
`run --one-stage` runs the single scope normally for a non-staged plan.

Staged work records ordered `stages` (each `outline` or `detailed`) at `establish`;
owner provenance then names scope `staged`. Only the active stage's records are
live, and the stage compares from the previous stage's passed head while the
original baseline stays fixed. Outline-only stages cannot execute. A stage whose plan has a `Reviewers:` line passes
its IDs as that stage's `reviewers` (any `- id: reason` lines below it explain
them); its rounds use general plus those, and final
review uses the saved selection. In auto mode, see [automatic specialist selection](auto-selection.md) for stage and final teams. A stage that
passes reports `stage-complete`; that is not feature completion. Under a `record`
guard, `advance` closes the passed scope and opens the next detailed stage covered by
the current build request, or `final` after the last stage. Detailing a later
stage uses `detail` after the active scope passes, then (when
requested) a current plan-review pass and a new owner build request; it keeps the
plan-review budget. Stage
order, names and goals are frozen once execution begins; the CLI refuses missing,
reordered or redefined stages and stale boundary evidence. `final` reviews the
whole feature from the original baseline with the full required team, cross-stage
interactions and every remaining obligation; its fixes use full-team re-review and
current responsible-role verification without reopening each earlier stage. Only a
passing `final` (or single) scope reports `complete`. `continue` performs one next
eligible operation; `run` chains detailed stages covered by the build request
without repeated prompts and stops on a material question. Answering a question
alone never resumes.

For `run --one-stage`, select the target once from saved status after startup
and resume gates. Target the active unfinished numbered stage, or the next
numbered stage if the active one reports `stage-complete`. Use ordinary
`advance` to open the next scope when eligible. If all numbered stages had
already passed at startup, open or resume `final` and run it to completion
subject to the normal stops. Already complete work needs no dispatch.

Keep the target through review, fixes, verification and an explicit answer that
resumes this invocation. Apply all ordinary gates and stopping conditions,
including an outline-only target. When refreshed status reports
`stage-complete` for the target, stop before calling `advance`. Report the
passed stage and the next eligible command or planning action. If it was the
last numbered stage, report that whole-feature review is pending. A fresh
invocation picks its own boundary. Do not save the flag or target as workflow
state.
