# Examples

- `sf-review the upload subsystem` uses general and every configured specialist not marked `opt_in`.
- `sf-review --reviewers security,reliability the upload subsystem` selects those
  specialists plus general; `--general-only` selects only general. Flags come first;
  all later text, even multiple lines, is the scope.
- `sf-review --reviewers auto the upload subsystem` states the scope, then
  chooses specialists from their `select_when` texts and announces them, for
  example `Team (auto selection): general; security — uploads accept
  user-supplied archives.` `--reviewers configured` uses the configured team.
- A complete assessment without actionable defects produces a no-remediation
  report. A partial assessment lists missing, blocked or failed coverage and is
  not ready to build.
- After the export, the reply lists every finding by reviewer, for example
  `- R1-A2-F1 (round 1) at upload/store.go:88: partial writes are not cleaned up — **open**`,
  with advisories labelled `advisory` and duplicates naming their original.
- To request remediation, give the exported Markdown file to `sf-build` as an
  external plan. A build request on that exact file is separate from this review;
  merge permission is separate again.

## Before starting a review group

The coordinator posts the frozen group announcement immediately before starting it.

```text
Launching standalone review round 1
  backend      native (execution.backend)
  coordinator  codex
general:
  harness  codex (coordinator)
  model    gpt-6.1-sol (execution.models.codex)
  effort   harness default (unset)
security:
  harness  codex (coordinator)
  model    gpt-6.1-sol (execution.models.codex)
  effort   high (review.reviewers.security)
```

If preflight finds that a required reviewer cannot run as configured, the
coordinator reports the problem and stops before launching the group.

## Configure the general reviewer

Add a prompt and, if needed, execution settings to the selected configuration.

```toml
[review.general]
prompt = "sf-reviewers/review/subsystem-assessment.md"
claude-code = { model = "opus", effort = "high" }
```

Omit `prompt` to use the bundled general prompt.

## Switch backend for one command

```text
$sf-review --backend native resume review-auth
```

The command uses backend `native (--backend)` for the launch groups it prepares,
without editing the file. Nothing is saved: a later `$sf-review resume` without the
option uses `execution.backend` again. Groups prepared earlier keep their frozen
backend. The option goes before the command or scope and works on new and saved
reviews; within one command, an answer-and-resume keeps it.

## Select a task configuration

```text
$sf-review --config sf-configs/security.toml --general-only Review authentication
```

The agent reports `Loaded configuration: /absolute/project/sf-configs/security.toml`
after validation and before starting work. Prompt paths remain project-relative.
Omit `--config` on resume to reuse the task's saved selection. New work without
this option loads `sf.toml`, or visibly reports built-in defaults if absent.
An explicit missing or invalid file stops; a different file for saved work refuses.
There is no configuration inheritance or merging.

For backend setup and mismatch diagnostics, see the installed configuration guide (`reference/configuring.md`, Execution settings). New projects can select `sf init --execution orca`; omission selects native.

One review command freezes its worker settings when it first dispatches, on
native or Orca execution; a new command freezes the current settings for newly
prepared reviewers, while pending reviewers keep theirs.

## Resume after shutting down the laptop

Reopen the same conversation and invoke `sf-review resume review-id`. The
coordinator validates its durable credential from the configured records root
and inspects partial work and worker state before continuing. Temporary-folder
cleanup does not lose ownership. If that session's credential is unavailable,
use `sf-review recover review-id` before resumption.

## Continue a review after a Codex limit

Open the same checkout in a new session and invoke `sf-review resume review-id`.
The coordinator says ownership moved, keeps valid reports and continues eligible
pending assignments. To recover and see which reports were kept before
continuing, invoke `sf-review recover review-id` first.

## Cancel a stuck round and change the team

If the round cannot finish, say “Cancel this round.” Once the recorded attempts
are terminal, the coordinator records your choice. To change the team, request a
restart of the same work, for example “Restart review-id with the general reviewer
only.” The export retains earlier reports and findings under the cancelled round.

## Malformed reviewer report

Reviewers run the supplied `reviewer-result-check` command before finishing.
If a completed report still has a format error, the active review gets one
linked replacement for that assignment. Valid peer reports stay recorded and
the malformed attempt does not count as a completed round. A second malformed
report stops the operation with its diagnostic.
