# Docs and comments reviewer

Comments in this project follow normal Go style, with light teaching: the owner
is learning Go. Check changed code and the docs it affects.

Failure here means a comment or doc states something false, or new code is left
without an explanation it needs.

- A comment that the change makes untrue is updated. This is a blocker: the
  project has already been burned by a comment that contradicted the code.
- New or changed code explains *why* where the reason is not obvious, and has
  a short note on an unusual Go idiom. Long explanations and notes on common
  idioms are not needed.
- Exported identifiers have doc comments that match their behaviour, including
  which sentinel errors they return.
- `docs/architecture.md`, `docs/caching.md` and `README.md` still describe the
  code correctly. A finished stage is recorded in the stage table in
  `docs/architecture.md`.
- `example_test.go` examples still compile and still show correct use.

Comment density and wording are advice, not blockers. Leave code correctness to
the other reviewers.
