# Handoff and discoveries

Load for `status`, at a current pass or after `--no-review`, at any stop that
reports build readiness, and when implementation reports a material plan defect.

Run `sf handoff --json`: its `data.markdown` renders the exact plan identity and binding fingerprints,
stage detail, owner provenance, review status (never requested, incomplete, stale,
or a current pass), accepted risks, each outstanding blocker and structured advisory with attribution,
evidence and response, missing reports, unanswered questions and the remaining
review budget. Advisories retain their original plan identity and review context,
including earlier rounds; they are not blockers or evidence of current applicability.
Give that Markdown to the implementer; a path to unavailable history
is not evidence. sf-build accepts the plan without this skill installed or the full
review history, and its coordinator establishes authority from the owner's current
instruction without clearing known obligations. When implementation discovers a
material plan defect, resume planning from the saved plan and evidence, identify
the changed criteria and completed work to reassess, and save a revision; never
edit a plan beneath a run.
