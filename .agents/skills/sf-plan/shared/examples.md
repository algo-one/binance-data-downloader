# Planning workflow examples

These are illustrative conversations, not recorded live validation. Paths and
work IDs are examples; use files that exist in your project. The examples use
Codex's `$sf-plan` invocation; use your harness's skill invocation when different.
The agent uses the `sf` executable for records. Skill commands such as `adopt`
are not `sf` executable subcommands such as `sf adopt`.

`--name` selects the saved plan's record name. For a new plan, the default is the
input filename without `.md`. It does not change the title or input filename.
For example, `$sf-plan adopt frontend-library.md --name ui-components` saves the
managed plan to `.sf/plans/ui-components.md` with the default records root.
The skill rejects `--work`; use `--name`. The executable keeps `--work` internally.

Keep later operations in the same project and work context. In a new session,
identify the project, work ID and returned managed plan path; do not rely on the
old conversation. These examples do not authorize any actual work.

## Cross-stack writing guidance

With `default`, `frontend` and `backend` configured under `[plan.guidance]`, run:

```text
$sf-plan create --guidance frontend,backend docs/features/account-settings.md
```

The planner reports reading the default, frontend and backend guides in that
order. Future revisions and stage detailing use the saved names with the
current guide text. To replace the named selection on a later revision, use
`$sf-plan revise --guidance backend`. The configured default still loads first.
See [setting up plan-writing guidance](../reference/configuring.md#plan-writing-guidance).

## Native planning, adoption and automatic review

Use your harness's native planning mode to discuss:

```text
Compare frontend component libraries for this application. Inspect the existing
UI, clarify our constraints and help me choose an approach. Do not implement.
```

Once the direction is agreed, ask the native planner:

```text
Save the agreed plan to docs/plans/frontend-library.md. Include the goal, scope,
constraints, owner decisions, proposed approach, acceptance criteria, references
and unresolved questions. Do not implement.
```

Then invoke:

```text
$sf-plan adopt docs/plans/frontend-library.md --name frontend-library
```

The skill preserves the input, saves an exact managed copy and reports its path
and identity. It automatically runs one required-team plan-review round, then
stops. Findings do not trigger an automatic rewrite. Missing review capability
leaves a saved requested review incomplete, with its blocker reported.

### Custom reviewers

Reviewers come from the project repository. This example overrides the general
reviewer and adds a security specialist:

```text
sf.toml
sf-reviewers/
  plan/
    plan-assessment.md
    security.md
```

Add the prompt paths alongside the existing settings in `sf.toml`.

```toml
version = 1

[plan.general]
prompt = "sf-reviewers/plan/plan-assessment.md"

[plan.reviewers.security]
prompt = "sf-reviewers/plan/security.md"
```

The file `sf-reviewers/plan/plan-assessment.md` could contain the following.

```markdown
# General plan review

Summarize the intended behavior from the supplied sources. Assess whether the
plan covers those requirements, fits the existing code, identifies dependencies
and stage boundaries, and provides appropriate validation. Identify unnecessary
complexity and material gaps that would prevent implementation.
```

And `sf-reviewers/plan/security.md` could contain:

```markdown
# Security plan review

Assess the plan's trust boundaries, authorization decisions, handling of
sensitive data, and failure paths. Identify security requirements or validation
that the plan leaves unresolved within this remit.
```

Adapt both prompts to the project. A configured general prompt replaces the
bundled method, including its paraphrase, checklist and simplicity assessment.
Omit `prompt` under `[plan.general]` to use the bundled method. Build and
standalone review use `[build.general].prompt` and `[review.general].prompt`,
respectively. A specialist exists only when its table names a prompt; an unreferenced
specialist file has no effect. Prompts describe what to assess; the system supplies
the mandatory protocol, including evidence, independence, result format and
verification. Leave CLI and report-format instructions out of the prompts.

Ask the agent to preview the selected team for the project before requesting
review. The preview starts no agents; check that it names the repository general
prompt and `security` specialist. Then request `$sf-plan review`. The
round resolves and freezes the selection again. A broken or blank configured prompt
prevents the team from launching and the skill reports the reviewer and file.

If a selected prompt or team selection changes after a round starts, the active
round cannot silently adopt the change. A round waiting for results requires the
original selection to be restored. After a completed round, agree to the team change
with the owner and start a new full-team round; findings remain outstanding. If a
removed specialist has an outstanding blocker, agree on a qualified replacement to
verify it, or explicitly accept the risk. To remove a specialist from future teams,
remove or comment out its whole table; commenting out only `prompt` is invalid.
See the [selection reference](../reference/cli.md#plan-reviewers) for path rules
and [plan-review reference](../reference/cli.md#plan-review-stages-and-handoff)
for team-change details.

This is an illustrative setup, not a live validation: dispatch of repository-defined
reviewer prompts is untested. See the validation summary (`README.md` in the source repository).

### Automatic specialist selection

With `security` and `data-integrity` plan specialists configured, let the agent
choose for one plan while always including `security`:

```text
$sf-plan --reviewers auto,security create docs/features/import.md
```

Each candidate needs a `select_when` text in its `[plan.reviewers.<id>]` table;
`specialists = "auto"` under `[plan]` makes auto the default, and
`--reviewers configured` turns it off for one plan. Before the first round the
agent reads the brief and plan, chooses once, and announces the team:

```text
Team (auto selection): general; security (named); data-integrity — the plan
adds a migration for the imports table.
```

Later rounds reuse that team. See the
[setup guide](../reference/configuring.md#automatic-specialist-selection).

## Adopt without automatic review, then request it later

```text
$sf-plan adopt docs/plans/frontend-library.md --name frontend-library --no-review
```

The saved plan is independently unreviewed (`never-requested`). This invocation
dispatches no reviewers and does not promise a deferred review. Later, in that
same work context:

```text
$sf-plan review
```

Review uses the same managed plan and sources. Once requested, a current pass is
required before implementation; `--no-review` cannot erase that obligation.

## Create from a brief

When you have requirements rather than an implementation plan:

```text
$sf-plan create docs/features/search.md --name search
```

The skill first asks every material question in one message. Once you answer,
it creates the plan, has the required team review it and revises it until a review passes, a question needs you, or the
round budget runs out. If Git shows the brief is uncommitted, the skill asks
about it before starting the first review. For example, reply:

> Commit only `docs/features/search.md`, then continue planning.

Review then starts from the commit that includes the brief. You can also ask
to review as-is. If you later commit the unchanged brief on its own to prepare
for build, the pass stays current.

To save the plan without review:

```text
$sf-plan create docs/features/search.md --name search --no-review
```

Unlike adoption, creation develops an implementation approach from the supplied
brief. It preserves the brief rather than copying it into another source brief.

## Changes needing owner approval

With `[approvals]` naming `sf-prompts/approvals.md` (new direct dependencies and
public API changes), `$sf-plan create docs/features/orders-db.md` writes:

```markdown
## Changes needing owner approval

The owner's build request approves exactly these entries for this work:

- Stage 1: add `pgx` v5 as a direct dependency in `internal/db`.
- Stage 1: add `created_at` and `status` to the `/v2/orders` response, no removals.
- Stage 2 (outline): none yet; listed when the stage is detailed.
```

An entry such as "update dependencies as needed" is a plan-review blocker, as is
a missing section or a planned dependency the section omits. Without
`[approvals]`, the plan has no such section.

## Resolve findings

`create` already revises until a review passes. When review stops with blockers
(for example after `adopt`, or when you want to direct the revision):

```text
$sf-plan revise
Address the review findings. Ask me about material choices.
```

For two outstanding blockers, the coordinator submits both in one
`plan-response` using the `responses` array. It carries the returned
revision forward and publishes the next round with one `round-publish`.

Revision preserves findings and responses. Once review is requested, revised
plans receive full or focused review, including responsible-role verification of
outstanding findings. A material owner question or exhausted budget can stop the
operation. Do not assume that requesting revision guarantees a passing result.

## Review stop summary

After reviewing an adopted plan, the skill might reply:

> Round 1 finished with one open blocker. Two review rounds remain.
>
> **R1-A1-F1** · The plan needs an acceptance check for empty queries.
> The security reviewer also suggested rate limits as an advisory.
>
> Run `$sf-plan continue` for one revision step or `$sf-plan run` to
> revise and review until the plan passes or needs your input.

For the complete finding history grouped by reviewer, run:

```text
sf findings --project /home/dev/search --work search
```

For only the open blockers, or one current finding with its evidence and full
response, or (with its scope) a finding of an earlier scope:

```text
sf findings --project /home/dev/search --work search --open
sf findings --project /home/dev/search --work search --finding R1-A1-F1
sf findings --project /home/dev/search --work search --finding plan-review/R1-A1-F1
```

## Continue or run after an adoption review

If adoption's first review found blockers, choose one step:

```text
$sf-plan continue
```

Or let revision and review repeat to a pass or stopping condition:

```text
$sf-plan run
```

Both stop for material owner decisions, an exhausted budget or unavailable required
evidence. `continue` stops after the revision; another invocation reviews it.
`run` does both without needing another command between eligible steps.

## Reviewed-plan handoff

An example completion message (substitute the actual paths and review facts):

> Reviewed plan: /projects/shop/.sf/plans/search.md (`skills/planning/shared/projects/shop/.sf/plans/search.md` in the source repository).
> Independent review passed with no accepted risks.
> Your original `/projects/shop/docs/plans/search.md` is unchanged; revisions are
> saved in the managed copy linked above.
> Run `$sf-build run` from `/projects/shop` to build this version. No plan path is
> needed because this folder remembers the work and its current plan. A new
> worktree does not inherit the local records.
> Implementation hasn't been requested yet.

With a saved task configuration, name the absolute loaded file and keep it for the
build; the build reuses that selection when invoked in the same working folder.
Do not recommend building while requested review remains incomplete or stale.

## Build an independently unreviewed plan

If you deliberately want to proceed without independent plan review:

```text
$sf-plan adopt docs/plans/small-change.md --name small-change --no-review
$sf-build run
```

The build reports that it starts from an independently unreviewed plan. This is
allowed only while review has never been requested; a build cannot bypass
requested review or clear its blockers.

## Hand off to implementation

When status shows a current review pass (or the plan was saved with `--no-review`):

```text
$sf-plan status
```

Status returns the portable handoff, including identity, source fingerprints,
review status and remaining obligations. Give that handoff to `sf-build`, even
when using another session or harness, and run it:

```text
$sf-build run
```

Running the build is your one acceptance step: it records your build request for
the exact plan version current at that moment, which covers implementing, fixing
and committing selected snapshots on the task branch. It never merges. It cannot
infer a review pass or discard obligations missing from a previous conversation.
Any later plan or binding-source change needs a new `$sf-build run`; ordinary code
changes do not. See the implementation skill's own examples for execution
boundaries.

## Split work into reviewable stages

```text
$sf-plan create docs/features/import.md --name import
Plan single-file import and batch import as two detailed stages.
```

1. **Single-file import.** Provide a command that validates and saves one file.
   Check that valid input creates a record and invalid input leaves storage
   intact.
2. **Batch import.** Apply the single-file operation to an ordered list and give
   a result for each file. Check processing order and how a mixed batch reports
   successes and failures.

The batch stage depends on the single-file behavior. Each stage has a usable
deliverable and its own review and checks. Validation and storage belong
together in the first stage because its acceptance criteria cover the complete
single-file operation. Both stages can be detailed up front because the
single-file contract and batch error behavior are already agreed.

## Progressive detail for staged work

Start with a brief describing the whole feature:

```text
$sf-plan create docs/features/import.md --name import
Plan the whole feature. Outline the later import stage if its design depends on
measurements from the first stage.
```

Each stage stays one reviewable concern, and a stage needing only some
specialists names them:

```text
Stage 2 — Batch import (detailed)
...
Reviewers: state-integrity
```

`sf-build` reviews that stage with the general reviewer plus `state-integrity`;
final review uses the build's saved team. When `[build]` sets
`specialists = "auto"`, every detailed stage names its build specialists with a
reason each:

```text
Reviewers: state-integrity
- state-integrity: batches write import records and resume after interruption.
```

Build the reviewed plan with `$sf-build run`. An outline-only stage cannot
execute. When the active stage has passed, use `revise` to detail the next stage.
If it calls for a different guide, name it in the same request:

```text
$sf-plan revise --guidance backend
Detail the next outlined stage using the completed stage's evidence. Preserve
stage order, names and goals and the existing review history and budget.
```

The skill reads the default if configured, then the `backend` guide, before
drafting. When `detail` publishes the revision, it saves `backend` as the named
selection. Use `$sf-plan revise` without `--guidance` to keep the saved guide
names. The revised plan needs a current review pass when review was requested,
then a fresh `$sf-build run` for that exact version. Finishing the first stage
still leaves the later stages to build.

## Inspect or resume in a new session

```text
$sf-plan status
Use project <absolute project path> and existing work frontend-library.
```

Status only inspects saved state and handoff. It does not start review or revise.
After inspecting it, request the operation you actually want, such as
`$sf-plan review` or `$sf-plan revise`. Answering a material question alone does
not resume work. An adoption retry must not overwrite a different saved plan or
reset review findings or budget.

## Continue or run a saved plan

```text
$sf-plan create docs/features/search.md --name search --no-review
$sf-plan continue
```

Continue requests independent review and completes one eligible review step. If
that round finds blockers, the next `continue` revises and stops; another
`continue` reviews the revision and verifies the original findings.

```text
$sf-plan adopt docs/plans/small-change.md --name small-change --no-review
$sf-plan run
```

Run explicitly requests review even after `--no-review`, and iterates until a
current pass or a stopping condition. It stops before implementation.
If an owner decision stops it, answer the question and issue a fresh `$sf-plan run`
to resume; the answer alone does not restart it.

## Stop when a finding would undo the last revision

If a new blocker would be resolved by undoing the previous revision's change,
or repeats a risk you already accepted, `run` stops before revising. Example
(substitute the actual findings):

> Review round 2 found one blocker, R2-A1-F1: the retry limit added in revision 1
> to answer R1-A2-F1 makes slow imports fail. Undoing that limit would reopen
> R1-A2-F1. Choose one: keep the limit and accept R2-A1-F1's consequence, undo
> the limit and resolve R1-A2-F1 another way, or give another direction. This
> stop used no review round; 1 round remains. Answer, then run `$sf-plan run`.

The same stop happens when a finding is wrong only because of something the
reviewer could not see, such as a decision made in conversation. Your answer is
then written into the revised plan as a dated owner decision so the next
reviewer can read it.

## Focused plan revision review

After a full review of a plan, suppose you revise its Markdown to fix one
state-integrity blocker. With the same brief, stage boundaries, code and team,
`$sf-plan continue` can launch just the general and state-integrity reviewers.
The general reviewer examines the edit and earlier coverage. State-integrity
verifies the open response. If the general reviewer requests a full review,
`continue` stops at the end of the focused step and `run` can proceed to the
full team after responses to outstanding blockers are recorded.

## Stale plan review status

After `$sf-plan status`, if only inspected code changed and the completed review
has no unresolved blockers and still uses the same reviewers and instructions, report:

```text
Next: sf-plan continue

The plan is unchanged, but code changed since its review. The previous review is
complete with no unresolved blockers; it needs a freshness check before you can build.
The agent will ask the general reviewer whether the code changes affect the plan
or any earlier verified fixes. If they do, a new full review is needed. One of three review rounds is used;
two remain. Implementation hasn't been requested yet.
```

This also applies after a pass that included fixed, independently verified
blockers. For example, after unrelated configuration changes land:

```text
$sf-plan continue
```

The general reviewer receives the delta and earlier finding, response and
verification evidence. An `Unaffected` assessment preserves the pass and those
resolutions without using another round. An `Affected` or uncertain assessment
requires a full-team round; it cannot carry the old evidence forward. A response
without responsible-role verification remains an unresolved blocker.

If the saved evidence also confirms a changed reviewer selection or protocol,
report the required owner decision instead. For example, when the general
reviewer's instructions changed:

```text
Next: Tell me whether to restore the previous general-reviewer instructions or
approve using the updated instructions for a new full review.

The plan is unchanged, but code and reviewer instructions changed since its
review. The previous pass does not cover this context, so implementation must
wait. I recommend reviewing with the updated instructions if that edit was
intentional. Changing the review team or its instructions needs your approval;
the agent cannot carry the old pass forward through a code-only check.
One of three review rounds is used; two remain. Implementation hasn't been
requested yet.
After the decision and any restoration, run sf-plan continue to resume.
```

These are example reports, not authorization to restore files or change reviewers.
Include the actual changed reviewer or protocol, remaining budget and relevant
advisories from saved evidence. A pass for unchanged plan text does not resolve
stale review context. Status only reports; it does not start recovery or build.

For a shared protocol change with no prior agreement to use the update:

```text
Next: Confirm whether to use the updated reviewer instructions for a new full review.

Your plan is unchanged and previously passed review. The shared reviewer
instructions now differ from those used for that review. The exact edit is
unknown because the earlier instructions are unavailable. The old pass remains
recorded but is no longer current. A code-change freshness check cannot resolve
changed reviewer instructions. I recommend reviewing with the updated instructions.
One of three rounds is used; two remain, and the existing advisories are preserved.
Implementation hasn't been requested yet.
```

If both instruction versions are available, replace the unknown-edit sentence
with the actual change. If the owner already agreed to the update and requested
review, perform the authorized review without another approval question. Report
actual saved findings and budget, not the example's numbers.

## Take over a locked plan review

When Codex hits its session limit during a plan review, open the same checkout
in a new session and ask to continue the saved plan:

```text
$sf-plan continue
```

The coordinator says ownership moved from the previous session to this one.
If the general reviewer already saved a valid report, recovery keeps it. The
new session runs only the eligible unfinished assignments. Use `sf-plan run`
to continue through multiple eligible steps.

## Recover a records or writing lock

```text
$sf-plan recover
```

The request itself authorizes inspection and immediate lock release; there is no
worker-stop confirmation prompt. Recovery preserves partial edits, keeps valid
reviewer reports and stops without review or revision. Old agents may still run.
Resume separately with `sf-plan continue` when status permits. Installation
changes or changed review inputs may need reconciliation first.
A reviewer nobody can still observe is marked abandoned and named, with a warning
that it may still be running; its replacement is reviewed on the next explicit
`sf-plan continue`.

The coordinator posts the frozen group announcement immediately before starting
it, including for replacement groups.

```text
Launching plan review round 1
  backend      native (--backend)
  coordinator  codex
general:
  harness  codex (coordinator)
  model    gpt-6.1-sol (execution.models.codex)
  effort   high (plan.general)
```

If preflight finds that a required reviewer cannot run as configured, no
reviewer starts and no round is used.

## Cancel a stuck plan-review round

If changed inputs leave an incomplete round unable to finish, say “Cancel this
round.” After all recorded attempts are terminal, cancellation saves its reports
and findings as history without spending another round. You can then ask to
continue with a different reviewer selection. Existing blockers still need
ordinary resolution.

## Switch backend for one command

```text
$sf-plan --backend native continue
```

The command uses backend `native (--backend)` for the launch groups it prepares,
without editing the file. Nothing is saved: a later `$sf-plan continue` without the
option uses `execution.backend` again, and a handoff to `sf-build` never carries
it, so pass it again on the build command. Groups prepared earlier keep their
frozen backend.
The option goes before the command and works on every command, including saved
work; within one command, an answer-and-resume keeps it.

## Select a task configuration

```text
$sf-plan --config sf-configs/frontend.toml create docs/brief.md
```

The agent reports `Loaded configuration: /absolute/project/sf-configs/frontend.toml`
after validation and before starting work. Prompt paths remain project-relative.
Omit `--config` on resume to reuse the task's saved selection. New work without
this option loads `sf.toml`, or visibly reports built-in defaults if absent.
An explicit missing or invalid file stops; a different file for saved work refuses.
There is no configuration inheritance or merging.

For backend setup and mismatch diagnostics, see the installed configuration guide (`reference/configuring.md`, Execution settings). New projects can select `sf init --execution orca`; omission selects native.

One explicit command keeps the worker settings frozen when it first dispatches
for every later plan reviewer or reassessment it dispatches, across rounds, on
native or Orca execution. A new explicit command freezes the current settings
for newly prepared workers; pending workers keep theirs.

For example, `$sf-plan run` dispatches every plan review round under one frozen
settings profile; changing a selected model or effort mid-run stops the next
round instead of silently adopting it.

## Resume after shutting down the laptop

Reopen the same conversation and invoke `sf-plan continue`. The coordinator
validates its durable credential from the configured records root, inspects
partial work and worker state, and continues only when the existing gates allow
it. Temporary-folder cleanup does not lose ownership. If that session's
credential is unavailable, use `sf-plan recover` first. From a new session,
plain `continue` can take over review ownership.

## Malformed reviewer report

Reviewers run the supplied `reviewer-result-check` command before finishing.
If a completed report still has a format error, the active review gets one
linked replacement for that assignment. Valid peer reports stay recorded and
the malformed attempt does not count as a completed round. A second malformed
report stops the operation with its diagnostic.
