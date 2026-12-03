# sf-plan help

`help`, `--help`, `-h` or no arguments shows the overview. `help <command>` or
`<command> help` shows that command's help. Any of these reads no files,
runs no CLI command, dispatches nothing and changes nothing. An unknown entry
point shows the overview.

Reply with the fenced block below, copied character for character and including
its opening ```text and closing ``` fence lines, so it renders as monospace
text with its columns intact. Never reflow it into prose, convert it to a list
or table, or drop the fence. Add nothing before or after it, then stop.

## Overview

```text
sf-plan: create, adopt and review implementation plans.

Usage: sf-plan [--backend ID] [--config FILE] <command> [arguments]

Commands:
  create <brief.md>   Create a plan and review it until it passes.
  adopt <plan.md>     Save an existing plan; review unless --no-review.
  review              Review the plan once with the assigned reviewers.
  continue            Perform one saved review or revision step.
  run                 Repeat saved review and revision steps until stopped.
  recover             Recover interrupted ownership, then stop.
  revise              Address review findings and save a new plan version.
  status              Show the plan status and handoff without changing anything.
  help                Show this text.

Configuration (put before the command):
  --config FILE  Select one complete TOML file; no merging or inheritance.
  --backend ID   Use this registered backend for this command only. See
                 sf help init for the list. The override replaces
                 execution.backend and is never saved. Prepared groups keep
                 their frozen backend. Pass it again for later commands
                 and handoffs.
  New work defaults to sf.toml, then built-in defaults if absent. Existing
  work reuses its saved selection. Every non-help invocation reports the
  absolute loaded file or built-in defaults before work. Explicit file
  errors stop the operation. Both options apply to every command below.

Worker execution uses the selected configuration: native or local Orca.
See the configuration guide for setup and mismatch diagnostics.
Ownership credentials survive shutdown. Explicit resume in the same conversation
validates saved ownership and inspects partial work before continuing.
From a new session, continue or run takes over review or records ownership.
A writing lock requires explicit recover unless there is a recorded writer
attempt and every attempt under the lock is terminal.
If a round cannot finish, ask to "cancel this round." Accepted reports and
findings stay in history and the round uses no budget.
Before each group starts, the session shows its backend and coordinator
harness, then one block per worker listing its harness, model and effort
with their sources, one per line.

Notes:
  - Planning does not implement or merge changes. When the plan is ready,
    run sf-build run: that accepts this exact plan version and starts work.
  - Continue and run request independent review, including after --no-review.
  - Commands that review accept --reviewers id,id, --reviewers auto,
    --reviewers configured or --general-only first; the selection is saved
    for the plan. See help create.
  - Create and revise accept leading --guidance id,id for repository writing guides.
  - With [approvals] configured, plans list the changes needing your
    approval; sf-build run approves exactly those of detailed stages.
  - When review or revision stops, the reply summarizes the outcome, open
    blockers and decisions. For the complete list by reviewer, run
    sf findings --project ROOT --work ID
    Add --open for open blockers only, or --finding ID for one current
    finding's evidence and full response (SCOPE/ID for an earlier scope).
  - A new conversation or an answer alone does not resume work.

The skill batches completion receipts and publishes ready plan reports together.
During revision it records finding responses together before verification.
A malformed reviewer report gets one replacement in the same review round.
```

## Command: create

```text
sf-plan create: create or resume a plan from a brief.

Usage: sf-plan create [--guidance id,id]
                     [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only] <brief.md>
                      [--name <name>] [--no-review]

Options:
  --guidance id,id  Add named writing guides to the repository default when configured.
                    Put this before the brief. The plan saves the names in order.
  --name <name>  Choose the saved plan's name (the work ID used in records).
                 Defaults to the input filename without .md for a new plan.
                 Does not change the document title or original filename.
                 Use 1-80 letters, digits, hyphens or underscores; start
                 with a letter or digit. --work is not accepted; use --name.
  --no-review    Save the plan without independent review.
                 Refused together with a reviewer option.

Reviewer options (put them before the brief, in either order with --guidance):
  --reviewers id,id  Use the general reviewer and only these specialists.
  --reviewers auto   The agent chooses specialists from their select_when
                     texts, with a reason each; auto,id,... also includes
                     the named ones. Required specialists always run.
  --reviewers configured  Use the configured team even when the
                     configuration sets specialists = "auto".
  --general-only     Use the general reviewer alone.
  Without either, a saved selection or every specialist not marked opt_in
  in the selected configuration reviews (the agent chooses when it sets
  specialists = "auto"); --reviewers can also name opt-in specialists.

Reads the Markdown brief and the project code, then asks all important
questions together in one message. After you answer, the rest runs on its
own: the skill saves the plan at its default (or a path you choose) and
returns its path and identity, then the required team reviews it and it is
revised until a review passes, a decision needs you, or the round budget
runs out. Does not implement.

Use a flat ordered list for work that needs multiple stages. Each stage is
one concern sized for a focused implementation pass and independent review.
Detail predictable stages up front. Use outline when earlier results are needed.
A stage may name build reviewers with a Reviewers: line. sf-build uses the
general reviewer plus those specialists. When the build configuration sets
specialists = "auto", every detailed stage names them, with a reason each.

When sf.toml names an approvals file under [approvals], the plan gets a
"Changes needing owner approval" section listing each matching change as a
specific item or a limited area, or None. Reviewers block a missing section,
an unlisted matching change or a vague entry. Without the file, no section.

Before the first review, flags uncommitted binding files that would block
build. Choose to commit those files first or review the checkout as-is.
Refuses a missing or unreadable brief. Never copies or edits the brief.
```

## Command: adopt

```text
sf-plan adopt: save an existing plan without redrafting it.

Usage: sf-plan adopt [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only] <plan.md>
                     [--name <name>] [--no-review]

Options:
  --name <name>  Choose the saved plan's name (the work ID used in records).
                 Defaults to the input filename without .md for a new plan.
                 Does not change the document title or original filename.
                 Use 1-80 letters, digits, hyphens or underscores; start
                 with a letter or digit. --work is not accepted; use --name.
  --no-review    Save without starting independent review.
                 Refused together with a reviewer option.

Example: sf-plan adopt frontend-library.md --name ui-components
Saves to .sf/plans/ui-components.md with the default records location.
Without --name, this example uses frontend-library as the name.

Saves an exact managed copy and preserves the original as a binding source.
No separate brief is required. Reports the name, managed path and identity.
Does not overwrite another work.

By default, immediately runs one required-team review round, then stops.
--no-review saves it as independently unreviewed without
starting review. Request review later with sf-plan review.
The flag cannot cancel a review already requested for the same work.

Refuses missing, unreadable or blank input. Gaps remain explicit; adoption
does not rewrite or implement the plan. Review findings are
addressed separately with revise. Use continue for one revision or review
step, or run to repeat until a pass or stopping condition. To build the
saved current plan, run sf-build run from the same working folder; no plan
path is needed. The handoff gives the absolute managed plan path.
```

## Command: review

```text
sf-plan review: review the plan once with the assigned reviewers.

Usage: sf-plan review [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only]

You can request review after creating the plan; it uses the same workflow.

If only inspected code changed after a complete review with no unresolved
blockers, one general reviewer can check the delta, including earlier verified
fixes. An unaffected result preserves the review without spending a round.
An affected plan or verification requires a full-team round.
After a Markdown-only revision, a focused round can use the general reviewer
and the responsible roles for open findings.

Resolves the required team from the repository (the general prompt, bundled or
`[plan.general].prompt`, and the selected specialists in sf.toml), gives each
reviewer the same plan in a fresh context, and records every report. Stops after the review without revising.

The budget is `plan.review_rounds` in `sf.toml` (default three completed
rounds); `status` shows the remaining rounds. A blocked or failed reviewer
does not count as a pass. Changing the team or adding rounds needs your
approval.
```

## Command: revise

```text
sf-plan revise: address review findings and save a new plan version.

Usage: sf-plan revise [--guidance id,id]

  --guidance id,id  Replace the saved guide names when publishing the revision.
                    Applies when revise details a later stage.
                    Omit to keep saved names. The configured default still applies.

Addresses every blocking finding and saves the revised plan. If review
was requested, the new version needs full or focused review, and each
responsible reviewer must verify their findings. You decide important
choices and whether to accept risks.

Any change to the plan, even cosmetic, is a new version; sf-build run
accepts only the version current when you run it.
```

## Command: status

```text
sf-plan status: show plan status and handoff.

Usage: sf-plan status

Shows the saved plan, review progress and next step. Does not start agents,
change saved work or resume execution.
```

## Command: help

```text
sf-plan help: show help.

Usage: sf-plan help [command]
       sf-plan <command> help

With no command, shows the overview. Reads no files and runs no
commands.
```

## Command: continue

```text
sf-plan continue: perform one saved planning step.

Usage: sf-plan continue [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only]

Selects and announces one eligible review or revision step, then stops.
Requests independent review even for a plan saved with --no-review.
Uses existing saved work; it does not create or implement a plan.
```

## Command: run

```text
sf-plan run: iterate saved planning work.

Usage: sf-plan run [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only]

Repeats eligible review and revision steps until a current pass, owner
decision or other stopping condition. Also stops to ask you, without using
a round, when a new finding would undo the previous revision's change or
repeats a risk you already accepted. Requests independent review even for
a plan saved with --no-review. Uses existing saved work and budget.
It does not create or implement a plan. An answer alone does not
resume a stopped run.

One explicit command keeps the worker settings frozen when it first
dispatches for every later plan reviewer or reassessment it dispatches,
across rounds, on native or Orca execution. A new explicit command freezes
the current settings for newly prepared workers; pending workers keep theirs.
```

## Command: recover

```text
sf-plan recover: recover interrupted workflow ownership.

Usage: sf-plan recover

Your recover request immediately authorizes inspection and release of the lock.
No additional confirmation or proof that workers stopped is required, including
for records or writing locks. Preserves partial edits, saved reports and budget.

Keeps finished reviewer reports, including a valid late one until its slot's
replacement starts, and replaces unfinished assignments, in one step for every
lock. Changed inputs and interrupted reviews keep and replace nothing and remain
stale or interrupted.
Recovery revokes ownership; it does not stop old agents, prevent their file edits
or end their token costs. Workers nobody can still observe are marked abandoned
and named, with a warning that they may still be running.

Stops after recovery. Resume separately with sf-plan continue or sf-plan run
when eligible. Recovery never accepts a plan, clears findings or authorizes
implementation.
```
