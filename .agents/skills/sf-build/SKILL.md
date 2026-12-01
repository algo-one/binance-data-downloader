---
name: sf-build
description: Build a plan (implement, review, fix), review existing changes, explicitly integrate into a local branch, inspect or explicitly resume or recover scoped or staged work with the sf CLI.
---

Strip optional leading `--backend ID` and `--config FILE` (either order), then
recognize help. Non-help configuration rules are in the shared workflow.

If the request is `help`, `--help`, `-h`, empty, `help <command>` or
`<command> help`, reply with the matching fenced block from
[help](shared/help.md) verbatim, keeping its ```text fence lines, and stop;
do nothing else.

`run` accepts an optional Markdown plan path after reviewer options; use the
shared workflow's plan-file selection rules before establishing or resuming work.

Read the [portable workflow](shared/workflow.md). The coordinator orchestrates
only; never implement or fix source itself. Its fresh workers are
`sf_code_implementer` (definition (agent file `sf-code-implementer.toml`, installed in the harness's agents directory)),
`sf_code_fixer` (definition (agent file `sf-code-fixer.toml`, installed in the harness's agents directory)),
`sf_code_general` (definition (agent file `sf-code-general.toml`, installed in the harness's agents directory)) and
`sf_code_specialist` (definition (agent file `sf-code-specialist.toml`, installed in the harness's agents directory)). Disputes use
`sf_code_dispute_verifier` (definition (agent file `sf-code-dispute-verifier.toml`, installed in the harness's agents directory)).
For explicit recover, load the linked recovery procedure.
To set up or change this project's reviewers, read [reviewer setup](reference/configuring.md) and follow it.
For explicit integrate, load only then [integration procedure](shared/integrate.md).
Status never dispatches; continue stops after one operation; only explicit run or
integrate chains its authorized operations.

Include the verifier in `fixed_roles` only for disputes.

Execution bridge: report `harness` `codex`, `session` `$CODEX_THREAD_ID`
(S=`codex:$CODEX_THREAD_ID`),
`fresh_context` (does `spawn_agent` take `fork_turns`), `fixed_roles` (are this
skill's role agent types registered), `tools.start` `spawn_agent` variant
`codex-multi-agent-2` (`-1` without `task_name`) with its parameter names,
`tools.wait` mode `tool` named `wait_agent` if exposed, else `notification`, and
`interrupt_agent`/`send_message` as `stop`/`reply`, `loaded` only if exposed.
The returned agent ID is the receipt `handle`.
Tool support is coordinator-reported; never claim SF or automated checks verified it.

Apply the workflow's owner-facing communication rule to every non-help command,
including refusals and interrupted work. Help uses the owner-facing blocks above.

For user-facing usage examples, see [workflow examples](shared/examples.md).
