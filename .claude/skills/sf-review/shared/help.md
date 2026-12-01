```text
sf-review [--backend ID] [--config FILE] [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only] <scope>
sf-review [--backend ID] [--config FILE] status <work>
sf-review [--backend ID] [--config FILE] resume <work>
sf-review [--backend ID] [--config FILE] recover <work>

--config FILE selects one complete TOML file; put it before the command or scope.
--backend ID replaces execution.backend for this command only and is never saved.
See sf help init for the registered backends. Prepared groups keep their frozen
backend.
Without --config, new work uses sf.toml or built-in defaults; existing work reuses its
saved selection. Ownership credentials survive shutdown; explicit resume in the
same conversation validates saved ownership before continuing. Each non-help invocation reports the absolute loaded file or
built-in defaults before work. Missing/invalid explicit files stop the operation.
Use resume <work> in a new session to take over another session's review lock
and continue the saved review. Status only inspects.
Explicit recover revokes interrupted ownership in one call, abandons unobservable
attempts and keeps finished reports; it stops without resuming and does not claim
workers stopped.
Set `prompt` under `[review.general]` to customize the general reviewer.
Set per-harness model and effort in the worker's own table. Worker execution
uses native or local Orca. See the configuration guide for
setup and mismatch diagnostics.
Before each group starts, the session shows its backend and coordinator
harness, then one block per worker listing its harness, model and effort
with their sources, one per line.

A malformed reviewer report gets one replacement in the same review round.
```

Put selection flags first. All later text is scope, including multiple lines.

`--reviewers auto` (or `auto,id,...` to include named specialists) lets the agent
choose specialists from their `select_when` texts, with a reason each, after it
states the scope; required specialists always run. `--reviewers configured` uses
the configured team even when the configuration sets `specialists = "auto"`.

If a round cannot finish, ask to "cancel this round." Exports list findings by
reviewer and status, including cancelled rounds. An explicit restart can change
the team after cancellation.

One review command freezes its worker settings when it first dispatches, on
native or Orca execution; a new command freezes the current settings for newly
prepared reviewers, while pending reviewers keep theirs.
