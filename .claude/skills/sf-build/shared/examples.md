# Implementation and review examples

These are illustrative conversations, not live validation evidence. Examples use
Codex's `$sf-build` invocation; use your harness's skill invocation when different.
Use the actual project, work ID, saved plan identity and portable handoff. Required
reviewers, checks, owner decisions and review budgets remain enforced.

## Review a fixer's dispute

After `$sf-build fix` records a dispute, run `$sf-build continue` to review it.
A separate verifier checks whether the defect existed in the originally reviewed
commit. The responsible reviewer receives that opinion and assesses the
response and current code. If a second opinion is unavailable, the coordinator
says so and the reviewer assesses the dispute directly.

## Build a plan through the review loop

```text
$sf-build run
```

For work saved by `sf-plan`, that is all. To build an external Markdown plan:

```text
$sf-build run docs/plans/search.md
```

Relative paths resolve from the project root. Absolute paths also work; quote a
path containing spaces. Put reviewer options before the file:

```text
$sf-build run --general-only "docs/plans/search improvements.md"
```

This uses the supplied file directly, without `sf-plan adopt`. Supply the project
and intended work in ordinary language when they are ambiguous. A matching saved
plan reuses its work and review history; a different file cannot silently replace
it. Missing, unreadable, nonregular or empty files stop before changes. Requested
plan review still needs a current pass; a plan whose review was never requested
is reported as independently unreviewed.

Running it is your build request: the coordinator records it for the exact plan
version current now (implementing, fixing and committing selected snapshots on
the task branch; never merging), names that version, and advances routine steps
without asking again. It dispatches the implementer for code changes, independent
reviewers for assessment, and the fixer for reported problems. The coordinator
inspects returned evidence and manages records and commits. Requested plan review
still needs a current pass. A missing
required capability, a material question, a failed required check, a changed plan
or an exhausted review budget stops the loop.

## Perform one step at a time

To go one step at a time instead (this also counts as your build request):

```text
$sf-build continue
```

This performs one eligible implementation, review or fix operation and stops.
Repeat explicitly when you want the next step. To request specific boundaries:

```text
$sf-build review
```

The coordinator submits the review group’s completion receipts together and
reads the new revision and the published assignment IDs from `round-publish`.

One full required-team code-review round runs, then stops before fixing. The CLI
selects the general reviewer and every `[build.reviewers.<id>]` specialist;
ask the agent to preview the selected team first. For example, configure security and data-integrity tables in `sf.toml`, each with its
own prompt. Comment out a whole table to remove it from future rounds. An invalid
prompt blocks the round. Changed teams require owner agreement; status exposes the
remaining frozen assignments when resuming.

```text
$sf-build fix
```

Fixes and checks run and selected snapshots are committed. It stops before the
next review. Request `$sf-build review` to obtain
fresh review and responsible-role verification; a fixer's response alone does
not clear a blocker.

## Automatic specialist selection

```text
$sf-build run --reviewers auto
```

The agent chooses each scope's specialists once, before its first review, from
the plan scope, the changed paths and each candidate's `select_when` text;
`--reviewers auto,security` always includes `security`, and
`--reviewers configured` uses the configured team even when `[build]` sets
`specialists = "auto"`. Before dispatch it announces the team:

```text
Team (auto selection): general; workflow (required); state-integrity — the stage
changes record publication in internal/workflow/engine.go.
```

Verification rounds keep the scope's team. A stage naming its reviewers uses them
plus required specialists, and final review uses every specialist the stages ran
with. See the [setup guide](../reference/configuring.md#automatic-specialist-selection).

## Review existing changes without a planning skill

Prepare the committed changes you want reviewed and identify their baseline:

```text
$sf-build review
Review the existing committed changes in project <absolute project path> from
baseline <full 40-character baseline commit ID> to current HEAD as work audit.
Outcome: verify the receipt validation behavior against the supplied requirements.
This is review-only; do not fix or commit changes.
```

This requires neither `sf-plan` nor a build request. Review findings do not
authorize fixes; to fix them, plan the fix and build that plan.

## Inspect and explicitly resume

```text
$sf-build status
Use project <absolute project path> and existing work search.
```

Status names the saved review team, for example
`Team: configured selection; saved team: general + integrity`, so a resumed
round's reviewers are visible before it starts.

Status dispatches nothing and does not resume execution. In a fresh session the
coordinator reads saved state and inspects any uncertain worker or write outcome
before continuing. Once the state is understood, request either:

```text
$sf-build continue
```

for one next eligible operation, or:

```text
$sf-build run
```

for continued execution. Answering a question alone does not resume either mode.

## Resume after answering a question

Suppose `$sf-build run` paused to ask whether an in-scope error should be shown
inline or in a dialog:

> Use the inline error and continue.

The coordinator records the answer and resumes the paused run after checking
ownership and saved work. It keeps your original stage stop. If the question came
from `$sf-build continue`, it finishes only that one operation. Answering only
"inline" records the decision and leaves work paused. This never accepts a changed
plan, starts integration, recovers a stuck lock or adds review rounds.

## Stop for an unlisted change needing approval

With `[approvals]` configured, the plan lists only `pgx` v5. During
`$sf-build run`, the implementer finds it also needs a migration library. It does
not add it; it finishes the unaffected work and asks:

> Owner approval needed: add `github.com/pressly/goose/v3` in `internal/db` to
> apply schema migrations. Alternatives: hand-written SQL runner (more code to
> maintain) or migrations outside the build (manual step).

The coordinator always brings this to you, even when the plan seems to allow it,
and records your answer:

> Approve goose v3 and continue.

The run resumes; goose v3 and later code using it need no further approval in
this work. A move to goose v4 would need a new approval. The general reviewer
blocks a matching change that neither the plan's section nor a recorded answer
covers.

## Relevant advice and existing test evidence

A fixer changing error handling receives the relevant error-test advisory. An
older, deferred naming suggestion stays in the records and is not assigned again.
The coordinator records why this subset is relevant. If later work changes the
naming, it can select that advisory again and update its disposition.

A normal report might say:

> Fixed R1-A1-F1; verification is pending. Deferred single/R1-A1-F3 (general):
> error-copy cleanup remains outside this change. Earlier advice is unchanged.
> Full history: [saved review report and writer result].

The writer's passing test result includes the tested tree and context. Reviewers
inspect that result and the code; they do not each rerun the same package. A
reviewer reproducing an uncovered empty-input case explains that gap and runs a
focused check. A later fix reruns affected checks on its changed content.

## A writer corrects its result file

Before finishing, the implementer runs its supplied read-only `result_check`
command, for example
`sf writer-result-check --project '/repo' --work 'feature' --attempt 'X-1' --json`.
It reports `writer result: checks.evidence must be a JSON string, not array`, so
the implementer joins the output lines into one string and checks again. The next
refusal says the check names tree `<old>` but the checkout's candidate tree is
`<new>`: the implementer edited after testing, so it reruns the affected check,
names the reported tree and the assignment file's `check_context`, and checks until the
result is valid. You see only the coordinator's normal report. If a
result is still rejected at observation, the stop report quotes the same
field-naming message.

## See every finding by reviewer

The final build report, and any stop on an unresolved blocker or unanswered
decision, opens with every plan and code-review finding grouped by reviewer,
followed by the usual summary:

```text
## Stage 1 (storage), current

### general (general)
- R1-A1-F1 (round 1) at store.go:42: retry continues after cancel — **verified**
- R1-A1-F2 (advisory, round 1) at store.go:10: consider renaming — **response recorded**. Response: Renamed.
- R1-A1-F3 (advisory, pre-existing, round 1) at config.go:17: timeout parsed as seconds — **no response**

### state-integrity (specialist)
- R1-A2-F1 (round 1) at store.go:88: partial write is not atomic — **open**
```

At other stops, ask for the complete finding list when you want it. The CLI's
`findings` inspection retains the full list; its JSON also includes latest saved
writer advisory dispositions with result references. Its `--open` option narrows
the list to open blockers and missing reports, and `--finding ID` shows one
current finding with its evidence and full response; `--finding stage-01/R1-A1-F1`
reaches a finding of an earlier stage, because IDs restart in each scope. A missing report never
counts as a clean review. A pre-existing finding is a defect in code the build
did not change; it does not block, and the final report lists it as a follow-up
candidate for sf-review or sf-build. One blocks only when the plan depends on
it, and then shows `Blocks because:` with the requirement.

## Stop when a finding would undo the last fix

If a new blocker would be resolved by undoing the previous fix, or repeats a risk
you already accepted, `run`, `continue` and `fix` stop before fixing. Example
(substitute the actual findings):

> Review round 3 found R3-A1-F2: the cache added by the last fix for R2-A1-F1
> returns stale prices. Removing the cache would reopen R2-A1-F1. Choose one:
> keep the cache and accept R3-A1-F2's consequence, remove it and fix R2-A1-F1
> another way, or give another direction. This stop used no review round.
> Answer with "use this choice and continue" to resume the paused operation,
> or answer alone and later run `$sf-build run` or `$sf-build fix`.

A finding that is wrong only because of something the reviewer could not see,
such as a convention agreed in conversation, also stops for your answer. The
fixer then quotes your recorded answer in its response so the verifier can read
it.

## See focused checks and final evidence

```text
$sf-build fix
```

For a retry bug, the fixer runs a check for that case while editing. The check
prints the failing assertion and exits nonzero when it reproduces the duplicate.
After the fix, the same check passes. The fixer edits the related error handling
and then runs the affected required checks on the final content, keeping the
commands, outcomes and decisive output in the result. A required check that
fails or is skipped stays visible with its status and supporting evidence.

A reviewer can reuse the reported pass when the tree and context match, while
independently assessing coverage. If the reviewer suspects a second write path,
they reread the supporting lines and may run a targeted check with that concern
stated. The final review still covers the whole feature.

## Execute ordered stages

```text
$sf-build run
```

The run advances eligible detailed stages, with stage reviews and a final
whole-feature review, without repeated permission prompts. It stops before an
outline-only stage. Return to planning to detail that stage and complete
requested plan review, then run `$sf-build run` again to accept the new version. A passing stage is stage-complete; the feature is complete
only after the final whole-feature review passes, with accepted risks visible.

For a two-stage plan with both stages detailed, run one at a time:

```text
$sf-build run --one-stage docs/plans/feature.md
$sf-build run --one-stage
$sf-build run --one-stage
```

The first command stops after stage 1 passes. The second stops after stage 2
passes and reports final review pending. The third opens and completes
whole-feature review if its checks and reviews pass. A plain `$sf-build run`
at either stage boundary runs the rest of the eligible work.

A stage's first review and the final review's first round use the full team (or
the specialists the plan lists for that stage). After a fix, only reviewers whose
blocking findings are open check the fix:

```text
Stage 2 round 2 (verification): workflow verifies R1-A3-F1 and checks the fix.
Grouped: R1-A1-F2 and R1-A4-F1 report the same defect as R1-A3-F1.
```

## Read the plan for an active stage

In the writer's frozen assignment, the plan path can also appear in the source
map. This excerpt shows a writer assigned to the second stage of a CSV export.

```json
{
  "assignment": {
    "scope": "stage-02",
    "plan": {
      "path": "/repo/.sf/plans/export.md",
      "blob": "<plan SHA-256>",
      "sources": {
        "/repo/.sf/plans/export.md": "<plan SHA-256>",
        "/repo/docs/export-brief.md": "<brief SHA-256>"
      }
    },
    "stage": {
      "name": "export-command",
      "goal": "Expose the serializer through the export command",
      "detail": "detailed"
    }
  }
}
```

The plan puts rules that apply to every stage under Shared requirements,
including the export's stable row order. Each stage labels its local rules, and
the Export command section points to the serializer contract in stage 1.
After verifying both files against their frozen hashes, the writer matches the
assigned name and goal to Export command. The writer reads that section,
the Shared requirements and owner approval entries, and the serializer contract
in stage 1 by range. The plan's repeated path still refers to one plan.
The writer reads the separate export brief in full and checks the applicable
owner decisions and approval criteria before editing.

An adopted plan might weave milestones, tradeoffs and shared requirements into
a single narrative. If the staged writer cannot reliably locate the active
stage and shared material, it reads the whole managed plan and the full
separately bound original. Full reading also applies when stage headings are
clear but the plan gives no reliable indication of which rules apply across
stages. For example, the only instruction to preserve stable row order may
appear in the stage 1 prose with no pointer from the export command stage.
Reading the whole plan in that case exposes the requirement before the writer
edits the command.

## Report prerequisites and installation problems

These responses apply to any command that encounters the condition, including
run, continue, fix and review; status only reports and never repairs or resumes.

The coordinator posts the frozen group announcement immediately before starting it.

```text
Launching build review round 2
  backend      native (execution.backend)
  coordinator  claude-code
general:
  harness  claude-code (coordinator)
  model    opus (execution.models.claude-code)
  effort   xhigh (execution.roles.general-reviewer)
security:
  harness  claude-code (coordinator)
  model    opus (execution.models.claude-code)
  effort   high (build.reviewers.security)
```

When preparation finds a required worker that cannot be launched as configured,
no worker in that group starts:

```text
Review stopped before launch. The build security reviewer selects Codex with
explicit effort, and Orca needs a model to send that effort. Set a model under
[execution.models.codex] or in that reviewer's Codex entry, then request
$sf-build continue.
```

If Orca instead refuses a worker at start, other workers may already be running
and that attempt is unknown; report it as such and recover rather than saying
nothing started.

For a requested plan review that is stale because reviewer instructions changed:

```text
Next: Use sf-plan to resolve the changed reviewer instructions and refresh review.

Implementation must wait for a current plan-review pass. The plan previously
passed, but the reviewer instructions have changed. A code-change freshness check
cannot carry that pass forward. Agree on the reviewer instructions and obtain a
new full review, then request sf-build run.
```

If this invocation already supplied a build request, report that it remains valid
for the unchanged plan; do not say implementation was never requested or ask for
another acceptance. Otherwise say "Implementation hasn't been requested yet."

For a missing project executable, report:

```text
The project's skill installation is incomplete: its required executable is
missing. Work stopped before implementation or review. The project installation
needs repair before this command can continue.
```

Do not substitute an internal repair command for a skill command or claim repair
or review happened. An installation mismatch is explained the same way, naming the
actual mismatch. After a successful status inspection, say "I checked saved
progress; no work was resumed" rather than listing internal commands.

## Recover interrupted build work

```text
$sf-build recover
```

The request itself authorizes immediate recovery without a worker-stop
confirmation prompt. Recovery inspects source edits, commits and saved progress,
then revokes and releases ownership. If a reviewer already saved a valid result,
recovery reports that it kept the result. Partial edits, reports, findings,
budget and build permission survive. Old agents may still run.

A worker nobody can still observe, such as one started by a closed session, is
marked abandoned and named, with a warning that it may still be running. A worker
that can still be reached stays open and is stopped or observed on your next
explicit resume. Recovery never claims a worker stopped.

Resolve any remaining source or review inconsistency, then explicitly resume when
eligible:

```text
$sf-build continue
```

If Codex hits its session limit during a review, open the same checkout in a
new session and use plain `sf-build continue`. The coordinator says ownership
moved, keeps eligible reports and continues the pending review. For a writing
lock with missing or unsettled attempts, explicitly recover and resume:

```text
$sf-build run --recover
```

Recovery runs first with the same rules; the run then resumes from the recovered
state and stops on the usual conditions.

## Cancel a stuck build-review round

If an incomplete round cannot finish, say “Cancel this round.” Once its
recorded attempts are terminal, the coordinator records your choice. The
round's reports, findings and responses stay in history and the round uses no
budget. Use `sf-build continue` to open the next eligible round, with new reviewer
options if you want to change the team.

## Explicit local integration

```text
$sf-build integrate --into main
```

When main is already included in the reviewed snapshot, reuse the passing review
and checks without another reviewer round, then fast-forward main locally. If
main has diverged and Git merges its pinned commit cleanly, commit exactly that
automatic result and publish it; the report says the approval was reused and no
new checks or reviews ran, even after a pass on the last allowed round:

```text
Integrated into main at 4f1c… (clean merge of reviewed 9ab2… and main 77de…).
Reused the reviewed pass: no new checks or reviews ran; rounds 3 of 3 unchanged.
```

If the main checkout has an untracked `notes.md` unrelated to the candidate, the
same command preserves it and completes the fast-forward. If the candidate adds
`notes.md`, integration stops and reports the collision so the owner can decide
what to do with the local file.

If the merge conflicts, the fixer resolves it and runs affected checks, then the
saved team reviews the resolution in a focused integration round (and the usual
fix/verification loop) before publishing; that needs remaining review budget.
An unchanged accepted plan needs no repeated build request. New plan versions,
material decisions and exhausted budgets stop for the owner. Another target move
stops instead of repeatedly restarting integration. Nothing is pushed or deleted.

If Git publication succeeded but recording was interrupted, the same explicit
command records the already-prepared candidate without another merge or review;
a changed source or target requires inspection. Accepted risks and advisory
follow-through remain visible in the integration report.

## Regression evidence for a fix

A finding reports that retry attempts continue after cancellation. The fixer
adds a focused test because the case has no coverage, runs it before changing the
retry logic, and runs it again after the fix. The test stays in the patch. The
finding response can say “`TestRetryStopsOnCancellation` failed before the fix
because a retry ran after cancellation. The same test passed after the fix.”

## Custom implementer and fixer guidance

Create short repository prompts, for example `sf-prompts/build/implementer.md`:

```markdown
Follow the service/repository boundaries in src/. Keep generated API clients
unchanged; update their source definitions and use the documented generator.
```

And `sf-prompts/build/fixer.md`:

```markdown
For corrected defects, add a focused regression test when meaningful. Explain
any disputed finding using the relevant requirement and a concrete code example.
```

Select them in `sf.toml`:

```toml
[build.implementer]
prompt = "sf-prompts/build/implementer.md"

[build.fixer]
prompt = "sf-prompts/build/fixer.md"
claude-code = { model = "opus", effort = "high" }
```

Read-only preview: `sf build-writers --project .` (or add `--operation fix --json`
to inspect only the fixer and its exact dispatch text). Then use `$sf-build run`
or `$sf-build fix` normally. The coordinator announces the selected writer and
prompt before dispatch. Each prompt replaces that role's bundled task guidance;
mandatory scope, authority and evidence rules still apply. Missing or invalid
selected prompts stop the operation. Remove only a role's `prompt` key to restore
its bundled guidance; the fixer above keeps its Claude Code model and effort.
Other execution settings come from `[execution]` in `sf.toml`.

## Switch backend for one command

```text
$sf-build --backend native continue
```

The command uses backend `native (--backend)` for the launch groups it prepares,
without editing the file. Nothing is saved: a later `$sf-build continue` without the
option uses `execution.backend` again, and a handoff never carries it, so pass it
again on the receiving command. Groups prepared earlier keep their frozen backend.
The option goes before the command and works on every command, including saved
work; within one command, an answer-and-resume keeps it.

## Select a task configuration

```text
$sf-build --config sf-configs/frontend.toml run
```

The agent reports `Loaded configuration: /absolute/project/sf-configs/frontend.toml`
after validation and before starting work. Prompt paths remain project-relative.
Omit `--config` on resume to reuse the task's saved selection. New work without
this option loads `sf.toml`, or visibly reports built-in defaults if absent.
An explicit missing or invalid file stops; a different file for saved work refuses.
There is no configuration inheritance or merging.

For backend setup and mismatch diagnostics, see the installed configuration guide (`reference/configuring.md`, Execution settings). New projects can select `sf init --execution orca`; omission selects native.

One explicit command keeps the worker settings frozen when it first dispatches
for every later worker it dispatches (implementation, review rounds, fixes and
later stages) on native or Orca execution. A new explicit command freezes the
current settings for newly prepared workers; pending workers keep theirs.

For example, `$sf-build run` dispatches its implementer, reviewers and fixer
under one frozen settings profile; changing a selected model or effort in
`sf.toml` mid-run stops the next worker group instead of silently adopting it. A
later explicit `$sf-build continue` uses the then-current settings for new workers.

## Resume after shutting down the laptop

Reopen the same conversation and invoke `sf-build run`. The coordinator
validates its durable credential from the configured records root, inspects
partial work and worker state, and continues only when the existing gates allow
it. Temporary-folder cleanup does not lose ownership. If that session's
credential is unavailable, use `sf-build run --recover`. From a new session,
plain `run` can take over review ownership.

## Malformed reviewer report

Reviewers run the supplied `reviewer-result-check` command before finishing.
If a completed report still has a format error, the active review gets one
linked replacement for that assignment. Valid peer reports stay recorded and
the malformed attempt does not count as a completed round. A second malformed
report stops the operation with its diagnostic.
