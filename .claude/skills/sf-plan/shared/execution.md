# Worker execution

Load only for dispatch; help and status never load it.

1. Preflight before opening a round or preparing a new group:
   `sf execution-preview --project ROOT --work ID --check-runtime --input - --json`
   with the skill's `--skill`, reviewer flags and `{"execution":{"capability":C}}`
   in the [capability shape](../reference/cli.md#native-capability-report).
   `problems` or `ready:false` halts it; never shrink a team or change settings.
   Eligible prepared attempts skip it, starting under their frozen backend.
   Omit attempt IDs, receipts and tool arguments from owner replies.
2. `execution-prepare` with `group` (`kind` `review`, `reassess`, `writer` or `dispute`;
   `round` for reviews, `operation` for writers), `capability` and `session`
   freezes attempts and launches nothing. Submit the first returned
   `group.invocation` as `execution.group.invocation` on every later group of
   this explicit owner invocation (any round, stage or operation; either
   backend). A new explicit owner invocation starts fresh; pending groups retain
   their saved identity.
3. Immediately before `execution-start`, post one `launch_header` per
   `group` followed by each selected attempt's `launch_announcement` block
   in a ```text fence in visible session commentary.
   Use `execution.attempts` from preparation or status's `execution` list
   for resume. Include replacements. Start only those attempts with `execution.batch`.
   For each `native-call`, call exactly that `tool` with exactly
   those `arguments` (a pointer; never open assignment files); its outcome is the `receipt` (`attempt`, `purpose`, `tool`,
   `handle`, `status`, `effective` only as reported, `evidence`). SF starts
   external workers itself; never launch them yourself.
4. Batch round completions with `execution-observe` (items carry `receipt`).
   On `execution.failed`, resume from `execution.revision`. Observe until `result-ready`,
   `question`, `blocked` or `settled`. For `wait` via `foreground`/`notification`,
   submit that result or notice as a receipt; via
   `tool`, call the named tool; via `observe`, observe again. Report only
   runtime-reported settings mismatches and launch refusals (`launch_refused`
   or start refusal), one line each. Omit prompt paths, profile hashes,
   slot IDs and environment values.
5. Take a `question` to the owner unless an answered decision covers it; reply
   with `execution-reply`. Publish ready results via the workflow's result step.
   Writer changes, checks and responses come from the writer's result file.
6. When a completed JSON review returns `blocked` with category
   `review-result-format` and next `retire` or `plan-retire`, use that command
   for its assignment with `inspected:true` and the reported diagnostic as
   evidence. Under the active review operation, prepare, start and observe the
   linked replacement in the same round and invocation. Resume an existing
   replacement. Keep peer reports and the rejected file. The CLI
   supplies the replacement’s frozen task, fresh context and format diagnostic.
   Retire rejected assignments before `round-publish`.
   The CLI permits one automatic format replacement per assignment chain.
7. Other `blocked` actions stop with their reason in plain language. Never improvise a retry, a
   substitute worker or a stop inferred from silence. Under a new explicit owner
   operation, another review or reassessment attempt needs `retire` and a linked
   replacement; another writer needs a new `writer` group after inspecting its
   partial work, which the CLI links to the superseded writer assignment.
   Cancel with `execution-stop`, then follow the
   [ownership release rules](ownership.md), including the review dispatch condition.

See `sf help <command>` and [execution rules](../reference/cli.md#execution-commands).
