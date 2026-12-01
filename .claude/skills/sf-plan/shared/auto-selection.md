# Automatic specialist selection

Load for a mode flag (`--reviewers auto`, `auto,id,...` or `configured`) or when
auto mode applies without one: status reports an auto team (`team.source` or
`plan_review.team.source` `auto`, or `team.pending_choice`) or, before the
work's first round (standalone review: `establish`), the workflow's reviewer
preview reports `data.auto`. After that, status alone shows the mode.
`--general-only` and `--reviewers id,id` without `auto` bypass auto mode. Exact
rules: [automatic specialist selection](../reference/cli.md#automatic-specialist-selection).

`--reviewers configured` uses the configured selection: pass
`selection:{"mode":"configured"}` (standalone review: `subsystem.selection`) on
the round or establishment that applies it. Against a saved auto mode that is
a team change (see Recording); nothing else below applies.

## Candidates

List them with the workflow's reviewer preview (`sf build-reviewers`, or its
`plan` and `review` counterparts) with `--project ROOT --json` and `--reviewers
auto`, or the invocation's `auto,id,...`; previews never record anything. `data.auto` gives
`required`, `named`, `candidates` (each `id` and `select_when`) and
`max_auto_specialists` when set. The team is general, every required and named
specialist, and the candidates you choose. A refusal (for example a candidate
without `select_when`) is reported to the owner with the named reviewer; stop.

## Choosing

You, the coordinator, choose. Implementers, fixers and reviewers never propose or
influence the choice. Compare each candidate's `select_when` text only with the
workflow's inputs; never read candidate prompts:

- plan review: the brief and the plan under review (adoption: the adopted plan);
- build scope: the plan scope and the snapshot's changed paths;
- standalone review: the interpreted scope and the discovered files.

Choose a candidate when its text applies to that work, with one single-line
reason naming the matching part (for example `migrations under db/ change`).
Stay within `max_auto_specialists`, keeping the closest matches. Choosing none is
valid when no text applies.

## Recording

Pass the choice as `selection` on the round that selects, never with `reviewers`:
`{"mode":"auto","named":[ids],"chosen":[{"id":"…","reason":"…"}]}`. Include
`mode` and `named` only when this invocation passed a flag; always include
`chosen` (`[]` for none).

- Plan review: the first `plan-round`. Later rounds reuse the saved team.
- Build: the first `round` of each single or stage scope whose stage names no
  reviewers; its later and verification rounds reuse that team. A stage naming
  reviewers gets them plus required and named specialists, and final review
  gets general, required, named and every specialist the closed stages last ran
  with; neither takes a choice.
- Standalone review: `subsystem.selection` at `establish`, and again at an
  explicit `review-restart`.

A refused choice records nothing: correct it and resend. After the round opens or
the work is established, never resend; on resume read the recorded choice from
status. A later flag that changes the mode or named IDs, or an explicit
`--reviewers id,id` in an auto-mode build, is the owner's team change
(`team-change` provenance and a new round); switching to auto needs a fresh
choice for the active scope.

## Announcing

Before dispatch, tell the owner the team came from auto selection and name
general, each required and named specialist, and each chosen candidate with its
reason, or that none was chosen:

```text
Team (auto selection): general; workflow (required); state-integrity — the
plan changes record publication in internal/workflow/engine.go.
```
