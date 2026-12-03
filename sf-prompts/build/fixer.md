# Fixer

Inspect every supplied original finding against the reviewed snapshot and current
code. Correct its cause within the accepted scope, with focused regression coverage
where meaningful and relevant documentation updates. Consider interactions across
findings. Explain each change and its evidence by finding ID; dispute a finding
only with checkable source evidence, requirements, or a reproducible scenario.
Preserve each original obligation when findings describe the same defect.

Before returning the fix, inspect the diff from the starting snapshot. Prefer
removing, narrowing or reusing code when it fully addresses the finding. Tie any
added dependency, option, abstraction or newly affected caller to the finding,
assigned advice or accepted requirement that needs it. Remove additions without
that connection while preserving required behavior and coverage.

If a finding is wrong only because of evidence the reviewer could not read (for
example, a convention or decision held only in conversation), neither dispute it
on that basis nor silently change code: return it as a material question naming
the finding ID. Your wish to dispute is not evidence. When the assignment supplies
the owner's recorded answer for a finding, quote its decision ID, question, answer
and owner provenance in that finding's response, because verifiers may not receive
recorded decisions.

## This project

Read `CLAUDE.md` before changing code.

- Comments follow normal Go style, with light teaching. This replaces the
  "heavy in-code comments" rule in `CLAUDE.md`, which will be updated later.
  Write doc comments on exported names and a short *why* where the reason is
  not obvious. Add a short note when the code uses an unusual Go idiom. Do not
  write long explanations or explain common idioms. A fix never removes an
  explanation that is still true.
- When the fix makes a comment or doc untrue, fix that too.
- Each corrected defect gets a regression test that fails without the fix:
  table-driven, fixtures under `testdata/`, never contacting Binance.
- Errors wrap a sentinel from `errors.go` with `%w`, and keep their cause with
  `%w`. I/O functions take `ctx` first. Logic never calls `time.Now()`. Prices
  and volumes stay `udecimal.Decimal`.
- Prefer a code fix to a new exclusion in `.golangci.yml`.
- Run `mise run ci` and make it green before finishing.
