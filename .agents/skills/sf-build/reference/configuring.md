# Configuring sf roles: agent setup guide

## Task-specific configuration

Keep one complete TOML file per task setup, for example `sf.toml` and
`sf-configs/frontend.toml`. Copy only the settings each setup needs; omitted
settings use bundled defaults. Files never inherit or merge. Prompt paths stay
relative to the project root. Keep the same records location across these files.
Worker harness, model and effort come from the file's [execution settings](#execution-settings);
permissions remain owned by the harness.

Tell the agent “Use `sf-configs/frontend.toml` for this task,” or invoke:

```text
$sf-plan --config sf-configs/frontend.toml create docs/brief.md
$sf-build --config sf-configs/frontend.toml run
$sf-review --config sf-configs/security.toml Review authentication
```

The option goes before the command or scope and before reviewer options. New work
without it uses optional `sf.toml`, then built-in defaults if absent. Saved work
reuses its selection on resume and plan-to-build handoff; do not change files on
an existing task. For an external handoff, transfer referenced configuration and
prompt files and carry the handoff's selection to the destination project.

Every non-help invocation reports the loaded absolute path after TOML validation,
including status and resume. With no default file it explicitly reports built-in
defaults and the absent path. A failed load stops and names the error. To switch
backend for one command, see [`--backend`](#switch-backend-for-one-command). Inspect
without starting agents using `sf config --project . --config sf-configs/frontend.toml`; add `--work ID` for saved selection. Use the same flags
with writer/reviewer previews. Exact rules: [configuration](cli.md#project-configuration).

Steps for a coding agent asked to set up or change Next Software Factory review
teams and build writers in a project. Exact rules live in [CLI documentation](cli.md#project-configuration);
this guide links there rather than repeating them.

## Preparing inputs for plan review

Commit the brief and other in-project binding files before the first review
when they are ready to keep in Git. If those files would make the build
checkout dirty, `$sf-plan` asks whether to commit them first or review as-is.
Committing an unchanged binding file or the plan file after review keeps the
review current, as long as that commit changes no other file. Committing an
edited binding file changes the plan and needs a new review. See
[plan review snapshots and reassessment](cli.md#plan-review-stages-and-handoff).

For a staged plan, give each stage a deliverable that fits a focused
implementation pass and independent review. Detail it up front when the
requirements are known. Put shared requirements where writers can find them
and point from each stage to the earlier deliverables and constraints it depends
on. Keep the plan's Markdown layout flexible. See [stage rules and later
detailing](cli.md#plan-review-stages-and-handoff) and [writer plan
reading](cli.md#writer-plan-reading).

## Owner approval criteria

Add an approvals prompt to the selected configuration when the project has
changes that need the owner's explicit approval.

```toml
[approvals]
prompt = "sf-prompts/approvals.md"
```

For example, the Markdown file can list these categories.

```markdown
# Changes requiring owner approval

- Add a direct dependency or upgrade it to a new major version.
- Change a public API or a published configuration key.
- Remove a supported data format.
```

With the file configured, `sf-plan` adds a "Changes needing owner approval"
section to each plan it writes, and the owner's build request approves exactly
the entries listed for its detailed stages. A build writer stops before any other
matching change and asks with `Owner approval needed:`; the coordinator always
takes that to the owner and records the answer. The general plan and build
reviewers block uncovered matching changes. If you edit the file during a build,
tell the coordinator so it records the edit as your decision. See the
planning (`skills/planning/shared/examples.md` in the source repository)
and [build](../shared/examples.md#stop-for-an-unlisted-change-needing-approval)
examples.

Omit the table to disable the feature. For path rules and when each step reads
the file, see [owner approval criteria in the CLI reference](cli.md#owner-approval-criteria).

## Building a plan file

Use `$sf-build run docs/plans/feature.md` for an external Markdown plan, or omit
the path for saved work. Combine configuration and reviewer selection as follows:

```text
$sf-build --config sf-configs/frontend.toml run --general-only --one-stage "docs/plans/feature plan.md"
```

Use `--one-stage` to stop after one numbered stage passes. The file needs no
prior `sf-plan` adoption. Existing work retains its configuration
and review history. Exact path, selection and review rules:
[build plan-file input](cli.md#build-skill-plan-file-input).

During a build, the writer uses focused automated checks while editing and runs
all required checks on final content unless matching passing evidence is
available. Reviewers independently assess coverage and reuse matching evidence.
See [worker check rules](cli.md#worker-checks-and-result-validation).

## This repository's plan team

This repository's `sf.toml` selects the bundled general reviewer and the
`workflow` specialist by default. The prompts in `sf-reviewers/plan/` also define
two opt-in specialists: `state-integrity` for records, publication and ownership
changes, and `skill-portability` for skills, harness packaging and installation.
This configures plan review only.

For a new plan needing both opt-in specialists, include `workflow` explicitly
because `--reviewers` replaces the default specialist selection:

```text
$sf-plan --reviewers workflow,state-integrity,skill-portability create docs/brief.md
```

Existing plans retain their saved selections; configuring these defaults does
not authorize changing an existing plan's team. See [changing an existing team](#changing-an-existing-team).

## This repository's build team

Build review independently uses the bundled general reviewer and a default
`workflow` specialist. The prompts in `sf-reviewers/build/` assess implemented
behavior. `state-integrity` is opt-in for persistence, concurrency, ownership and
path boundaries; `skill-portability` is opt-in for skills, harness packages and
installation. Implementer and fixer guidance remains bundled.

For a new build needing both opt-in specialists, include `workflow` explicitly:

```text
$sf-build --reviewers workflow,state-integrity,skill-portability run
```

The selection replaces default specialists. Existing builds retain their saved
teams and require explicit agreement to change them; see
[changing an existing team](#changing-an-existing-team).

## 1. Use the guide that matches the installed executable

Run `sf version --project .`. If `Project skills` is `current`, read this file from
the installed skill instead of a copy fetched from the web:
`.claude/skills/sf-build/reference/configuring.md` (Claude Code) or
`.agents/skills/sf-build/reference/configuring.md` (Codex); `sf-plan` and
`sf-review` carry the same copy. Without `sf` or installed skills, ask the owner to
install them (`sf init`) before configuring anything.

## 2. Know the model

- Each workflow has its own team: `plan` (plan review), `build` (code review) and
  `review` (standalone subsystem review). Configuring one never changes another.
- One general reviewer always runs. Set `prompt` under `[plan.general]`,
  `[build.general]` or `[review.general]` to replace that scope's bundled prompt.
- Each `[<workflow>.reviewers.<id>]` table in the selected configuration adds one specialist with a
  `prompt` file. The default team is general plus every specialist without
  `opt_in = true`; an opt-in specialist runs only when named with `--reviewers`.
  [Automatic specialist selection](#automatic-specialist-selection) instead lets
  the agent choose specialists per review.
- IDs start with a letter or digit and use letters, digits, `_` and `-`;
  `general` is reserved. Unknown keys refuse; there is no `focus` or `remit` key.
- Prompt paths are project-relative, inside the project and outside the records
  root. `sf-reviewers/<workflow>/<id>.md` is the convention, not a requirement.

## 3. Inspect the repository and propose a team

Read the layout, languages, tests, CI and any `AGENTS.md` or `CLAUDE.md`. Look for
risk areas a general reviewer covers thinly: migrations and persistent data,
authentication and secrets, public APIs and wire formats, concurrency,
performance-critical paths, accessibility. Propose a small team; each specialist
costs one more reviewer per round.

Choose the default team for risks most changes touch, and `opt_in` for narrow or
expensive checks. Present the proposal as a table (workflow, ID, default or opt-in,
remit, paths) and wait for the owner's approval before writing files.

## 4. Write the prompts

A prompt defines only what the specialist assesses. The executable always adds
the fixed reviewer protocol (evidence, independence, allowed writes, result shape,
verification); do not restate or try to change it. Keep prompts short (about 5 to
15 lines), name real paths and conventions, and say what to leave to the general
reviewer. Relative links resolve from the prompt's own directory.

Prompts that tend to give fewer, more useful findings:

- Say what failure looks like in that area (for docs, "it states something
  false"; for configuration, "it routes to the wrong place").
- Name paths to skip, and say which issues are advice rather than blockers.
- When reviews keep raising the same issue, move the rule into a lint check or
  the project's agent instructions instead of letting each review rediscover it.

The bundled reviewer protocol includes a read-only result check before
reporting completion. The CLI supplies the check command to JSON reviewers.
A completed malformed report gets one linked replacement within the review
round. See [execution commands](cli.md#execution-commands) for the exact rules.

Example `sf-reviewers/build/data-integrity.md`:

```markdown
# Data-integrity reviewer

Check every change that touches `migrations/` or `internal/ledger/`:
- Migrations are reversible, or marked irreversible with a stated reason.
- Balance updates and their ledger entry commit in one transaction.
- Money never uses floating-point types; amounts use `ledger.Amount`.
- New queries on `transactions` use an index defined in migrations.
Leave style, naming and general test quality to the general reviewer.
```

A plan-review specialist assesses the plan, not code. Example
`sf-reviewers/plan/data-integrity.md`:

```markdown
# Data-integrity plan reviewer

Check that a plan touching persistent data states the migration order, the
rollback or forward-fix path, how existing rows are backfilled and which checks
prove no data loss. Flag plans that change schema and code in one unreleasable step.
```

## 5. Edit the selected configuration

`sf init` creates a `sf.toml` with a commented example of every supported option; edit it, or create a complete task-specific file.
Use the selected file for the remaining steps and pass it to previews with `--config FILE`. Add or
uncomment whole tables:

```toml
[plan.reviewers.data-integrity]
prompt = "sf-reviewers/plan/data-integrity.md"

[build.reviewers.data-integrity]
prompt = "sf-reviewers/build/data-integrity.md"
[build.reviewers.api-compat]
prompt = "sf-reviewers/build/api-compat.md"
opt_in = true

[review.reviewers.security]
prompt = "sf-reviewers/review/security.md"
```

To remove a specialist, delete or comment out its whole table; commenting out only
`prompt` leaves an invalid entry.

## 6. Verify with the read-only previews

```sh
sf config --project .
sf plan-reviewers --project .
sf build-reviewers --project .
sf build-reviewers --project . --reviewers api-compat
sf review-reviewers --project .
sf build-reviewers --project . --reviewers auto
```

The reviewer previews need a Git repository. They write nothing and start no agent. A parse error, unknown key, reserved or
duplicate ID, or missing, blank or escaping prompt refuses and names the reviewer
and path. Fix and rerun until each preview lists the intended team. Preview opt-in
specialists with `--reviewers`, since only selected prompts are read.

## 7. Report and stop

Report the configured team per workflow, the preview results and the files to
commit (`sf.toml`, `sf-reviewers/`). Do not commit unless asked. Show how to use it:
`$sf-build review`, `$sf-build review --reviewers api-compat,security`,
`$sf-plan review --general-only`, `$sf-build run --reviewers auto` or
`$sf-review --reviewers security <scope>`.
Selection flags come before other arguments.

## Automatic specialist selection

Auto mode lets the agent coordinating a review choose specialists from the
configured team according to the work, instead of running the default team.
Enable it per workflow beside `review_rounds`, and describe when each specialist
applies:

```toml
[build]
review_rounds = 3
specialists = "auto"          # default "configured"; also under [plan] and [review]
max_auto_specialists = 2      # optional cap on chosen specialists

[build.reviewers.workflow]
prompt = "sf-reviewers/build/workflow.md"
required = true               # always on an auto-mode team

[build.reviewers.data-integrity]
prompt = "sf-reviewers/build/data-integrity.md"
select_when = "migrations, persistent data or ledger changes"
```

- The team is general, every `required = true` specialist, any named with
  `--reviewers auto,id`, and the candidates the agent chooses, each with a
  one-line reason it announces before dispatch. Choosing none is valid.
- Every other specialist, opt-in or not, is a candidate and needs a short,
  concrete `select_when` text naming the paths or kinds of change it covers.
  The agent judges only these texts, never the prompts. `required` with `opt_in`
  refuses.
- Plan review chooses once per plan, standalone review once per review and a
  build once per scope; verification rounds keep the team. `sf-plan` also names
  each detailed stage's build specialists with reasons when `[build]` is in auto
  mode.
- `--reviewers auto` enables it for one invocation and `--reviewers configured`
  disables it; `--general-only` and `--reviewers id,id` bypass it. Work already
  under review keeps its mode when the file changes.

Preview candidates with `sf build-reviewers --project . --reviewers auto` (or the
`plan` and `review` previews); it fails naming any candidate without
`select_when`. Exact rules:
[automatic specialist selection](cli.md#automatic-specialist-selection).

## Changing an existing team

Plans and builds save their reviewer selection and later rounds reuse it. Changing
prompts or tables while a review is under way makes an open round stale, and the
next round with a different team needs the owner's team-change agreement; see
[plan review](cli.md#plan-review-stages-and-handoff). Tell the owner which saved
plans or builds a change affects; never switch an active team yourself.

For a completed plan-review round, responses to its findings can be recorded with
the new configuration present; do not temporarily restore the old files. The next
changed team still requires owner agreement. Before the next round, reconcile any
code changes and refresh responses against the current inspected snapshot. An
incomplete round retains its frozen-team restrictions. Exact prerequisites are in
[plan review](cli.md#plan-review-stages-and-handoff).

When only inspected code changed after a complete plan review with no unresolved
blockers, use `$sf-plan continue` for a delta assessment by the general reviewer.
Fixed and independently verified blockers are eligible; the assessment checks
whether the delta invalidates their verification evidence as well as the plan.
An unaffected result spends no review round. Plan revisions, affected conclusions
or changed reviewer instructions still require a full-team round. The configured
team supplies initial coverage and remains saved for follow-ups. When a
Markdown-only revision qualifies for focused review, the general reviewer
examines the revision and the CLI dispatches responsible specialists for open
blockers. See the exact
[reassessment rules](cli.md#plan-review-stages-and-handoff).

After an adoption review, use `$sf-plan continue` for one revision or review step,
or `$sf-plan run` to repeat until a pass or stopping condition. The final handoff
links the managed plan's absolute path and gives the working folder and build
invocation. `$sf-build run` in that folder uses the saved current plan without a
path argument and reuses its configuration selection. A new worktree does not
inherit these local records.

## Finding lists in reports

`sf-build` stop and final reports summarize blockers, decisions and
changed/relevant advice, with links to full history; the final report and any
stop on an unresolved blocker or unanswered decision first show every finding
grouped by reviewer. `sf-plan` review and revision stops summarize the outcome,
outstanding blockers, missing reviews and owner decisions. The `sf-review`
result shows every finding grouped by scope and reviewer. To inspect the
complete list, run `sf findings --project ROOT --work ID`; add `--open` for only
the open blocking findings and missing reports, or `--finding ID` (repeatable)
for one current finding with its evidence and full response; use
`--finding SCOPE/ID` (for example `stage-01/R1-A1-F1`) for a finding of an
earlier stage or plan review, because finding IDs restart in every scope. See
[the findings reference](cli.md#plan-review-stages-and-handoff) for the statuses
and JSON fields.
The list grants no pass; reviewer IDs and kinds come from the configured team.

To see which reviewers earn their cost, run `sf reviewer-stats --project ROOT`.
It counts, for every role and prompt version across all saved work, how its
blocking findings ended: fixed, disputed, withdrawn, accepted as a risk or still
open. A role whose blockers are mostly disputed or withdrawn needs a sharper prompt
or `opt_in = true`; one whose findings are mostly duplicates may be redundant.
Responses saved before response kinds existed count as `unknown_kind`, and small
counts are not conclusive. See [reviewer statistics](cli.md#plan-review-stages-and-handoff).

## Plan-writing guidance

Add project-relative Markdown paths to the selected configuration file:

```toml
[plan.guidance]
default = "sf-prompts/plan/default.md"
frontend = "sf-prompts/plan/frontend.md"
backend = "sf-prompts/plan/backend.md"
```

Write repository-wide planning conventions in the default guide and keep
component-specific conventions in named guides. The planner reads these files
alongside its bundled writing guide when drafting, revising or detailing a plan.
Use `$sf-plan create --guidance frontend,backend docs/features/account-settings.md`
to load the default followed by both named guides. The plan remembers the names
for later writing. An explicit `$sf-plan revise --guidance backend` uses `backend`
for that revision, including when detailing a later stage, and replaces the saved
names when the revision is published.

Preview with `sf plan-guidance --project ROOT --guidance frontend,backend --json`.
For saved work, pass `--work ID` to reuse its configuration and omit `--guidance`
to see its saved selection. Files resolve from the project root, including when
you select a task-specific `--config`. See the [CLI rules](cli.md#plan-writing-guidance).

## Implementation and fixer prompts

`sf-build` always uses dedicated implementer and fixer agents. The coordinator
manages records, commits and progression. Both roles have bundled defaults;
configure only the task guidance that needs repository-specific behavior. Exact
rules: [build writers](cli.md#build-writers).

Inspect the repository's architecture, test commands and generated-file rules.
When asked to configure writers, write short prompts about those real conventions;
avoid copying shared workflow rules into them. For example, the implementer prompt
can require existing service boundaries and the fixer prompt can require relevant
regression coverage and evidence for disputes. The owner's request to configure
these roles authorizes the corresponding prompt/config edits.

Add whole optional tables to the selected configuration (`sf.toml` by default):

```toml
[build.implementer]
prompt = "sf-prompts/build/implementer.md"

[build.fixer]
prompt = "sf-prompts/build/fixer.md"
```

Each prompt replaces the role's bundled task guidance, never its mandatory
protocol. That protocol defines the writer result file, and writers validate it
with `sf writer-result-check` before finishing, so prompts need not describe it.
Omit `prompt` to use the bundled guidance, including in a table that sets only
[execution settings](#execution-settings).
There are no enable/disable or reviewer-selection settings for these fixed roles in
`sf.toml`; their harness, model and effort targets are
[execution settings](#execution-settings).

Run `sf config --project .` and `sf build-writers --project .`; these previews start
no agents and create no records. To check only one operation, use
`sf build-writers --project . --operation implement` or `--operation fix`.
Fix prompt errors before dispatch; unavailable configured prompts never fall back.
Report the selected origins/paths and files changed (`sf.toml`, `sf-prompts/`).
Invocation remains `$sf-build run`, `continue` or `fix`; no extra writer flag is
needed. Do not change prompts during an active writer operation. Explicit resume
uses newly resolved guidance with inspected partial work and preserved authority,
findings and budgets; changing a prompt never authorizes a changed plan or scope.

## Execution settings

For a new project use `sf init --execution orca`, or omit the option for native. The `--harness` installation choice is independent. Existing `sf.toml` files are never rewritten; change `execution.backend` yourself before selecting a different backend. `--execution` refuses an `sf.toml` that is not a regular file. Init does not choose or alter a task-specific configuration.

Use `[execution.defaults]` for a shared harness preference and
`[execution.models.<harness>]` for shared model and effort. A role table
(`[execution.roles.<role>]`) can override these settings. For an individual
worker, set preferences in the same table that configures its prompt.

```toml
[execution.roles.specialist-reviewer]
codex = { effort = "high" }
claude-code = { effort = "high" }

[build.reviewers.security]
prompt = "sf-reviewers/build/security.md"
harness = "codex"
codex = { effort = "xhigh" }
```

Native runs every worker on the coordinator's harness. Orca can use each worker's
preferred harness. For both backends, the model and effort come from the entries
for the harness the worker will run on. See the [exact execution
rules](cli.md#execution-settings).

Run `sf execution-preview --project .` to inspect resolved values and sources.
Add `--skill build` and reviewer flags to check one team. The offline preview
reads no prompts, makes no runtime connection and creates no records. The
coordinator posts one header per launch group (scope and operation, then
backend and coordinator lines) and one block per worker with the harness, model
and effort on separate lines, each with its source from the frozen group profile. A
preflight problem with a required worker stops the group before launch.

Worker launches carry assignment labels such as `Plan review · security · R1`
or `Build · Implementer · Stage 2`. Native Codex shows the label in its task
name with underscores and an attempt suffix. Native Claude Code receives the
label as its agent description, and Orca receives it for dispatched worker rows.

For a native capability check, use `sf execution-preview --project . --check-runtime --input -`
with `{"execution":{"capability":{...}}}` on stdin. Send only the capability
field. The capability object can be up to 16 KiB and the complete input up to
17 KiB, including whitespace. See the
[native capability report](cli.md#native-capability-report) for the full example.

On a backend that declares `effort_requires_model`, set a model under
`[execution.models.<harness>]` for each harness you use. Workers can then
override only effort. Orca is the current example. Use a Claude Code model alias
like `opus` if the same file will also be used under native.

```toml
[execution]
backend = "orca"

[execution.defaults]
harness = "codex"

[execution.models.codex]
model = "gpt-6.1-sol"
effort = "high"

[execution.models.claude-code]
model = "opus"
effort = "high"
```

Orca CLI/runtime 1.4.258 and a caller in the current local checkout are required.
Preparation and the explicit runtime preview check cannot detect an unavailable
Orca harness. If Orca refuses the launch, the attempt becomes `unknown` and the
coordinator stops. Use the skill's recover command. Recovery can settle it when
Orca reports no request or request-not-found. For other refusal shapes, resolve
the attempt in Orca and observe its outcome. Once settled, rerun with
[`--backend native`](#switch-backend-for-one-command), or change the
configuration file (for example the worker's `harness` or `execution.backend`)
and rerun. See the [transport and uncertainty
rules](cli.md#local-orca-transport).

To take over a standalone review guard from a new session and continue, use
`$sf-review resume <work>`. To inspect and release ownership before continuing
in a separate invocation, use `$sf-review recover <work>`. One `sf recover`
call abandons unobservable attempts, keeps finished reviewer reports, replaces
unfinished slots, releases ownership and stops. See [skill recovery commands](cli.md#skill-recovery-commands).

Preparing part of a team freezes the entire selected team's execution values and,
for builds, both writer roles; later subsets and replacements of the same
invocation reuse that profile. The profile is frozen per group, not per round, so
a round can finish under another harness; status text, `sf status --full --json`,
handoff, `sf findings` and the review export list each round's profiles and mark
a mixed round. JSON `status` and `gate` print a compact view by default; add
`--full` for history and full frozen assignments
([status and gate](cli.md#status-and-gate)).
Only the workers being prepared receive runtime preflight. Recovery releases its
own takeover guard; acquire a new guard before preparing workers. A guard that
prepared nothing releases with `no_dispatch`. Follow the shared
[ownership release rules](../shared/ownership.md) for attestation-free
release after settlement. An open review round also needs every unfinished
assignment dispatched unless the round was cancelled. See the
[execution command rules](cli.md#execution-commands).

A dispatching skill retains the first prepare response’s `group.invocation` for
all groups in the same explicit owner invocation, on either backend. For example,
one build `run` carries it through implementation, review and fix. A newly
explicit invocation gets a new identity for new groups; pending groups retain
their saved profile. See [execution commands](cli.md#execution-commands).

### Switch backend for one command

Put `--backend ID` before a skill command, alone or with `--config FILE` in
either order, to replace `execution.backend` for that command without editing the
file:

```text
$sf-build --backend native continue
$sf-plan --backend orca --config sf-configs/frontend.toml create docs/brief.md
$sf-review --backend native Review authentication
```

It works on any explicit command, including `continue` and `run` on saved work,
and applies only to the launch groups that command prepares. It is never saved:
status, handoff and later commands without it use `execution.backend`, and a
handoff never carries it. Groups prepared earlier keep their frozen backend.
Within one command, the groups share one frozen profile, and an answer-and-resume
keeps the option. Preview the result with
`sf execution-preview --project . --backend native`; `sf config` takes it too.
An unregistered ID refuses with the registered list. See the [exact
rules](cli.md#per-command-backend).

## Local CLI diagnostics

To collect CLI usage and failure patterns while agents work, add this to the
selected configuration file (project `sf.toml` by default):

```toml
[diagnostics]
enabled = true
path = ".sf-diagnostics/events.jsonl"
```

Add `/.sf-diagnostics/` to the project's Git ignore rules before enabling it.
Relative paths use the project root. A task-specific configuration must contain
its own diagnostics settings; files do not merge. Nothing is recorded by default.
`sf init` includes a commented example in newly created configuration files.

For one log across projects, or to capture failures before configuration loads,
set `SF_DIAGNOSTICS` to an absolute writable file path in the environment inherited
by `sf`. Set it to `off` to disable a project's logging locally. A sandbox may
require a destination inside its writable workspace. Logs record successes and
failures with safe error templates, excluding input documents and argument values.
They are local and best-effort, rotate at 5 MiB with one previous file, and never
change normal command output or exit codes when recording fails. Read the
[exact diagnostics rules and monitoring examples](cli.md#local-cli-diagnostics)
for precedence, coverage, retained metadata and concurrency limits.

## Resuming after shutdown

Coordinator credentials are saved automatically under your selected `records`
location (`.sf` by default). No new configuration key is needed. Reopen the same
conversation and explicitly resume the skill; it validates saved ownership and
inspects partial work and workers. In another session, use `sf-plan continue` or
`run`, `sf-build continue` or `run`, or `sf-review resume <work>`. These
commands take over an active review or records lock and continue eligible work.
A writing lock requires explicit recovery unless it has a recorded writer attempt
and all its attempts are terminal. Use the skill's `recover` to inspect and stop,
or use `sf-build run --recover` or `continue --recover` to recover and resume
in one request. A missing credential in the same session also needs explicit
recovery. Valid reviewer reports can be kept through recovery. If a round
cannot finish after recovery, ask the skill to “cancel this round.”

The harness must supply a stable conversation
identity (`$CLAUDE_CODE_SESSION_ID` or `$CODEX_THREAD_ID`); the skills derive the
coordinator session from it, and no command prints or accepts a private token.
Credentials never substitute for worker-stop evidence. Exact storage,
privacy and resumption rules: [durable coordinator credentials](cli.md#durable-coordinator-credentials).

## Build continuation, advice and check reuse

For a paused build, "use option A and continue" records the answer and resumes
the paused operation after ordinary ownership/freshness checks. A bare answer
leaves it paused. The original command boundary and stage stop remain; this
requires existing build authority and never grants integration, recovery or a
changed-plan build request.

No new configuration keys are needed. The coordinator selects relevant advice
for each writer and records why; earlier reports and dispositions remain saved.
Normal reports summarize blockers, decisions and changed/relevant advice with
links to full history. Reviewers independently inspect code and matching test
evidence; repeated checks need a concrete concern or gap. Changed content/context
still needs current evidence. See the [build examples](../shared/examples.md#resume-after-answering-a-question)
and [exact assignment and evidence rules](cli.md#execution-commands).

## Review rounds, duplicates and stage teams

No configuration key changes. A scope's first round, and final review's first
round, use the full selected team. After a fix, the CLI opens a verification
round with only the reviewers whose blocking findings are open; each verifies
them and checks the fix delta, and a change with no open blocker gets the general
reviewer alone. A team change opens a full round again, in which blockers
verified earlier are re-verified on the current code without new fixer
responses. The coordinator groups
same-defect blockers under one primary, which needs one fixer response and one
reporter's verification. When the fixer disputes an open primary, the next
build review asks a bundled verifier for a second opinion on the original
snapshot. The verifier uses the selected backend and shared execution defaults,
with no reviewer entry to configure. Its opinion goes to the responsible reviewer,
who assesses the response and current code and decides whether the finding is
resolved. This applies when a review is reached through `review`, `continue`,
`run` or `integrate`. A standalone `fix` ends before this step.
A plan stage may list its specialists
(`Reviewers: state-integrity` in the plan, `reviewers` in its stage record); that
stage uses general plus those, and final review uses the saved selection. A build
reviewer marks a defect in code that predates the build as pre-existing; it is
advice, listed for follow-up, unless the reviewer names the plan requirement that
depends on it.

When the owner asks to cancel an incomplete review round with settled attempts,
record the choice with `sf cancel-round` or `sf plan-cancel-round`. The next
round can use a different team through the workflow's existing team selection
rules. For plan review, first record current responses to outstanding blockers
and keep their responsible roles or record owner-agreed replacements. To change
a standalone team after cancellation, use `review-restart` with the new
selection. Supply inspected evidence and let the CLI check recorded attempt
states. See [rounds and findings](cli.md#concrete-operations) and
[standalone review](cli.md#standalone-review).

## Local integration

No configuration key changes. `sf-build integrate --into <branch>` pins the
inspected target and inspects Git's automatic merge before changing the feature
branch. An included target or a clean automatic merge reuses the reviewed pass:
no fixer, reviewer, new check or review round, even after a pass on the last
allowed round. Conflicts dispatch the fixer, need current checks and a focused
conflict-resolution round by the saved build team, and consume the remaining
review budget. A checked-out target can contain unrelated untracked files.
Staged changes, modified tracked files and collisions with local files block
publication. See [local integration bookkeeping](cli.md#local-integration-bookkeeping).
