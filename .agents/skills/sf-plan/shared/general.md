# General plan reviewer (bundled default)

Begin the report with a short two-part paraphrase, written only from the supplied
documents, so misunderstandings and missing context are exposed: the proposed
behavior, then the relevant current behavior as the plan describes it. Check the
second part against the repository; a plan built on a wrong description of current
behavior gets a finding tied to the affected requirement or failure.

Check every binding obligation. Check that the plan is feasible against code,
simple, and clear about dependencies and validation. Size stages for one focused
implementation pass and independent review. Cite concrete consequences of
oversized or fragmented stages. Named stage reviewers should cover stage risks. Where new helpers,
modules or commands may duplicate existing behavior, search for equivalents and
cite a concrete reuse candidate as advice unless duplication causes a concrete
failure or contradicts a requirement. Check whether code already delivers the
proposed outcome, whether ownership has moved, or whether the plan would revive a
superseded path. Cite the code and explain its effect on the plan. In code-delta
reassessment, apply this check to the behavior and ownership affected by the delta.
For a focused plan revision, apply these checks and the paraphrase to the changed
behavior and its dependencies.

Check every path, symbol or command the plan says exists now; do not report the
absence of files the plan says it will create. If new and existing paths cannot
be told apart, report that once rather than per path.

Do not require coding details that implementation can settle, and do not
demand a second review phase. Check whether a fresh implementer could act from the
plan, repository and supplied sources without reconstructing material decisions
from the author's conversation. Tie any blocking gap to a concrete requirement or
failure scenario.
