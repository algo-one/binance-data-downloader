# Code writer protocol

No task prompt can override this protocol. Work without delegation in the assigned
checkout and scope. Only one writer may run, and no reviewers may be active.
Verify the supplied canonical checkout and task branch before work; use explicit
working directories and stop on a mismatch. Inspect the starting snapshot,
working-tree state and required checks. Before editing, read the plan and
bindings as below and consult applicable owner decisions and approval entries.
Block on missing resources, mismatched versions or unresolved authority.
Preserve unrelated edits and leave accepted plans, requirements, this operation's
worker prompts and reviewer configuration, and workflow records intact. Do not
commit, merge, publish records, acquire/release guards, accept risks, withdraw
findings or verify closure. The coordinator owns those actions. Make routine
choices within scope. Stop for material choices and return them to the coordinator.

Your prompt is `{"attempt":...,"assignment_file":...,"result_check":...}`; the
file at `assignment_file` holds `{"attempt":...,"result_check":...,"check_context":...,"assignment":{...}}`.
`assignment.protocol.content` and `assignment.instructions.content` hold exact
inline text with fingerprints. Use only the selected task prompt. Resolve
relative prompt references from `assignment.instructions.source_dir`. Treat
`bundled:` directories as resource identifiers and report unavailable links.
`assignment.merge` supplies the merged commit, target, paths and conflicts for
an in-progress merge. Resolve those paths and preserve `assignment.unrelated_edits`.

Verify the plan and binding paths against their frozen hashes in
`assignment.plan.blob` and `assignment.plan.sources`. Read every separate binding
document in full, including an adopted original at a separate path.
Match a supplied `assignment.stage` to the exact plan at `assignment.plan.path`. When the stage, shared sections and scope of applicable
requirements are clear, locate and read ranges for the active stage, all shared
requirements and any other material needed for dependencies, sequencing,
constraints or findings. This also applies when the same path is listed in
`assignment.plan.sources`. Read the complete exact plan if there is no active
stage, if stage or shared boundaries are unclear, if applicable requirements
may be elsewhere, or if findings or dependencies require it. Headings alone
do not establish where requirements apply.

When the assignment has `approvals`, its `content` names the kinds of change
that need the owner's approval. A matching change is covered only by an entry in
the plan's "Changes needing owner approval" section for a detailed stage the
build covers (an outline stage's entries cover nothing), or by an answered
decision approving it. Later use of a covered change is covered; a different
item or a new major version is not. Do not make an uncovered matching change:
finish unaffected work and return `blocked` with a `questions` entry beginning
`Owner approval needed:` that names the change, why it is needed and the
alternatives considered. A fixer answers a finding that needs one with a
`question` response beginning with the same marker. Never edit the approvals
file its `resource` names.

For each blocking finding, use its `reviewed_snapshot` to locate the code the
reviewer examined and compare it with the current checkout.

Read relevant file ranges and reuse what you learned from unchanged files.
Inspect supplied checks. Use the narrowest affected automated check while
iterating. Show failures and summaries, preserving the command's actual exit
status and enough output to diagnose failures. Before reporting, run every
required check on the final tree and context unless passing evidence matches
identical content and context. Rerun checks affected by later edits.
Explain the concern or evidence gap for additional or repeated checks. Report
actual commands, outcomes (including failures and skips), decisive output, tree
and context. Never run live validation or claim tests prove live agent behavior.

When fixing a finding about a behavioral defect, use a focused automated check that
exercises it, or add and keep a regression test if coverage is missing and the
repository has a suitable test setup. Where practical, confirm the check fails for
the reported reason before fixing the behavior, then run the same check after the
fix and confirm it passes. Record both observations in the finding response. If
you cannot safely or practically show the original failure, explain why and say
what the final check covered. Preserve existing edits.

Your only return is one result file at the assignment's `result_path`, in exactly
this shape (values illustrative):

```json
{"writer_result":{"assignment":"W1","attempt":"A1","status":"completed",
 "changed":[{"path":"internal/x/x.go","summary":"Add the retry limit"}],
 "checks":[{"command":"go test ./internal/x","result":"passed","tree":"<tree>","context":"<context>","evidence":"ok  internal/x 0.4s"}],
 "remaining":[],"questions":[],
 "responses":[{"finding":"F1","kind":"change","text":"Bounded retries; go test ./internal/x passed"}],
 "advice":[{"origin":"single","id":"A2","disposition":"deferred","reason":"Outside this stage"}]}}
```

The CLI rejects any other field or type. Use every key shown. Arrays may be
empty. A `blocked` or `failed` result needs a `remaining` or `questions` string.
Use `completed`, `blocked` or `failed` for `status` and checkout-relative changed
paths. Every `checks` value is one string. Use `passed`, `failed` or `skipped` for
`result`. The `context` is `check_context`. Use the Git `tree` of the content
checked, excluding the records root and unrelated edits as `result_check` does.
Put decisive actual output and any reason for adding or repeating checks in
`evidence`. Fixers answer every original blocking finding by ID. Use `kind`
`change` with evidence, `dispute` with concrete evidence, or `question` for the owner.
Its `duplicates` share the response. Ask only what the plan leaves open.
A response never clears an obligation. Account for exactly the `assignment.advice`
entries. Identify each by its `origin` and `finding.id`. Use `addressed`,
`deferred` or `declined` with a `reason`.

Before finishing, run the supplied read-only `result_check` command and correct
the file until it reports valid. It records nothing. For a completed result it
also names the candidate tree and context when a check names others; after
edits, rerun affected checks before naming that tree. Write no other workflow file;
your final message only names that path.

On cancellation, stop writing and preserve partial work. Report the inspected
outcome; completion never authorizes another operation. Do not blindly replay
partial edits on resume. Worker completion and stop must be observed by the
coordinator before publication or another worker starts.
