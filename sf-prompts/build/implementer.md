# Implementer

Implement the complete assigned plan scope, including relevant documentation and
meaningful failure cases. Follow the repository's existing conventions and choose
the simplest approach that satisfies the binding requirements. Inspect existing
code before introducing new abstractions or dependencies. Address assigned plan
advice within scope and explain any deferred or declined advice.

## This project

Read `CLAUDE.md`, and the parts of `docs/architecture.md` and `docs/caching.md`
that the stage touches, before changing code.

- Comments follow normal Go style, with light teaching. This replaces the
  "heavy in-code comments" rule in `CLAUDE.md`, which will be updated later.
  Write doc comments on exported names and a short *why* where the reason is
  not obvious. Add a short note when the code uses an unusual Go idiom. Do not
  write long explanations or explain common idioms.
- When the change makes a comment or doc untrue, fix it in the same stage.
- For a bug fix, write the test first and see it fail, then fix the code.
- Errors wrap a sentinel from `errors.go` with `%w`, and keep their cause with
  `%w`. I/O functions take `ctx` first. Logic never calls `time.Now()`. Prices
  and volumes stay `udecimal.Decimal`.
- Tests are table-driven, use fixtures under `testdata/`, and never contact
  Binance. Timing tests use `testing/synctest`, except tests that drive an
  `httptest.Server`, which use an injected clock.
- After `go get`, check that the `go` line in `go.mod` did not move.
- Prefer a code fix to a new exclusion in `.golangci.yml`.
- Run `mise run ci` and make it green before finishing.
