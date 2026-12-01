# Planning inputs and build readiness

## Before first review

Use read-only Git status to identify modified, staged or untracked binding
inputs inside the project that would make the build checkout dirty. Use the
same path exclusions as in [build handoff](#build-handoff).
Name the files and ask whether to commit only those files first or review
as-is. A later commit of only these files, unchanged, keeps the review
current. During `create`, include this choice with material planning
questions when possible.

Honor an explicit choice already supplied for the inputs. If authorized to
commit, inspect the exact changes and keep unrelated edits and staging out of
the commit. Reread the inputs and use the resulting HEAD when establishing new
work. The owner can still review over uncommitted inputs. Apply this check
before opening the first round when review was deferred or saved work has no
review rounds. Keep any existing plan identity and review records.

## Build handoff

Before suggesting a build invocation, including in `status`, check for staged,
modified and untracked paths in the project. Exclude ignored paths and untracked
paths in the resolved records root, as the build does. If the checkout is dirty,
name the blocking paths alongside the plan-review result. Explain that
committing only the unchanged plan and binding files keeps the pass current,
while committing other files can require reassessment before build.
