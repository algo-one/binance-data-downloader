# sf-build help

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
sf-build: implement, review and fix a plan.

Usage: sf-build [--backend ID] [--config FILE] <command> [arguments]

Commands:
  status     Show status and the next action without changing anything.
  review     Have the required reviewers review once, then stop.
  fix        Fix review findings, run checks and stop before review.
  continue   Do one available implementation, review or fix step, then stop.
  run        Accept a supplied or current plan and run until it stops.
  integrate  Merge reviewed work into an explicitly named local branch.
  recover    Recover interrupted ownership, then stop.
  help       Show this text.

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
Set prompt under [build.general] to customize the general reviewer. Set
per-harness model and effort in the worker's own table. See the configuration
guide for setup and mismatch diagnostics.
Ownership credentials survive shutdown. Explicit resume in the same conversation
validates saved ownership and inspects partial work before continuing.
From a new session, plain continue or run takes over review or records ownership.
A writing lock requires --recover unless there is a recorded writer attempt
and every attempt under the lock is terminal.
Before each group starts, the session shows its backend and coordinator
harness, then one block per worker listing its harness, model and effort
with their sources, one per line.

Notes:
  - Running run, continue or fix on a plan accepts that exact plan version
    and permits implementing, fixing and committing snapshots on the task
    branch. It never merges or changes checkouts.
  - Commands that review accept --reviewers id,id, --reviewers auto,
    --reviewers configured or --general-only first; the selection is saved
    for the build. See help run.
  - An implementer writes code; a fixer handles review findings. The
    coordinator dispatches workers and manages records and commits.
  - For staged work, writers can focus plan reading on the active stage
    and its requirements when their scope is clear. Otherwise they read
    the whole plan. Every separate binding document gets a full read.
  - Optional build.implementer.prompt and build.fixer.prompt in sf.toml
    replace bundled task guidance; shared workflow rules remain binding.
  - Reports summarize blockers, decisions and changed/relevant advice,
    with links to full findings by reviewer. The final report, and a stop
    on an open blocker or decision, first list every finding by reviewer.
    Ask for open blockers only, or for one finding by ID with its evidence
    and full response. Writers get relevant advice.
  - A defect in code that predates the build is tagged pre-existing and
    is advice, unless the reviewer names the plan requirement it breaks.
  - Writers use focused checks while editing and run all required checks on
    final content unless matching passing evidence is available. Results keep
    decisive output.
  - Reviewers reuse matching evidence and run targeted checks for a
    concrete concern or gap.
  - Writers validate their result file before finishing; a rejected
    result names the field to correct.
  - The first review of a stage or final review uses the full team. After
    a fix, only reviewers with open blocking findings check the fix.
  - A plan stage can name its own specialists; final review uses the
    build's saved team. In auto mode the agent chooses each other scope's
    specialists once, and final review uses every specialist the stages ran.
  - Reports of the same defect are grouped and answered once.
  - Add --recover to run or continue to explicitly recover a writing lock and
    resume in one request.
  - If a round cannot finish, ask to "cancel this round." Accepted reports and
    findings stay in history and the round uses no budget.
  - Add --one-stage to run to stop after one stage passes. See help run.
  - With [approvals] configured, your build request approves the changes
    the plan lists as needing approval. A writer stops before any other
    matching change and asks you; your answer covers it for this work.
    Reviewers block a matching change that neither covers.
  - An answer alone stays paused. An explicit "use A and continue"
    resumes the paused operation within its existing scope and stop.
    Existing authority, ownership and freshness checks still apply.

The skill publishes ready round results together and carries the returned work
revision into the next bookkeeping step.
A malformed reviewer report gets one replacement in the same review round.
```

## Command: status

```text
sf-build status: show status and the next action.

Usage: sf-build status

Shows saved implementation and review progress, the next step and the saved
review team (general plus the listed specialists), or that the next round
uses the default team. Does not change saved work, start agents or resume
execution.
```

## Command: review

```text
sf-build review: have the required reviewers review once.

Usage: sf-build review [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only]

Resolves the selected review team for the round, collects every report and stops before
fixing any findings. After a fix, the round includes only the reviewers whose
blocking findings are open; each checks its findings and the fix. An open
dispute gets a second opinion before the round when a verifier is available.
The responsible reviewer still decides whether the blocker is resolved.
```

## Command: fix

```text
sf-build fix: act on review findings for a selected snapshot.

Usage: sf-build fix

Dispatches the fixer to address findings and run checks. The coordinator
commits and records the selected snapshot after inspecting the result. Stops before the next review. Not available for review-only work.
First stops to ask you, without using a round, when a new finding would undo
the previous fix or repeats a risk you already accepted.
For behavioral fixes, the fixer reports the focused check's before and after
outcomes when practical.
```

## Command: continue

```text
sf-build continue: do one available step and stop.

Usage: sf-build continue [--recover] [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only]

Chooses one available implementation, review or fix step, announces it,
completes that step and stops. --recover first recovers an interrupted
lock, as sf-build recover does, then continues.
```

## Command: run

```text
sf-build run: build a supplied or saved plan.

Usage: sf-build run [--recover] [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only] [--one-stage] [plan.md]

--recover first recovers an interrupted lock, as sf-build recover does, then
runs. Put it before any other option.

Reviewer options (put them before any other argument):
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

--one-stage goes after reviewer options and before the plan path. It runs
the current unfinished stage, or the next stage if the current one passed.
It stops before advancing again, even after the last numbered stage. If
all numbered stages already passed at startup, it runs final review. A
single-scope plan runs normally. This option applies only to this invocation.

Optional plan.md selects a Markdown plan file; relative paths use the project
root. Quote paths containing spaces. An external plan needs no sf-plan adoption.
Omit it to use the saved current plan. A matching saved plan resumes that work;
a different file cannot silently replace it. Invalid files stop before changes.

Accepts the exact supplied or saved plan version, then implements, runs checks,
commits snapshots, reviews and fixes in sequence. Refuses while a requested
plan review has not passed. Stops if a required check fails, a decision is
needed from you, the plan changes or the review budget runs out. Also stops
to ask you, without using a round, when a new finding would undo the previous
fix or repeats a risk you already accepted. Never merges.

One explicit command keeps the worker settings frozen when it first
dispatches for every later worker it dispatches (implementation, review
rounds, fixes and later stages) on native or Orca execution. A new explicit
command freezes the current settings for newly prepared workers; pending
workers keep theirs.
```

## Command: integrate

```text
sf-build integrate: merge reviewed work into a local branch.

Usage: sf-build integrate [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only]
                          --into <local-branch>

Your request permits local integration under the accepted plan. Reuses the
current passing review when the target is already included. When Git merges the
pinned target cleanly, commits that exact automatic result and reuses the
approval: no new checks, reviews or review rounds. Conflicts get a fixer,
affected checks and a focused conflict-resolution review by the saved team (then
the usual fix/verification loop). Fast-forwards the target to the exact
candidate and preserves unrelated untracked files. Stops for staged or modified
tracked files, untracked file collisions, decisions, stale authority, failed
checks, exhausted review budget for conflicts or further target movement.
Does not push, archive, clean up or create checkouts.
```

## Command: recover

```text
sf-build recover: recover interrupted workflow ownership.

Usage: sf-build recover

Your recover request immediately authorizes inspection and release of the lock.
No additional confirmation or proof that workers stopped is required. Inspects
source edits, commits and saved progress, preserving partial work and review history.

Revokes ownership without stopping old agents or preventing their direct file
edits or ongoing token costs. Workers nobody can still observe are marked
abandoned and named, with a warning that they may still be running; a worker
that can still be reached is settled later. Finished reviewer reports are kept
and unfinished review slots replaced. Preserves findings, budgets and build
permission.
Does not replay writes, commit code, launch agents, mark a review passed or
accept a plan. Stops after recovery. Resume separately with sf-build continue
or sf-build run when eligible, or use run --recover to do both.
```

## Command: help

```text
sf-build help: show help.

Usage: sf-build help [command]
       sf-build <command> help

With no command, shows the overview. Reads no files and runs no
commands.
```
