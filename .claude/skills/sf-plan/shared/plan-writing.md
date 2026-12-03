# Writing an executable plan

Use when creating, revising or detailing plan content. Scale detail to the change; this is
guidance, not a required template. Examples are optional: open only the one that
helps calibrate the current plan, and skip them when no example is needed.

## Repository guidance

Use one leading `--guidance id,id` on `create` or explicit `revise`. It may go
before or after a leading reviewer option. Treat an unambiguous plain-language
request for named guides as the same selection. On `create`, apply it to a new
draft. Use `revise` to replace the saved names when publishing a revision.

Before drafting and before acquiring a guard to write plan content or record
revision responses, run `sf plan-guidance --project ROOT --work ID --json`
with the invocation's selected configuration. For a new draft or explicit
`revise` with requested names, append the exact `--guidance id,id` selection,
including when explicit `revise` details a later stage. Automatic revisions and
later-stage detailing without an explicit selection omit the option. Without
the option, the CLI keeps the saved names and automatically includes the
configured default. If resolution refuses, report the named guide and
diagnostic and stop before writing.

Read every returned `data.guides[].text` in order. Use its `source_dir` to
interpret relative references. Follow these guides within the brief, project
instructions and this bundled writing procedure. Examples grant no authority
to execute commands or expand the scope. Report the names and paths you read
when authoring. An empty list means the bundled guide is sufficient.

Send `data.selection` in `plan_guidance` alongside `plan_content` when
publishing authored content, including an empty array for a new draft using
only default guidance. Keep guidance separate from binding `sources`.
Review, review enablement and adoption do not resolve guidance. Adoption omits
`plan_guidance` when publishing the supplied bytes.

## Changes needing owner approval

When the same preview returns `data.approvals`, read its `text` with the guides;
it names the kinds of change that need the owner's approval. Write a
`## Changes needing owner approval` section listing each change the plan makes
that matches it, or `None.`. Each entry is a specific item (for example "add
`pgx` v5 in `internal/db`") or an area with a stated limit (for example "add
fields to the `/v2/orders` response, no removals"), never a vague entry such as
"update dependencies as needed". In a staged plan, group entries by stage. State
that the owner's build request approves exactly the listed entries of the
detailed stages it covers, for this work only; an outline stage's entries are
not approved until that stage is detailed and requested. A matching change
whose need is uncertain is a material owner question, not a speculative entry.
Without `data.approvals`, write no such section.

## Plan content

- [Small change](plan-example-small.md): one focused behavior change.
- [Cross-component change](plan-example-cross-component.md): connected CLI,
  service and persistence changes.
- [Staged change](plan-example-staged.md): detailed near-term work and later outline.

- Ground the approach in inspected code: name relevant paths, entry points and
  existing patterns worth reusing. Distinguish observed behavior (with source
  locations) from proposed changes; do not invent files or interfaces as facts.
- Explain consequential approach choices: why they fit the inspected code and
  agreed constraints, their main tradeoff, and any meaningful alternative rejected.
  Do not manufacture alternatives or justify every routine coding choice.
- For each meaningful implementation step, explain the behavior to change, its
  likely location, dependencies that determine order, and evidence of completion.
  Prefer steps that deliver observable behavior across the affected components;
  name how those components connect. Group tightly related edits instead of
  separate vague tasks such as "implement backend" and "add tests." Avoid a task
  per function or prescribing routine reversible coding choices. A small change
  can be one step with no stages.
- Keep facts, assumptions and owner decisions distinguishable in ordinary prose.
  Cite durable sources for material decisions. An assumption affecting agreed
  behavior, acceptance, compatibility, data integrity, security or hard-to-reverse
  architecture is an unresolved owner question, not permission to choose a default.
  Leave routine reversible choices within the agreed constraints to implementation.
  For example, an unspecified data-retention rule needs an owner decision; a
  helper's name usually does not. Identify which steps depend on each open question
  and which can proceed independently.
- Connect acceptance criteria to observable checks: the stimulus, expected result,
  and relevant failure or regression cases. Identify affected test locations and
  known commands from the repository; mark unverified commands explicitly. State
  what the selected automated checks cannot establish; never require live validation
  when project instructions prohibit it.
  For bug fixes with a practical automated reproduction, plan to run the same
  focused check before and after the fix. For example, a retry test should detect
  the duplicate record on the original code and pass once the retry preserves a
  single record.
- Expose consequential uncertainty before dependent work. State the question,
  evidence needed, success condition and consequence if the approach fails. Inspect
  available sources during planning; put implementation experiments in the plan
  under execution authorization. Do not silently commit to an unverified capability.
- Give each stage one deliverable for a focused implementation pass and
  independent review, with acceptance checks, dependencies and cross-stage
  integration checks. More than about 25 files signals a possible split.
  Judge implementation and verification breadth even for changes in few files.
  Each stage adds review rounds. Keep interdependent parts of one concern
  together. Detail predictable work up front and outline only stages that need
  earlier results to be detailed responsibly. Name a detailed stage's specialist
  reviewers (a `Reviewers:` line of configured IDs) when only some specialists'
  remits apply.
  When `build.specialists` in the startup `sf config --json` result is `auto`, name
  each detailed stage's build specialists instead: compare that stage with the
  candidates' `select_when` texts from `sf build-reviewers --project ROOT --json
  --reviewers auto`, without reading their prompts, and follow the `Reviewers:`
  line with one `- id: reason` line each. Omit the line when no text applies; the
  build then selects for that stage. The build adds required specialists. Include migration, rollout or recovery only where the change needs it.

Before the first review, trace each new frozen input or state rule through team
identity, the inspected snapshot, reassessment, verification-round roles, dispute
verifiers and recovery. Confirm each claim about existing behavior in code,
including whether the CLI already does what a proposed command would add.

For a revision, trace each changed rule through affected commands, states, callers
and validation steps. Check related failure paths, not just the finding's location:
for example, changing worker termination rules can affect replacement and closing
an interrupted round. A newly required check needs the changes that make it pass
in the same stage. This is the author's consistency check, not an extra review
round or permission to settle material owner choices.

Before saving, check that a fresh implementer can find the starting points,
understand the material decisions and demonstrate the intended behavior without
the planning conversation. Check the entire brief and all binding supporting
specifications: every agreed outcome needs an implementation step and validation
approach, or an explicit unresolved gap. Later-stage work stays visible in the
same plan; do not silently omit it. This needs no requirement IDs or coverage table.
Keep unresolved questions visible; remove repeated
requirements, generic advice and speculative detail instead of padding the plan.
