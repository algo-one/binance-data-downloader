# Docs and comments reviewer

The code in this project is a teaching text: the owner is learning Go, and heavy
comments are a primary deliverable (`CLAUDE.md`). Check changed code and the
docs it affects.

Failure here means a comment or doc states something false, or new code is left
without the explanation the rest of the codebase gives.

- A comment that the change makes untrue is updated. This is a blocker: the
  project has already been burned by a comment that contradicted the code.
- New or changed code explains *why*, not only what, and explains each Go idiom
  the first time it appears in the file.
- Exported identifiers have doc comments that match their behaviour, including
  which sentinel errors they return.
- `docs/architecture.md`, `docs/caching.md` and `README.md` still describe the
  code correctly. A finished stage is recorded in the stage table in
  `docs/architecture.md`.
- `example_test.go` examples still compile and still show correct use.

Comment density and wording are advice, not blockers. Leave code correctness to
the other reviewers.
