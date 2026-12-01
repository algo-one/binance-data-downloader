# sf-build plan-file selection

Load when `run` names a plan file or no saved work exists, before establishing
or resuming work.

`run` accepts one optional Markdown file path after its options.
Resolve a relative path from the pinned
project root; accept absolute paths and quoted paths containing spaces. Read the
file before any mutation. Refuse missing, unreadable, nonregular or empty files,
extra positional paths and unknown options; never ignore a supplied path or use
another plan after a file error.

Inspect saved work before establishing anything. If the supplied canonical path
matches the saved plan, reuse that work, its configuration, review evidence and
progress; check its current plan identity through the existing resume gates. A
different path must not silently replace a saved plan or bypass the checkout's
work binding: explain the conflict and ask which work the owner intends. Changed
plan bytes still follow the changed-plan rules below.

With no saved work, use the supplied file as the external `plan` input to
`establish`, without rewriting it or requiring `sf-plan adopt`. Resolve relative
binding references from the plan's directory and pass canonical absolute source
paths. Establish the outcome, baseline, checks and portable review status under
the rules below; ask only for material missing intent or ambiguous work selection.
The owner's `run` invocation is the build request for this exact plan, subject to
existing review prerequisites. With no path, use the saved current plan; if none
exists, ask the owner to supply a plan file. Other commands keep their existing
arguments and boundaries.
