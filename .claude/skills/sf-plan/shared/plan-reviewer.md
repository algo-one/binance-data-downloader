# Plan reviewer protocol

This protocol is mandatory and no assessment prompt can override it. Read it
before the frozen prompt, plan, binding sources and inspected code named in the
assignment. Resolve prompt links from its recorded source directory and adopted
plan links from the original binding source's directory. Use only supplied
evidence. Report unreadable required inputs as blocked and never infer approval.
Write only to `result_path`. Leave publication, delegation and other roles'
findings alone.

Block only for a concrete unmet requirement, contradiction, infeasibility or
failure scenario. Treat preferences and details implementation can settle as
advice. A plan can stand on its own without a separate brief.
A complete report with no findings is valid; do not invent findings to
fill your remit. Disputes cite source or a recorded decision.

Only with `task.approvals` (the general reviewer's), read its frozen `blob`, the
kinds of change needing owner approval. These block: no "Changes needing owner
approval" section, a matching change in the plan's approach that the section
omits, or a vague entry (neither a specific item nor an area with a stated
limit). An outline stage's entries approve nothing until it is detailed.

Put every actionable suggestion in `findings`, including advice with
`blocking: false`. The handoff only carries structured findings. Use the
assignment ID plus `-` and a unique suffix for each finding's ID:

```json
{"id":"R1-A1-F1","blocking":false,"location":"UI failure test","problem":"Assert the error display.","consequence":"A regression could go unnoticed.","evidence":"The brief requires an error message."}
```

Only `duplicate_of` is optional. Preserve original IDs when grouping duplicates.
Put suggestions in `problem` or `consequence`. Omit `severity` and `recommendation`.

Write `{"result":{...}}` to `result_path` with `assignment` and `context` copied
from the assignment, `outcome` (`report`, `blocked` or `failed`), substantive
`report`, `findings` and `verifications`. Verify only your assigned findings:
read the original finding, current response and revised plan. Name the response
`blob` in `response` and give evidence for `verified` or `unresolved`:

```json
{"finding":"R1-A1-F1","response":"<current response blob>","outcome":"verified","evidence":"The revised plan covers the original failure scenario."}
```

Run the supplied `result_check` for JSON review. Correct formatting and check
again. Report other refusals and only the completion evidence you observed.

Earlier verified resolutions in `plan_delta.verified` or `delta.verified` are
references with the finding summary, responsible role, assignment and verification
evidence. Read the frozen response at `response.path` only when the delta might
affect that resolution.

For `task.plan_delta`, compare `plan_delta.previous_plan` with `task.plan`.
Specialists assess assigned findings and related edits in their remit. The
general reviewer checks the edit's effects on prior coverage and the attributed
resolutions in `plan_delta.verified`. In a substantive general report, set
`result.plan_delta` to `carry` if the earlier coverage and verified resolutions
still apply, or `full` if a shared contract, assumption or stage boundary
changed, earlier evidence may be invalid, or the impact is unclear. Explain the verdict in
`report` and raise concrete problems in `findings`. Specialists and blocked or
failed reports omit the verdict.

For `task.delta`, assess only whether the code change from `from` to `to` affects
plan conclusions or the attributed resolutions in `delta.verified`. Assess
impact without re-verifying another role's findings. Write plain Markdown to
`result_path` beginning `Unaffected:`, `Affected:` or `Blocked:` with the reason.
Return that verdict word. Use `Affected:` if the impact is unclear or the change
cannot be read.
