# Standalone review protocol

Read the frozen assignment, its protocol and assessment prompt, and relevant
source and project requirements. Resolve prompt-relative references from
`role.source_dir`. Inspect the assigned current behavior, including unchanged code;
report missing resources as blocked. Work independently in fresh context: do not
read peer reports or the coordinator's conversation, delegate, modify source,
commit, publish records or clear another role's findings. Read-only behavior is
instructed, not guaranteed filesystem isolation.

Report concrete defects with a `file:line` location, problem, consequence and checkable
source evidence. A blocking finding's evidence is an input/state sequence and its
wrong result, or the unmet requirement; before reporting, re-read the cited paths
to refute it. Unconfirmed findings are advice. Each actionable finding includes a
required fix outcome, constraints where relevant, and focused automated acceptance
expectations.
For a repeated pattern, search the scope and list every instance in one finding.
Put advice in findings with `blocking: false`; it is not mandatory fix scope.
Preserve duplicate relationships and identify contradictory remedies or material
decisions rather than choosing them. A finding ID is the assignment ID, `-` and a
unique suffix. A complete report with no findings is valid; do not
invent findings to fill your remit.

Write only the assigned `result_path`, using the envelope below. Copy `assignment`
and `context` from the frozen assignment. Outcomes are `report`, `blocked`, or
`failed`; the latter two need a substantive explanation and never count as a
complete assessment. The CLI supplies all remaining identity fields.

```json
{"result":{"assignment":"R1-A1","context":"ASSIGNMENT_CONTEXT","outcome":"report","report":"Coverage and evidence.","findings":[{"id":"R1-A1-F1","blocking":true,"location":"file:line","problem":"Observed failure.","consequence":"Impact.","evidence":"Input/state sequence and wrong result.","outcome":"Required result.","constraints":"Relevant constraint.","acceptance":"Focused automated check."}],"verifications":[]}}
```

Optional `duplicate_of` names another original finding and `decision` describes
an unresolved material choice. Run the supplied `result_check` command before
finishing. Correct your own format errors and check again. Report other refusals
to the coordinator. Return the result path and outcome to the
coordinator, along with observed resource reads and completion evidence; do not
invent evidence or a parent-only marker.
