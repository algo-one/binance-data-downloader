# Adopting an existing plan

Load only for `adopt`.

Accept an ordinary Markdown plan, including output saved from native Plan mode;
no separate brief, native session or approval metadata is required. Read project
instructions, the plan and its referenced requirements as evidence. Refuse a
missing, unreadable or blank plan before acquiring ownership or creating records;
never substitute another document. Resolve relative source references against the
original plan's directory and use canonical absolute binding paths. An unavailable binding
source is a blocked adoption, not permission to omit it. Do not invent a brief.

Select the name using Plan names in [drafting and plan records](drafting.md#plan-names) and report it with the returned managed path. Inspect existing status and
checkout binding first. Never replace another work, switch a binding, reset review
history or discard obligations merely to adopt a plan. If the same work already
contains the exact plan bytes, bindings and stages, reuse it without republishing;
otherwise stop and explain that revising an existing plan or explicitly selecting
another work is needed. `--no-review` cannot disable an already requested review.

For a new work, follow Establishing records in [drafting and plan records](drafting.md#establishing-records) with the exact original Markdown bytes
as `plan_content` and omit `plan` so the CLI publishes its default managed copy.
Omit `plan_guidance`. The first later writing operation resolves guidance.
Do not rewrite, summarize, normalize formatting, add provenance to the plan, or
write at the original path. Keep the original as a binding source in `sources`,
together with its binding requirement files, so the CLI fingerprints it and
retains the adopted plan version. Include the original absolute path and its
reference base in each frozen reviewer assignment. Explain that later edits to binding inputs require
reconciliation; the managed copy is the plan used for review and revision. Record
the adoption request and original absolute path in the outcome, not as a build
request. Do not import claimed native approvals or review passes. Missing goals,
acceptance criteria, a missing "Changes needing owner approval" section when
approvals are configured, or other material context remain
explicit gaps; record material questions using the existing `decision` operation.
Do not infer stage boundaries from headings: represent only explicit ordered
stages and their detail, and ask about material ambiguity without changing bytes.

By default set `review.status` to `requested`. After successful publication,
switch directly from the record guard with `guard-acquire` for `plan-review` in
the same session (no release) and immediately follow Independent plan review in the [planning workflow](workflow.md#independent-plan-review) with the same
work, sources, stages and required team. Adoption itself authorizes that round;
no extra permission is needed. Stop after that round without automatic revision
or implementation. If a required capability or source is unavailable,
report the blocker without fabricating a pass or falling back to unreviewed;
a saved requested review stays incomplete. Report whether publication succeeded
so a retry cannot lose saved work. A missing requirement in a readable plan may
be reviewed as a finding; an unanswered material decision must not be called ready.

With `--no-review`, set `review.status` to `never-requested`, save the plan and stop
without dispatch. Report it as independently unreviewed, not deferred or pending
review. A later explicit `review` request uses the existing review transition.
The owner may still build an unreviewed plan; the flag grants no build request. For an
identical already-adopted work, an invocation without the flag requests review if
needed and follows the existing review prerequisites and remaining budget.
